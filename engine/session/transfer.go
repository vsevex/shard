package session

import (
	"crypto/sha1"
	"errors"
	"net/netip"
	"time"

	"shard/engine/bitfield"
	"shard/engine/picker"
	"shard/engine/wire"
)

type finishedPiece struct {
	index int
	data  []byte
}

func (t *Torrent) handleMessage(p *peer, m *wire.Message) error {
	if m == nil {
		return nil // keep-alive
	}
	if m.ID == wire.MsgRequest {
		return t.serveRequest(p, m)
	}
	var finished []finishedPiece
	t.mu.Lock()
	err := t.handleLocked(p, m, &finished)
	t.mu.Unlock()
	if err != nil {
		return err
	}
	for _, f := range finished {
		t.finishPiece(f.index, f.data)
	}
	return nil
}

func (t *Torrent) handleLocked(p *peer, m *wire.Message, finished *[]finishedPiece) error {
	switch m.ID {
	case wire.MsgExtended:
		return t.handleExtended(p, m.Payload)
	case wire.MsgPort:
		if port, err := wire.ParsePort(m); err == nil && port != 0 && t.c.dht != nil {
			t.c.dht.AddNode(netip.AddrPortFrom(p.addr.Addr(), port))
		}
		return nil
	}
	if t.info == nil {
		return nil // fetching metadata: piece-level messages mean nothing yet
	}
	n := t.info.NumPieces()
	switch m.ID {
	case wire.MsgChoke:
		p.peerChoking = true
		t.releaseRequests(p, false)
		for _, q := range t.peers {
			t.requestMore(q)
		}
	case wire.MsgUnchoke:
		p.peerChoking = false
		t.requestMore(p)
	case wire.MsgInterested:
		p.peerInterested = true
		t.maybeUnchoke(p)
	case wire.MsgNotInterested:
		p.peerInterested = false
		t.choke(p)
		for _, q := range t.peers {
			t.maybeUnchoke(q)
		}
	case wire.MsgHave:
		idx, err := wire.ParseHave(m)
		if err != nil {
			return err
		}
		if int(idx) >= n {
			return errors.New("have: piece index out of range")
		}
		if !p.has.Has(int(idx)) {
			p.has.Set(int(idx))
			t.picker.PeerHas(int(idx))
		}
		if t.state == StateSeeding && p.has.All() {
			return errBothSeeds
		}
		if t.state == StateDownloading && !t.have.Has(int(idx)) && t.wantedPiece(int(idx)) {
			t.setInterested(p, true)
		}
		t.requestMore(p)
	case wire.MsgBitfield:
		bf, err := bitfield.FromBytes(m.Payload, n)
		if err != nil {
			return err
		}
		t.picker.PeerBitfield(p.has, -1)
		p.has = bf
		t.picker.PeerBitfield(bf, 1)
		if t.state == StateSeeding && bf.All() {
			return errBothSeeds
		}
		t.updateInterest(p)
		t.requestMore(p)
	case wire.MsgPiece:
		idx, begin, data, err := wire.ParsePiece(m)
		if err != nil {
			return err
		}
		t.receiveBlock(p, picker.Block{Piece: int(idx), Begin: int(begin), Length: len(data)}, data, finished)
		t.requestMore(p)
	}
	// cancel and unknown messages are ignored.
	return nil
}

func (t *Torrent) receiveBlock(p *peer, b picker.Block, data []byte, finished *[]finishedPiece) {
	delete(p.outstanding, b)
	p.lastActivity = time.Now()
	p.snubbed = false
	p.downloaded += int64(len(data))
	t.downloaded += int64(len(data))
	t.totalDown += int64(len(data))

	complete, ok := t.picker.Received(b)
	if !ok {
		return // duplicate, unrequested or malformed
	}
	buf := t.bufs[b.Piece]
	if buf == nil {
		buf = make([]byte, t.info.PieceSize(b.Piece))
		t.bufs[b.Piece] = buf
	}
	copy(buf[b.Begin:], data)

	// Endgame: cancel the same block on other peers.
	for _, q := range t.peers {
		if q == p {
			continue
		}
		if _, dup := q.outstanding[b]; dup {
			delete(q.outstanding, b)
			q.send(wire.NewCancel(uint32(b.Piece), uint32(b.Begin), uint32(b.Length)))
		}
	}
	if complete {
		delete(t.bufs, b.Piece)
		*finished = append(*finished, finishedPiece{b.Piece, buf})
	}
}

// finishPiece verifies and writes a fully received piece. Called without the lock.
func (t *Torrent) finishPiece(index int, data []byte) {
	ok := sha1.Sum(data) == t.info.Pieces[index]
	if ok {
		if err := t.store.WritePiece(index, data); err != nil {
			t.fail(err)
			return
		}
	}

	t.mu.Lock()
	if !ok {
		t.hashFails++
		t.log.Warn("piece failed hash check", "piece", index)
		t.picker.PieceFailed(index)
		for _, q := range t.peers {
			t.requestMore(q)
		}
		t.mu.Unlock()
		return
	}
	t.picker.SetHave(index)
	t.have.Set(index)
	t.signalPiecesLocked()
	for _, q := range t.peers {
		if !q.has.Has(index) {
			q.send(wire.NewHave(uint32(index)))
		}
		if q.amInterested {
			t.updateInterest(q)
		}
	}
	justCompleted := t.state == StateDownloading && t.completeLocked()
	if justCompleted {
		t.state = StateSeeding
		t.markCompleteLocked()
		t.log.Info("download complete")
		for _, q := range t.peers {
			if q.has.All() {
				q.conn.Close()
			}
		}
	}
	t.mu.Unlock()
	if justCompleted {
		if err := t.store.Sync(); err != nil {
			t.log.Warn("sync", "err", err)
		}
		t.saveResume()
	}
}

func (t *Torrent) serveRequest(p *peer, m *wire.Message) error {
	idx, begin, length, err := wire.ParseRequest(m)
	if err != nil {
		return err
	}
	if t.info == nil {
		return nil
	}
	t.mu.Lock()
	allowed := !p.amChoking && int(idx) < t.info.NumPieces() && t.have.Has(int(idx)) &&
		length > 0 && length <= maxBlockReq && int64(begin)+int64(length) <= t.info.PieceSize(int(idx))
	t.mu.Unlock()
	if !allowed {
		return nil
	}
	buf := make([]byte, length)
	if err := t.store.ReadAt(buf, t.info.PieceOffset(int(idx))+int64(begin)); err != nil {
		t.log.Warn("read for upload failed", "piece", idx, "err", err)
		return nil
	}
	p.send(wire.NewPiece(idx, begin, buf))
	t.mu.Lock()
	p.uploaded += int64(length)
	t.uploaded += int64(length)
	t.totalUp += int64(length)
	t.mu.Unlock()
	return nil
}

// ---- request scheduling (t.mu held) ----

func (t *Torrent) requestMore(p *peer) {
	if p.closed || p.peerChoking || !p.amInterested || t.state != StateDownloading {
		return
	}
	want := p.queueDepth() - len(p.outstanding)
	if want <= 0 {
		return
	}
	blocks := t.picker.Pick(p.has, want, func(b picker.Block) bool {
		_, ok := p.outstanding[b]
		return ok
	})
	if len(blocks) == 0 {
		return
	}
	if len(p.outstanding) == 0 {
		p.lastActivity = time.Now()
	}
	for _, b := range blocks {
		p.outstanding[b] = struct{}{}
		p.send(wire.NewRequest(uint32(b.Piece), uint32(b.Begin), uint32(b.Length)))
	}
}

func (t *Torrent) releaseRequests(p *peer, sendCancel bool) {
	for b := range p.outstanding {
		t.picker.Cancelled(b)
		if sendCancel {
			p.send(wire.NewCancel(uint32(b.Piece), uint32(b.Begin), uint32(b.Length)))
		}
	}
	clear(p.outstanding)
}

func (t *Torrent) updateInterest(p *peer) {
	want := false
	if t.state == StateDownloading {
		for i := 0; i < t.info.NumPieces(); i++ {
			if p.has.Has(i) && !t.have.Has(i) && t.wantedPiece(i) {
				want = true
				break
			}
		}
	}
	t.setInterested(p, want)
}

func (t *Torrent) setInterested(p *peer, v bool) {
	if p.amInterested == v {
		return
	}
	p.amInterested = v
	if v {
		p.send(wire.NewSimple(wire.MsgInterested))
	} else {
		p.send(wire.NewSimple(wire.MsgNotInterested))
	}
}
