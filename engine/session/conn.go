package session

import (
	"net"
	"net/netip"
	"time"

	"shard/engine/wire"
)

// AddPeers adds candidate peer addresses (from trackers, DHT, PEX or the user).
func (t *Torrent) AddPeers(addrs []netip.AddrPort) {
	t.mu.Lock()
	t.addPeersLocked(addrs)
	t.mu.Unlock()
}

func (t *Torrent) addPeersLocked(addrs []netip.AddrPort) {
	added := false
	for _, a := range addrs {
		if !a.IsValid() || a.Port() == 0 || a.Addr().IsUnspecified() {
			continue
		}
		a = netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
		if t.c.isBlocked(a.Addr()) {
			continue
		}
		if _, ok := t.known[a]; ok {
			continue
		}
		if len(t.known) >= maxKnownPeers {
			break
		}
		t.known[a] = time.Time{}
		added = true
	}
	if added {
		t.wakeConnector()
	}
}

func (t *Torrent) wakeConnector() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// running reports whether the torrent is talking to peers.
func (t *Torrent) running() bool {
	return t.state == StateDownloading || t.state == StateSeeding || t.state == StateMetadata
}

func (t *Torrent) connectLoop() {
	defer t.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		t.dialSome()
		select {
		case <-t.ctx.Done():
			return
		case <-tick.C:
		case <-t.wake:
		}
	}
}

func (t *Torrent) dialSome() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active || !t.running() {
		return
	}
	slots := min(t.c.cfg.MaxPeersPerTorrent-len(t.peers)-len(t.dialing), maxHalfOpen-len(t.dialing))
	now := time.Now()
	for addr, next := range t.known {
		if slots <= 0 {
			break
		}
		if next.After(now) {
			continue
		}
		if _, ok := t.peers[addr]; ok {
			continue
		}
		if _, ok := t.dialing[addr]; ok {
			continue
		}
		t.dialing[addr] = struct{}{}
		t.known[addr] = now.Add(5 * time.Minute) // back off if this attempt fails
		slots--
		t.wg.Add(1)
		go t.dial(addr)
	}
}

func (t *Torrent) dial(addr netip.AddrPort) {
	defer t.wg.Done()
	conn, hs, err := t.c.dialHandshake(t.ctx, addr, t.ih)
	if err == nil {
		if hs.InfoHash != t.ih {
			err = errStopped
		}
		if err == nil && hs.PeerID == t.c.peerID {
			err = errSelf
		}
	}
	t.mu.Lock()
	delete(t.dialing, addr)
	if err == errSelf {
		t.known[addr] = time.Now().Add(100 * 365 * 24 * time.Hour)
	}
	t.mu.Unlock()
	if err != nil {
		if conn != nil {
			conn.Close()
		}
		t.wakeConnector() // a slot is free: try the next address now
		return
	}
	_ = conn.SetDeadline(time.Time{})
	t.addConn(conn, addr, hs, false)
}

func (t *Torrent) addConn(conn net.Conn, addr netip.AddrPort, hs wire.Handshake, inbound bool) {
	t.mu.Lock()
	if !t.active || !t.running() || len(t.peers) >= t.c.cfg.MaxPeersPerTorrent {
		t.mu.Unlock()
		conn.Close()
		return
	}
	if _, dup := t.peers[addr]; dup {
		t.mu.Unlock()
		conn.Close()
		return
	}
	p := newPeer(t, conn, addr, hs, inbound)
	p.encrypted = encrypted(conn)
	t.peers[addr] = p
	if t.info != nil && t.have.Count() > 0 {
		p.send(wire.NewBitfield(t.have.Bytes()))
	}
	if p.supportsExt {
		t.sendExtHandshake(p)
	}
	if p.supportsDHT && t.c.dht != nil {
		p.send(wire.NewPort(t.c.dhtPort))
	}
	t.wg.Add(2)
	t.mu.Unlock()
	t.log.Debug("peer connected", "addr", addr, "inbound", inbound)
	go p.writeLoop()
	go p.readLoop()
}

func (t *Torrent) dropPeer(p *peer, err error) {
	t.mu.Lock()
	if p.closed {
		t.mu.Unlock()
		return
	}
	p.closed = true
	delete(t.peers, p.addr)
	if t.picker != nil {
		t.releaseRequests(p, false)
		t.picker.PeerBitfield(p.has, -1)
	}
	if !p.amChoking {
		t.unchoked--
	}
	if t.optimistic == p {
		t.optimistic = nil
	}
	if !p.inbound && t.running() {
		t.known[p.addr] = time.Now().Add(time.Minute)
	}
	for _, q := range t.peers {
		t.requestMore(q)
		t.maybeUnchoke(q)
	}
	t.mu.Unlock()

	close(p.quit)
	p.conn.Close()
	t.log.Debug("peer disconnected", "addr", p.addr, "client", p.client, "err", err)
	t.wakeConnector()
}
