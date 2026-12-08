package session

import (
	"math/rand/v2"
	"sort"
	"time"

	"shard/engine/wire"
)

// freshPeerAge: peers connected more recently than this are three times as
// likely to get the optimistic slot, so newcomers get a chance to trade.
const freshPeerAge = 90 * time.Second

type chokeCandidate struct {
	rate    float64 // what decides who keeps a slot
	snubbed bool
	fresh   bool
}

// pickUnchoked chooses which interested peers get upload slots: the
// slots-1 best by rate (snubbed peers last), plus one optimistic slot.
// cur is the index of the current optimistic peer, or -1; it keeps its
// slot unless rotate is set or it earned a regular slot.
func pickUnchoked(c []chokeCandidate, slots, cur int, rotate bool, rnd func(int) int) (regular []int, optimistic int) {
	idx := make([]int, len(c))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		x, y := c[idx[a]], c[idx[b]]
		if x.snubbed != y.snubbed {
			return !x.snubbed
		}
		return x.rate > y.rate
	})
	nReg := min(max(slots-1, 0), len(idx))
	regular = idx[:nReg]
	rest := idx[nReg:]

	if !rotate && cur >= 0 {
		for _, i := range rest {
			if i == cur {
				return regular, cur
			}
		}
	}
	var pool []int
	for _, i := range rest {
		pool = append(pool, i)
		if c[i].fresh {
			pool = append(pool, i, i)
		}
	}
	if len(pool) == 0 {
		return regular, -1
	}
	return regular, pool[rnd(len(pool))]
}

// rechoke reassigns upload slots by tit-for-tat. While downloading, peers
// are ranked by how fast they send to us; while seeding, by how fast they
// take from us. Runs every 10 s; rotate (every 30 s) moves the optimistic slot.
func (t *Torrent) rechoke(rotate bool) {
	if t.info == nil {
		return // nothing to upload yet
	}
	var cands []*peer
	var cc []chokeCandidate
	cur := -1
	now := time.Now()
	for _, p := range t.peers {
		if !p.peerInterested {
			t.choke(p)
			continue
		}
		rate := p.downRate
		if t.state == StateSeeding {
			rate = p.upRate
		}
		if p == t.optimistic {
			cur = len(cands)
		}
		cands = append(cands, p)
		cc = append(cc, chokeCandidate{
			rate:    rate,
			snubbed: p.snubbed && t.state == StateDownloading,
			fresh:   now.Sub(p.connectedAt) < freshPeerAge,
		})
	}
	regular, opt := pickUnchoked(cc, t.c.cfg.MaxUploadSlots, cur, rotate, rand.IntN)
	keep := make(map[*peer]bool, len(regular)+1)
	for _, i := range regular {
		keep[cands[i]] = true
	}
	t.optimistic = nil
	if opt >= 0 {
		t.optimistic = cands[opt]
		keep[t.optimistic] = true
	}
	for _, p := range cands {
		if !keep[p] {
			t.choke(p)
		}
	}
	for _, p := range cands {
		if keep[p] {
			t.unchoke(p)
		}
	}
}

// maybeUnchoke fills a free slot right away instead of waiting for the next rechoke.
func (t *Torrent) maybeUnchoke(p *peer) {
	if t.info != nil && p.peerInterested && t.unchoked < t.c.cfg.MaxUploadSlots {
		t.unchoke(p)
	}
}

func (t *Torrent) unchoke(p *peer) {
	if !p.closed && p.amChoking {
		p.amChoking = false
		t.unchoked++
		p.send(wire.NewSimple(wire.MsgUnchoke))
	}
}

func (t *Torrent) choke(p *peer) {
	if !p.amChoking {
		p.amChoking = true
		t.unchoked--
		p.send(wire.NewSimple(wire.MsgChoke))
	}
}
