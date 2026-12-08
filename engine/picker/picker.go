// Package picker decides which blocks to request from which peer:
// finish started pieces first, then rarest-first (or sequential), then
// endgame duplicates. It is not safe for concurrent use; the session
// guards it with the torrent lock.
package picker

import (
	"math/rand/v2"

	"shard/engine/bitfield"
)

// BlockSize is the request size every client agrees on.
const BlockSize = 16 * 1024

type Block struct {
	Piece  int
	Begin  int
	Length int
}

type pieceState struct {
	requested []int16 // outstanding requests per block, across peers
	received  []bool
	nReceived int
}

type Picker struct {
	numPieces int
	pieceSize func(int) int
	have      *bitfield.Bitfield
	avail     []int
	pending   map[int]*pieceState
	order     []int  // pending pieces, oldest first
	prio      []int8 // per piece: 0 = don't fetch, higher first; nil = all 1

	// Sequential picks the lowest missing piece instead of the rarest.
	Sequential bool
}

func New(numPieces int, pieceSize func(int) int) *Picker {
	return &Picker{
		numPieces: numPieces,
		pieceSize: pieceSize,
		have:      bitfield.New(numPieces),
		avail:     make([]int, numPieces),
		pending:   map[int]*pieceState{},
	}
}

func (p *Picker) numBlocks(piece int) int { return (p.pieceSize(piece) + BlockSize - 1) / BlockSize }

func (p *Picker) block(piece, i int) Block {
	begin := i * BlockSize
	return Block{Piece: piece, Begin: begin, Length: min(BlockSize, p.pieceSize(piece)-begin)}
}

func (p *Picker) Have(i int) bool { return p.have.Has(i) }

// Pending reports whether piece i is partly downloaded.
func (p *Picker) Pending(i int) bool {
	_, ok := p.pending[i]
	return ok
}

// SetHave marks piece i as verified and stops scheduling it.
func (p *Picker) SetHave(i int) {
	p.have.Set(i)
	p.drop(i)
}

// PieceFailed forgets a piece that failed its hash check so it is fetched again.
func (p *Picker) PieceFailed(i int) { p.drop(i) }

func (p *Picker) drop(i int) {
	if _, ok := p.pending[i]; !ok {
		return
	}
	delete(p.pending, i)
	for k, v := range p.order {
		if v == i {
			p.order = append(p.order[:k], p.order[k+1:]...)
			break
		}
	}
}

// SetPriorities sets per-piece priorities: 0 never fetches a piece, and
// higher values are started before lower ones. nil means all equal.
// Started pieces that become unwanted are forgotten.
func (p *Picker) SetPriorities(prio []int8) {
	if prio != nil && len(prio) != p.numPieces {
		panic("picker: priorities length mismatch")
	}
	p.prio = prio
	for _, i := range append([]int(nil), p.order...) {
		if !p.Wanted(i) {
			p.drop(i)
		}
	}
}

// Wanted reports whether piece i should be downloaded at all.
func (p *Picker) Wanted(i int) bool { return p.prio == nil || p.prio[i] > 0 }

// Urgent is the priority class of pieces a reader is waiting for (see
// session streaming); within it pieces are fetched in order.
const Urgent int8 = 3

func (p *Picker) priority(i int) int8 {
	if p.prio == nil {
		return 1
	}
	return p.prio[i]
}

// PeerHas records that one more peer has piece i.
func (p *Picker) PeerHas(i int) {
	if i >= 0 && i < p.numPieces {
		p.avail[i]++
	}
}

// PeerLost records that a peer that had piece i is gone.
func (p *Picker) PeerLost(i int) {
	if i >= 0 && i < p.numPieces && p.avail[i] > 0 {
		p.avail[i]--
	}
}

// PeerBitfield adds (delta=+1) or removes (delta=-1) a peer's pieces from availability.
func (p *Picker) PeerBitfield(bf *bitfield.Bitfield, delta int) {
	for i := 0; i < p.numPieces; i++ {
		if bf.Has(i) {
			p.avail[i] = max(0, p.avail[i]+delta)
		}
	}
}

// Availability is how many connected peers have piece i.
func (p *Picker) Availability(i int) int { return p.avail[i] }

// Pick returns up to max blocks to request from a peer that has the pieces
// in has. skip reports blocks this peer already has outstanding; it only
// matters in endgame, where blocks are requested from several peers.
func (p *Picker) Pick(has *bitfield.Bitfield, max int, skip func(Block) bool) []Block {
	var out []Block
	// 1. Unrequested blocks of pieces already started.
	for _, idx := range p.order {
		if len(out) >= max {
			return out
		}
		if !has.Has(idx) {
			continue
		}
		ps := p.pending[idx]
		for bi := range ps.received {
			if len(out) >= max {
				break
			}
			if ps.received[bi] || ps.requested[bi] > 0 {
				continue
			}
			ps.requested[bi]++
			out = append(out, p.block(idx, bi))
		}
	}
	// 2. Start new pieces.
	for len(out) < max {
		idx := p.choosePiece(has)
		if idx < 0 {
			break
		}
		ps := p.start(idx)
		for bi := 0; bi < len(ps.received) && len(out) < max; bi++ {
			ps.requested[bi]++
			out = append(out, p.block(idx, bi))
		}
	}
	if len(out) > 0 || !p.endgame() {
		return out
	}
	// 3. Endgame: every missing block is already requested; ask this peer too.
	for _, idx := range p.order {
		if !has.Has(idx) {
			continue
		}
		ps := p.pending[idx]
		for bi := range ps.received {
			if len(out) >= max {
				return out
			}
			b := p.block(idx, bi)
			if ps.received[bi] || ps.requested[bi] >= 3 || (skip != nil && skip(b)) {
				continue
			}
			ps.requested[bi]++
			out = append(out, b)
		}
	}
	return out
}

// endgame is true once every wanted missing piece has been started.
func (p *Picker) endgame() bool {
	if p.prio == nil {
		return p.have.Count()+len(p.pending) >= p.numPieces
	}
	for i := 0; i < p.numPieces; i++ {
		if p.prio[i] > 0 && !p.have.Has(i) {
			if _, ok := p.pending[i]; !ok {
				return false
			}
		}
	}
	return true
}

func (p *Picker) choosePiece(has *bitfield.Bitfield) int {
	best, bestAvail, bestPrio, ties := -1, int(^uint(0)>>1), int8(0), 0
	for i := 0; i < p.numPieces; i++ {
		pr := p.priority(i)
		if pr <= 0 || pr < bestPrio || p.have.Has(i) || !has.Has(i) {
			continue
		}
		if _, ok := p.pending[i]; ok {
			continue
		}
		if pr > bestPrio { // a higher class beats any rarity
			best, bestAvail, bestPrio, ties = i, p.avail[i], pr, 1
			continue
		}
		if p.Sequential || pr >= Urgent {
			continue // keep the lowest index within the class
		}
		switch a := p.avail[i]; {
		case a < bestAvail:
			best, bestAvail, ties = i, a, 1
		case a == bestAvail:
			ties++
			if rand.IntN(ties) == 0 {
				best = i
			}
		}
	}
	return best
}

func (p *Picker) start(idx int) *pieceState {
	n := p.numBlocks(idx)
	ps := &pieceState{requested: make([]int16, n), received: make([]bool, n)}
	p.pending[idx] = ps
	p.order = append(p.order, idx)
	return ps
}

func (p *Picker) blockIndex(b Block) (*pieceState, int, bool) {
	ps := p.pending[b.Piece]
	if ps == nil || b.Begin%BlockSize != 0 {
		return nil, 0, false
	}
	bi := b.Begin / BlockSize
	if bi >= len(ps.received) || p.block(b.Piece, bi).Length != b.Length {
		return nil, 0, false
	}
	return ps, bi, true
}

// Received records an arrived block. ok is false for blocks that are not
// wanted (unknown, malformed or duplicate). complete is true when this
// block finished its piece.
func (p *Picker) Received(b Block) (complete, ok bool) {
	ps, bi, valid := p.blockIndex(b)
	if !valid || ps.received[bi] {
		return false, false
	}
	ps.received[bi] = true
	ps.nReceived++
	return ps.nReceived == len(ps.received), true
}

// Cancelled releases one outstanding request for b (peer choked us, disconnected or timed out).
func (p *Picker) Cancelled(b Block) {
	if ps, bi, ok := p.blockIndex(b); ok && ps.requested[bi] > 0 {
		ps.requested[bi]--
	}
}
