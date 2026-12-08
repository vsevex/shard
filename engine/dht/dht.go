// Package dht is a BitTorrent Mainline DHT node (BEP 5), IPv4 only.
//
// It answers ping, find_node, get_peers and announce_peer, and runs
// iterative lookups to find peers for an info hash and announce us.
package dht

import (
	"context"
	crand "crypto/rand"
	"crypto/sha1"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"shard/engine/bencode"
	"shard/engine/compact"
)

// DefaultBootstrap are well-known routers used when the table is empty.
var DefaultBootstrap = []string{
	"router.bittorrent.com:6881",
	"router.utorrent.com:6881",
	"dht.transmissionbt.com:6881",
	"dht.libtorrent.org:25401",
}

const (
	queryTimeout    = 3 * time.Second
	tokenLifetime   = 5 * time.Minute
	peerTTL         = 30 * time.Minute
	maxStoredHashes = 2000
	maxPeersPerHash = 200
	maxValues       = 50
)

var (
	errTimeout = errors.New("dht: query timed out")
	errClosed  = errors.New("dht: closed")
)

type Config struct {
	Addr      string   // UDP listen address, e.g. ":6881"
	ID        [20]byte // zero value: random
	Bootstrap []string // host:port routers; nil means DefaultBootstrap, empty means none
	Logger    *slog.Logger
}

type Server struct {
	conn      net.PacketConn
	id        [20]byte
	log       *slog.Logger
	bootstrap []string
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup

	mu         sync.Mutex
	table      *table
	calls      map[string]*call
	tidSeq     uint16
	store      map[[20]byte]map[netip.AddrPort]time.Time
	secret     [20]byte
	prevSecret [20]byte
	rotatedAt  time.Time
}

type call struct {
	addr netip.AddrPort
	ch   chan reply
}

type reply struct {
	r   map[string]any
	err error
}

func New(cfg Config) (*Server, error) {
	conn, err := net.ListenPacket("udp4", cfg.Addr)
	if err != nil {
		return nil, err
	}
	id := cfg.ID
	if id == ([20]byte{}) {
		crand.Read(id[:])
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	boot := cfg.Bootstrap
	if boot == nil {
		boot = DefaultBootstrap
	}
	s := &Server{
		conn:      conn,
		id:        id,
		log:       log.With("component", "dht"),
		bootstrap: boot,
		table:     &table{self: id},
		calls:     map[string]*call{},
		store:     map[[20]byte]map[netip.AddrPort]time.Time{},
		rotatedAt: time.Now(),
	}
	crand.Read(s.secret[:])
	s.prevSecret = s.secret
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.wg.Add(2)
	go s.readLoop()
	go s.maintain()
	return s, nil
}

func (s *Server) ID() [20]byte { return s.id }

func (s *Server) LocalAddr() netip.AddrPort {
	return s.conn.LocalAddr().(*net.UDPAddr).AddrPort()
}

// Size is the number of nodes in the routing table.
func (s *Server) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.table.size()
}

// Nodes returns the addresses of healthy nodes, for saving across restarts.
func (s *Server) Nodes() []netip.AddrPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.table.addrs()
}

// AddNode pings addr and adds it to the table if it answers. Use it for
// saved nodes and for peers that send a PORT message.
func (s *Server) AddNode(addr netip.AddrPort) {
	if !addr.Addr().Is4() || addr.Port() == 0 {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_, _ = s.query(s.ctx, addr, "ping", map[string]any{})
	}()
}

func (s *Server) Close() {
	s.cancel()
	s.conn.Close()
	s.wg.Wait()
}

// ---- transport ----

func (s *Server) readLoop() {
	defer s.wg.Done()
	buf := make([]byte, 4096)
	for {
		n, from, err := s.conn.ReadFrom(buf)
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			continue // e.g. ICMP port unreachable surfacing on Windows
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		ap := ua.AddrPort()
		addr := netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		v, err := bencode.Decode(buf[:n])
		if err != nil {
			continue
		}
		msg, ok := v.(map[string]any)
		if !ok {
			continue
		}
		tid, _ := msg["t"].(string)
		switch msg["y"] {
		case "q":
			s.handleQuery(addr, tid, msg)
		case "r", "e":
			s.handleReply(addr, tid, msg)
		}
	}
}

func (s *Server) handleReply(addr netip.AddrPort, tid string, msg map[string]any) {
	s.mu.Lock()
	c := s.calls[tid]
	if c == nil || c.addr != addr {
		s.mu.Unlock()
		return // unknown transaction or spoofed source
	}
	delete(s.calls, tid)
	s.mu.Unlock()

	if msg["y"] == "e" {
		c.ch <- reply{err: fmt.Errorf("dht: remote error %v", msg["e"])}
		return
	}
	r, ok := msg["r"].(map[string]any)
	if !ok {
		c.ch <- reply{err: errors.New("dht: malformed reply")}
		return
	}
	c.ch <- reply{r: r}
}

// query sends one KRPC query and waits for its reply. Nodes that answer
// are added to the routing table; nodes that time out are penalized.
func (s *Server) query(ctx context.Context, addr netip.AddrPort, method string, args map[string]any) (map[string]any, error) {
	args["id"] = string(s.id[:])
	s.mu.Lock()
	var tid string
	for {
		s.tidSeq++
		tid = string([]byte{byte(s.tidSeq >> 8), byte(s.tidSeq)})
		if s.calls[tid] == nil {
			break
		}
	}
	c := &call{addr: addr, ch: make(chan reply, 1)}
	s.calls[tid] = c
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.calls[tid] == c {
			delete(s.calls, tid)
		}
		s.mu.Unlock()
	}()

	pkt, err := bencode.Encode(map[string]any{"t": tid, "y": "q", "q": method, "a": args})
	if err != nil {
		return nil, err
	}
	if _, err := s.conn.WriteTo(pkt, net.UDPAddrFromAddrPort(addr)); err != nil {
		return nil, err
	}
	timer := time.NewTimer(queryTimeout)
	defer timer.Stop()
	select {
	case rep := <-c.ch:
		if rep.err != nil {
			return nil, rep.err
		}
		if id, ok := idField(rep.r, "id"); ok && id != s.id {
			s.mu.Lock()
			s.table.add(id, addr, true)
			s.mu.Unlock()
		}
		return rep.r, nil
	case <-timer.C:
		s.mu.Lock()
		s.table.failed(addr)
		s.mu.Unlock()
		return nil, errTimeout
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.ctx.Done():
		return nil, errClosed
	}
}

func (s *Server) send(addr netip.AddrPort, msg map[string]any) {
	if pkt, err := bencode.Encode(msg); err == nil {
		_, _ = s.conn.WriteTo(pkt, net.UDPAddrFromAddrPort(addr))
	}
}

func (s *Server) respond(addr netip.AddrPort, tid string, r map[string]any) {
	r["id"] = string(s.id[:])
	s.send(addr, map[string]any{"t": tid, "y": "r", "r": r})
}

func (s *Server) respondError(addr netip.AddrPort, tid string, code int, text string) {
	s.send(addr, map[string]any{"t": tid, "y": "e", "e": []any{code, text}})
}

// ---- serving queries ----

func (s *Server) handleQuery(addr netip.AddrPort, tid string, msg map[string]any) {
	a, _ := msg["a"].(map[string]any)
	id, ok := idField(a, "id")
	if !ok {
		s.respondError(addr, tid, 203, "missing id")
		return
	}
	if id != s.id {
		s.mu.Lock()
		s.table.add(id, addr, false) // fills free space only
		s.mu.Unlock()
	}
	switch q, _ := msg["q"].(string); q {
	case "ping":
		s.respond(addr, tid, map[string]any{})
	case "find_node":
		target, ok := idField(a, "target")
		if !ok {
			s.respondError(addr, tid, 203, "missing target")
			return
		}
		s.respond(addr, tid, map[string]any{"nodes": s.compactClosest(target)})
	case "get_peers":
		ih, ok := idField(a, "info_hash")
		if !ok {
			s.respondError(addr, tid, 203, "missing info_hash")
			return
		}
		r := map[string]any{"token": s.token(addr.Addr()), "nodes": s.compactClosest(ih)}
		if peers := s.peersFor(ih); len(peers) > 0 {
			values := make([]any, len(peers))
			for i, p := range peers {
				values[i] = string(compact.AppendPeer(nil, p))
			}
			r["values"] = values
		}
		s.respond(addr, tid, r)
	case "announce_peer":
		ih, ok := idField(a, "info_hash")
		token, _ := a["token"].(string)
		if !ok || !s.validToken(token, addr.Addr()) {
			s.respondError(addr, tid, 203, "bad token")
			return
		}
		port := addr.Port()
		if implied, _ := a["implied_port"].(int64); implied == 0 {
			if p, ok := a["port"].(int64); ok && p > 0 && p < 65536 {
				port = uint16(p)
			}
		}
		s.storePeer(ih, netip.AddrPortFrom(addr.Addr(), port))
		s.respond(addr, tid, map[string]any{})
	default:
		s.respondError(addr, tid, 204, "method unknown")
	}
}

func (s *Server) compactClosest(target [20]byte) string {
	s.mu.Lock()
	nodes := s.table.closest(target, K)
	s.mu.Unlock()
	var b []byte
	for _, n := range nodes {
		b = append(b, n.id[:]...)
		b = compact.AppendPeer(b, n.addr)
	}
	return string(b)
}

func (s *Server) token(ip netip.Addr) string {
	s.mu.Lock()
	secret := s.secret
	s.mu.Unlock()
	return makeToken(secret, ip)
}

func makeToken(secret [20]byte, ip netip.Addr) string {
	h := sha1.New()
	h.Write(secret[:])
	h.Write(ip.AsSlice())
	return string(h.Sum(nil)[:8])
}

func (s *Server) validToken(tok string, ip netip.Addr) bool {
	s.mu.Lock()
	cur, prev := s.secret, s.prevSecret
	s.mu.Unlock()
	return tok != "" && (tok == makeToken(cur, ip) || tok == makeToken(prev, ip))
}

func (s *Server) storePeer(ih [20]byte, p netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.store[ih]
	if m == nil {
		if len(s.store) >= maxStoredHashes {
			return
		}
		m = map[netip.AddrPort]time.Time{}
		s.store[ih] = m
	}
	if _, ok := m[p]; !ok && len(m) >= maxPeersPerHash {
		return
	}
	m[p] = time.Now()
}

func (s *Server) peersFor(ih [20]byte) []netip.AddrPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []netip.AddrPort
	for p, t := range s.store[ih] {
		if time.Since(t) > peerTTL {
			delete(s.store[ih], p)
			continue
		}
		if len(out) < maxValues {
			out = append(out, p)
		}
	}
	return out
}

// ---- maintenance ----

func (s *Server) maintain() {
	defer s.wg.Done()
	s.bootstrapIfSmall()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
		s.mu.Lock()
		if time.Since(s.rotatedAt) >= tokenLifetime {
			s.prevSecret = s.secret
			crand.Read(s.secret[:])
			s.rotatedAt = time.Now()
		}
		for ih, m := range s.store {
			for p, t := range m {
				if time.Since(t) > peerTTL {
					delete(m, p)
				}
			}
			if len(m) == 0 {
				delete(s.store, ih)
			}
		}
		s.mu.Unlock()
		if n%5 == 0 {
			s.bootstrapIfSmall()
		}
		if n%15 == 0 {
			var target [20]byte
			crand.Read(target[:])
			ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
			s.lookup(ctx, target, "find_node", nil)
			cancel()
		}
	}
}

// bootstrapIfSmall fills a near-empty table with a lookup of our own ID.
func (s *Server) bootstrapIfSmall() {
	if s.Size() >= 16 {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	s.lookup(ctx, s.id, "find_node", nil)
	s.log.Debug("bootstrap finished", "nodes", s.Size())
}

func idField(d map[string]any, key string) ([20]byte, bool) {
	var id [20]byte
	v, ok := d[key].(string)
	if !ok || len(v) != 20 {
		return id, false
	}
	copy(id[:], v)
	return id, true
}
