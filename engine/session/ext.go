package session

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"shard/engine/bencode"
	"shard/engine/compact"
	"shard/engine/metainfo"
	"shard/engine/wire"
)

// Our extension message IDs (BEP 10). Peers tell us theirs in their handshake.
const (
	extHandshakeID = 0
	extMetadataID  = 1 // ut_metadata, BEP 9
	extPexID       = 2 // ut_pex, BEP 11

	metadataPieceSize = 16 << 10
	maxMetadataSize   = 8 << 20
	metadataRetry     = 15 * time.Second
	maxPexPerMessage  = 50
)

// pexInterval is how often (in seconds) peer lists are exchanged.
var pexInterval = 60

const clientVersion = "shard 0.5"

// metadataFetch assembles the info dictionary for a magnet link.
type metadataFetch struct {
	size  int
	data  []byte
	got   []bool
	reqAt []time.Time
	done  bool
}

func extMessage(id uint8, d map[string]any, trailing []byte) *wire.Message {
	b, _ := bencode.Encode(d)
	payload := make([]byte, 0, 1+len(b)+len(trailing))
	payload = append(payload, id)
	payload = append(payload, b...)
	payload = append(payload, trailing...)
	return &wire.Message{ID: wire.MsgExtended, Payload: payload}
}

// sendExtHandshake advertises our extensions. Called with t.mu held.
func (t *Torrent) sendExtHandshake(p *peer) {
	m := map[string]any{"ut_metadata": extMetadataID}
	if t.public() {
		m["ut_pex"] = extPexID
	}
	d := map[string]any{"m": m, "v": clientVersion, "p": int(t.c.announcePort()), "reqq": 250}
	if t.mi != nil {
		d["metadata_size"] = len(t.mi.InfoBytes)
	}
	p.send(extMessage(extHandshakeID, d, nil))
}

// handleExtended dispatches a BEP 10 message. Called with t.mu held.
func (t *Torrent) handleExtended(p *peer, payload []byte) error {
	if len(payload) < 2 {
		return errors.New("extended: empty message")
	}
	v, n, err := bencode.DecodePrefix(payload[1:])
	if err != nil {
		return fmt.Errorf("extended: %w", err)
	}
	d, _ := v.(map[string]any)
	if d == nil {
		return errors.New("extended: payload is not a dictionary")
	}
	trailing := payload[1+n:]
	switch payload[0] {
	case extHandshakeID:
		t.handleExtHandshake(p, d)
	case extMetadataID:
		t.handleMetadataMsg(p, d, trailing)
	case extPexID:
		t.handlePEX(d)
	}
	return nil
}

func (t *Torrent) handleExtHandshake(p *peer, d map[string]any) {
	if m, ok := d["m"].(map[string]any); ok {
		for name, v := range m {
			if id, ok := v.(int64); ok && id > 0 && id < 256 {
				p.ext[name] = uint8(id)
			} else {
				delete(p.ext, name) // 0 disables an extension
			}
		}
	}
	if n, ok := d["metadata_size"].(int64); ok && n > 0 && n <= maxMetadataSize {
		p.metaSize = int(n)
	}
	if n, ok := d["p"].(int64); ok && n > 0 && n < 65536 {
		p.listenPort = uint16(n)
	}
	if n, ok := d["reqq"].(int64); ok && n > 0 {
		p.reqq = int(min(n, 2000))
	}
	if v, ok := d["v"].(string); ok {
		p.client = v[:min(len(v), 64)]
	}
	if t.state == StateMetadata {
		t.requestMetadata(p)
	}
}

// ---- ut_metadata ----

// requestMetadata asks p for metadata pieces nobody has delivered recently.
func (t *Torrent) requestMetadata(p *peer) {
	id := p.ext["ut_metadata"]
	if t.info != nil || id == 0 || p.metaSize == 0 || p.metaRejected {
		return
	}
	if t.meta == nil {
		n := (p.metaSize + metadataPieceSize - 1) / metadataPieceSize
		t.meta = &metadataFetch{size: p.metaSize, data: make([]byte, p.metaSize), got: make([]bool, n), reqAt: make([]time.Time, n)}
	}
	m := t.meta
	if m.done || p.metaSize != m.size {
		return
	}
	now := time.Now()
	if now.Sub(p.metaLastReq) > metadataRetry {
		p.metaOutstanding = 0 // the peer ignored us; let it try again
	}
	for i := range m.got {
		if p.metaOutstanding >= 2 {
			break
		}
		if m.got[i] || now.Sub(m.reqAt[i]) < metadataRetry {
			continue
		}
		m.reqAt[i] = now
		p.metaOutstanding++
		p.metaLastReq = now
		p.send(extMessage(id, map[string]any{"msg_type": 0, "piece": i}, nil))
	}
}

func (t *Torrent) handleMetadataMsg(p *peer, d map[string]any, trailing []byte) {
	typ, _ := d["msg_type"].(int64)
	piece, ok := d["piece"].(int64)
	if !ok || piece < 0 {
		return
	}
	switch typ {
	case 0: // request: serve it if we have the metadata
		id := p.ext["ut_metadata"]
		if id == 0 {
			return
		}
		if t.mi == nil || piece*metadataPieceSize >= int64(len(t.mi.InfoBytes)) {
			p.send(extMessage(id, map[string]any{"msg_type": 2, "piece": piece}, nil))
			return
		}
		start := int(piece) * metadataPieceSize
		end := min(start+metadataPieceSize, len(t.mi.InfoBytes))
		p.send(extMessage(id, map[string]any{"msg_type": 1, "piece": piece, "total_size": len(t.mi.InfoBytes)}, t.mi.InfoBytes[start:end]))

	case 1: // data
		p.metaOutstanding = max(0, p.metaOutstanding-1)
		m := t.meta
		if m == nil || m.done || t.info != nil || int(piece) >= len(m.got) {
			return
		}
		i := int(piece)
		start := i * metadataPieceSize
		if len(trailing) != min(metadataPieceSize, m.size-start) {
			return
		}
		copy(m.data[start:], trailing)
		m.got[i] = true
		for _, g := range m.got {
			if !g {
				t.requestMetadata(p)
				return
			}
		}
		if sha1.Sum(m.data) != t.ih {
			t.log.Warn("metadata failed its hash check; fetching again")
			clear(m.got)
			clear(m.reqAt)
			return
		}
		m.done = true
		go t.afterMetadata(append([]byte(nil), m.data...))

	case 2: // reject
		p.metaOutstanding = max(0, p.metaOutstanding-1)
		p.metaRejected = true
		if m := t.meta; m != nil && int(piece) < len(m.reqAt) {
			m.reqAt[piece] = time.Time{}
		}
	}
}

// afterMetadata turns a magnet into a regular torrent: it ends the
// metadata run and starts a normal one (check, then download).
func (t *Torrent) afterMetadata(raw []byte) {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.mu.Lock()
	if t.removed || !t.active || t.state != StateMetadata {
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()

	mi, err := metainfo.FromInfo(raw, nil)
	t.stopRun(StatePaused)
	t.mu.Lock()
	if err != nil {
		t.state = StateError
		t.err = fmt.Errorf("invalid metadata: %w", err)
		t.mu.Unlock()
		return
	}
	t.setMetaInfo(mi)
	for a := range t.known {
		t.known[a] = time.Time{} // reconnect to everyone we just dropped
	}
	if !t.paused && !t.selectFiles {
		t.startRunLocked(true)
	}
	t.mu.Unlock()
	t.log.Info("metadata received", "size", len(raw), "pieces", mi.Info.NumPieces(), "files", len(mi.Info.Files))
	t.saveResume()
}

// ---- ut_pex ----

// pexAddr is the address other peers can reach p at.
func pexAddr(p *peer) (netip.AddrPort, bool) {
	if !p.inbound {
		return p.addr, true
	}
	if p.listenPort != 0 {
		return netip.AddrPortFrom(p.addr.Addr(), p.listenPort), true
	}
	return netip.AddrPort{}, false
}

// sendPEX tells each PEX-capable peer which peers we gained and lost since
// the last message. Called with t.mu held.
func (t *Torrent) sendPEX() {
	current := map[netip.AddrPort]byte{}
	for _, q := range t.peers {
		if a, ok := pexAddr(q); ok {
			var flags byte
			if !q.inbound {
				flags = 0x10 // reachable: we connected to it
			}
			current[a] = flags
		}
	}
	for _, p := range t.peers {
		id := p.ext["ut_pex"]
		if id == 0 {
			continue
		}
		if p.pexSent == nil {
			p.pexSent = map[netip.AddrPort]bool{}
		}
		self, _ := pexAddr(p)
		var added4, flags4, added6, flags6, dropped4, dropped6 []byte
		na, nd := 0, 0
		for a, f := range current {
			if a == self || p.pexSent[a] || na >= maxPexPerMessage {
				continue
			}
			if a.Addr().Is4() {
				added4, flags4 = compact.AppendPeer(added4, a), append(flags4, f)
			} else {
				added6, flags6 = compact.AppendPeer(added6, a), append(flags6, f)
			}
			p.pexSent[a] = true
			na++
		}
		for a := range p.pexSent {
			if _, still := current[a]; still || nd >= maxPexPerMessage {
				continue
			}
			if a.Addr().Is4() {
				dropped4 = compact.AppendPeer(dropped4, a)
			} else {
				dropped6 = compact.AppendPeer(dropped6, a)
			}
			delete(p.pexSent, a)
			nd++
		}
		if na == 0 && nd == 0 {
			continue
		}
		p.send(extMessage(id, map[string]any{
			"added": string(added4), "added.f": string(flags4),
			"added6": string(added6), "added6.f": string(flags6),
			"dropped": string(dropped4), "dropped6": string(dropped6),
		}, nil))
	}
}

func (t *Torrent) handlePEX(d map[string]any) {
	if !t.public() {
		return
	}
	var addrs []netip.AddrPort
	if s, ok := d["added"].(string); ok {
		addrs = append(addrs, compact.ParsePeers([]byte(s), 4)...)
	}
	if s, ok := d["added6"].(string); ok {
		addrs = append(addrs, compact.ParsePeers([]byte(s), 16)...)
	}
	if len(addrs) > 2*maxPexPerMessage {
		addrs = addrs[:2*maxPexPerMessage]
	}
	t.addPeersLocked(addrs)
}
