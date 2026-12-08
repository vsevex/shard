package dht

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"
)

func newTestNode(t *testing.T, bootstrap []string) *Server {
	t.Helper()
	s, err := New(Config{
		Addr:      "127.0.0.1:0",
		Bootstrap: bootstrap,
		Logger:    slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestTableOrdering(t *testing.T) {
	tb := &table{}
	tb.self[0] = 0x00
	ids := []byte{0x80, 0x40, 0x01, 0xC0}
	for i, b := range ids {
		var id [20]byte
		id[0] = b
		tb.add(id, netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)}), 6881), true)
	}
	var target [20]byte
	target[0] = 0x41
	got := tb.closest(target, 2)
	if len(got) != 2 || got[0].id[0] != 0x40 || got[1].id[0] != 0x01 {
		t.Fatalf("closest = %x %x", got[0].id[0], got[1].id[0])
	}
	if tb.bucketIndex(got[0].id) != 1 {
		t.Fatalf("bucket of 0x40.. = %d, want 1", tb.bucketIndex(got[0].id))
	}
}

// A small DHT on loopback: one node announces a peer, another finds it.
func TestAnnounceAndFind(t *testing.T) {
	router := newTestNode(t, []string{})
	boot := []string{router.LocalAddr().String()}
	var nodes []*Server
	for i := 0; i < 10; i++ {
		nodes = append(nodes, newTestNode(t, boot))
	}
	deadline := time.Now().Add(10 * time.Second)
	for _, n := range nodes {
		for n.Size() == 0 {
			if time.Now().After(deadline) {
				t.Fatal("nodes did not bootstrap")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	var ih [20]byte
	copy(ih[:], "shard-test-infohash!")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	nodes[2].GetPeers(ctx, ih, 51413, nil)

	var mu sync.Mutex
	var found []netip.AddrPort
	nodes[7].GetPeers(ctx, ih, 0, func(ps []netip.AddrPort) {
		mu.Lock()
		found = append(found, ps...)
		mu.Unlock()
	})
	want := netip.MustParseAddrPort("127.0.0.1:51413")
	for _, p := range found {
		if p == want {
			return
		}
	}
	t.Fatalf("announced peer not found; got %v", found)
}

func TestRejectsBadToken(t *testing.T) {
	a := newTestNode(t, []string{})
	b := newTestNode(t, []string{})
	_, err := b.query(context.Background(), a.LocalAddr(), "announce_peer", map[string]any{
		"info_hash": string(make([]byte, 20)), "port": 1234, "token": "forged",
	})
	if err == nil {
		t.Fatal("announce with a forged token was accepted")
	}
	if len(a.peersFor([20]byte{})) != 0 {
		t.Fatal("peer stored despite bad token")
	}
}
