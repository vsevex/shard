package session

import (
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/dht"
	"shard/engine/magnet"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func knows(tor *Torrent, addr netip.AddrPort) bool {
	tor.mu.Lock()
	defer tor.mu.Unlock()
	_, ok := tor.known[addr]
	return ok
}

// A magnet with only a peer address fetches the info dictionary over
// ut_metadata, then downloads normally.
func TestMagnetFetchesMetadata(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	leech := quietClient(t)
	dst := t.TempDir()
	lt, err := leech.AddMagnet(&magnet.Magnet{InfoHash: mi.InfoHash, Name: "from-magnet"}, AddOptions{Dir: dst})
	if err != nil {
		t.Fatal(err)
	}
	if s := lt.Stats(); s.State != StateMetadata || s.HasMetadata || s.Name != "from-magnet" {
		t.Fatalf("before metadata: %+v", s)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitDone(t, lt, 30*time.Second)

	if got := lt.MetaInfo(); got == nil || got.InfoHash != mi.InfoHash || lt.Name() != "data" {
		t.Fatalf("metadata not installed: %v %q", got, lt.Name())
	}
	sameFiles(t, src, dst, "data/one.bin", "data/two.bin")
}

// A trackerless magnet finds its seeder through the DHT alone.
func TestMagnetViaDHT(t *testing.T) {
	oldRetry := dhtRetry
	dhtRetry = 300 * time.Millisecond
	defer func() { dhtRetry = oldRetry }()

	router, err := dht.New(dht.Config{Addr: "127.0.0.1:0", Bootstrap: []string{}, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	boot := []string{router.LocalAddr().String()}

	mi, src := makeTorrent(t)
	seeder := stateClient(t, "", Config{DHT: true, DHTBootstrap: boot})
	defer seeder.Close()
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	leech := stateClient(t, "", Config{DHT: true, DHTBootstrap: boot})
	defer leech.Close()
	dst := t.TempDir()
	lt, err := leech.AddMagnet(&magnet.Magnet{InfoHash: mi.InfoHash}, AddOptions{Dir: dst})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, lt, 30*time.Second)
	sameFiles(t, src, dst, "data/one.bin", "data/two.bin")
}

// A and B both connect to S, and nobody can finish (S only has part of
// the data), so the connections last. S tells B about A through PEX,
// using the listen port A gave in its extension handshake.
func TestPeerExchange(t *testing.T) {
	old := pexInterval
	pexInterval = 1
	defer func() { pexInterval = old }()

	mi, src := makeTorrent(t)
	if err := os.Remove(filepath.Join(src, "data", "two.bin")); err != nil {
		t.Fatal(err)
	}
	s := quietClient(t)
	ts, err := s.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, ts, StateDownloading, 5*time.Second)

	a := quietClient(t)
	ta, err := a.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ta.AddPeers([]netip.AddrPort{addrOf(s)})
	b := quietClient(t)
	tb, err := b.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tb.AddPeers([]netip.AddrPort{addrOf(s)})

	deadline := time.Now().Add(10 * time.Second)
	for !knows(tb, addrOf(a)) {
		if time.Now().After(deadline) {
			t.Fatal("B never learned A's address through PEX")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A magnet saved before its metadata arrived comes back still fetching it.
func TestMagnetSurvivesRestart(t *testing.T) {
	state := t.TempDir()
	var ih [20]byte
	copy(ih[:], "restart-me-magnet!!!")
	c1 := stateClient(t, state, Config{})
	if _, err := c1.AddMagnet(&magnet.Magnet{InfoHash: ih, Name: "pending", Trackers: []string{"udp://127.0.0.1:1/announce"}}, AddOptions{Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	c1.Close()
	if _, err := os.Stat(filepath.Join(state, "torrents")); err != nil {
		t.Fatal(err)
	}

	c2 := stateClient(t, state, Config{})
	defer c2.Close()
	tor := c2.Torrent(ih)
	if tor == nil {
		t.Fatal("magnet not restored")
	}
	if s := tor.Stats(); s.State != StateMetadata || s.Name != "pending" {
		t.Fatalf("restored magnet: %+v", s)
	}
}
