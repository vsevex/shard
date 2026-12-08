package dht

import (
	"context"
	"net"
	"net/netip"
	"sort"
	"sync"

	"shard/engine/compact"
)

const alpha = 3 // parallel queries per lookup

type candidate struct {
	id    [20]byte
	hasID bool
	addr  netip.AddrPort
	state int // candNew, candInflight, candOK, candFailed
	token string
}

const (
	candNew = iota
	candInflight
	candOK
	candFailed
)

// GetPeers runs an iterative get_peers lookup for infoHash, calling found
// with every batch of peers it learns. If announcePort > 0 it then
// announces us on that port to the closest nodes that gave a token.
func (s *Server) GetPeers(ctx context.Context, infoHash [20]byte, announcePort int, found func([]netip.AddrPort)) {
	closest := s.lookup(ctx, infoHash, "get_peers", found)
	if announcePort <= 0 || ctx.Err() != nil {
		return
	}
	var wg sync.WaitGroup
	for _, c := range closest {
		if c.token == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.query(ctx, c.addr, "announce_peer", map[string]any{
				"info_hash":    string(infoHash[:]),
				"port":         announcePort,
				"token":        c.token,
				"implied_port": 0,
			})
		}()
	}
	wg.Wait()
}

// lookup walks toward target, querying the alpha closest unqueried nodes
// at a time, until the K closest known nodes have all answered or failed.
// It returns the responding nodes, closest first.
func (s *Server) lookup(ctx context.Context, target [20]byte, method string, onValues func([]netip.AddrPort)) []*candidate {
	seen := map[netip.AddrPort]bool{}
	var cands []*candidate
	add := func(id [20]byte, hasID bool, addr netip.AddrPort) {
		if seen[addr] || !addr.Addr().Is4() || addr.Port() == 0 || (hasID && id == s.id) {
			return
		}
		seen[addr] = true
		cands = append(cands, &candidate{id: id, hasID: hasID, addr: addr})
	}

	s.mu.Lock()
	start := s.table.closest(target, 2*K)
	s.mu.Unlock()
	for _, n := range start {
		add(n.id, true, n.addr)
	}
	if len(cands) == 0 {
		for _, host := range s.bootstrap {
			if ua, err := net.ResolveUDPAddr("udp4", host); err == nil {
				ap := ua.AddrPort()
				add([20]byte{}, false, netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()))
			}
		}
	}

	type result struct {
		c   *candidate
		r   map[string]any
		err error
	}
	results := make(chan result, alpha) // inflight never exceeds alpha, so sends never block
	inflight := 0
	argKey := "target"
	if method == "get_peers" {
		argKey = "info_hash"
	}
	for {
		sort.SliceStable(cands, func(i, j int) bool {
			a, b := cands[i], cands[j]
			if a.hasID != b.hasID {
				return a.hasID
			}
			return a.hasID && closer(target, a.id, b.id)
		})
		if ctx.Err() == nil {
			considered := 0
			for _, c := range cands {
				if c.state == candFailed {
					continue
				}
				if considered >= K || inflight >= alpha {
					break
				}
				considered++
				if c.state != candNew {
					continue
				}
				c.state = candInflight
				inflight++
				go func(c *candidate) {
					r, err := s.query(ctx, c.addr, method, map[string]any{argKey: string(target[:])})
					results <- result{c, r, err}
				}(c)
			}
		}
		if inflight == 0 {
			break
		}
		res := <-results
		inflight--
		if res.err != nil {
			res.c.state = candFailed
			continue
		}
		res.c.state = candOK
		if id, ok := idField(res.r, "id"); ok {
			res.c.id, res.c.hasID = id, true
		}
		res.c.token, _ = res.r["token"].(string)
		if nodes, ok := res.r["nodes"].(string); ok {
			for i := 0; i+26 <= len(nodes); i += 26 {
				var id [20]byte
				copy(id[:], nodes[i:i+20])
				if peers := compact.ParsePeers([]byte(nodes[i+20:i+26]), 4); len(peers) == 1 {
					add(id, true, peers[0])
				}
			}
		}
		if onValues != nil {
			if vals, ok := res.r["values"].([]any); ok {
				var peers []netip.AddrPort
				for _, v := range vals {
					if s, ok := v.(string); ok {
						peers = append(peers, compact.ParsePeers([]byte(s), 4)...)
					}
				}
				if len(peers) > 0 {
					onValues(peers)
				}
			}
		}
	}

	var out []*candidate
	for _, c := range cands {
		if c.state == candOK && c.hasID {
			out = append(out, c)
			if len(out) == K {
				break
			}
		}
	}
	return out
}
