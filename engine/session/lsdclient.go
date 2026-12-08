package session

import (
	"net/netip"
	"time"
)

// lsdInterval is how often running torrents are re-announced on the LAN.
var lsdInterval = 5 * time.Minute

func (c *Client) lsdLoop() {
	defer c.wg.Done()
	tk := time.NewTicker(lsdInterval)
	defer tk.Stop()
	for {
		select {
		case <-c.quit:
			return
		case <-tk.C:
		}
		var ihs [][20]byte
		for _, t := range c.Torrents() {
			t.mu.Lock()
			if t.active && t.running() && t.public() {
				ihs = append(ihs, t.ih)
			}
			t.mu.Unlock()
		}
		c.lsd.Announce(ihs...)
	}
}

// lsdFound adds a LAN peer to the matching torrent. Private torrents only
// take peers from their trackers.
func (c *Client) lsdFound(ih [20]byte, addr netip.AddrPort) {
	if addr.Port() == c.port && addr.Addr().IsLoopback() {
		return
	}
	c.mu.Lock()
	t := c.torrents[ih]
	c.mu.Unlock()
	if t == nil {
		return
	}
	t.mu.Lock()
	ok := t.active && t.running() && t.public()
	if ok {
		t.addPeersLocked([]netip.AddrPort{addr})
	}
	t.mu.Unlock()
	if ok {
		t.log.Debug("lsd peer", "addr", addr)
	}
}
