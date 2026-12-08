package session

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/compact"
	"shard/engine/metainfo"
)

func TestPickUnchoked(t *testing.T) {
	c := []chokeCandidate{
		{rate: 10},
		{rate: 500},
		{rate: 900, snubbed: true},
		{rate: 300},
		{rate: 50, fresh: true},
	}
	first := func(n int) int { return 0 }
	regular, opt := pickUnchoked(c, 4, -1, false, first)
	if len(regular) != 3 || regular[0] != 1 || regular[1] != 3 || regular[2] != 4 {
		t.Fatalf("regular = %v, want [1 3 4] (fastest, snubbed last)", regular)
	}
	if opt != 0 && opt != 2 {
		t.Fatalf("optimistic = %d, want a peer outside the regular set", opt)
	}
	// The current optimistic peer keeps its slot unless rotating.
	if _, o := pickUnchoked(c, 4, 2, false, first); o != 2 {
		t.Fatalf("optimistic should stay 2, got %d", o)
	}
	// A current optimistic peer that earned a regular slot frees the optimistic one.
	if r, o := pickUnchoked(c, 4, 1, false, first); o == 1 || len(r) != 3 {
		t.Fatalf("got regular %v optimistic %d", r, o)
	}
	if r, o := pickUnchoked(nil, 4, -1, true, first); len(r) != 0 || o != -1 {
		t.Fatal("no candidates should unchoke nobody")
	}
}

func stateClient(t *testing.T, stateDir string, cfg Config) *Client {
	t.Helper()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.StateDir = stateDir
	cfg.Logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func waitState(t *testing.T, tor *Torrent, want State, d time.Duration) Stats {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		s := tor.Stats()
		if s.State == want {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", want, s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func makeTorrent(t *testing.T) (*metainfo.MetaInfo, string) {
	t.Helper()
	src := t.TempDir()
	root := filepath.Join(src, "data")
	writeRandom(t, filepath.Join(root, "one.bin"), 400_000, 11)
	writeRandom(t, filepath.Join(root, "two.bin"), 123_456, 12)
	mi, _, err := metainfo.Create(root, 16<<10, nil)
	if err != nil {
		t.Fatal(err)
	}
	return mi, src
}

// After a clean restart the torrent comes back without rechecking; if a
// file changed while the client was closed, it is rechecked.
func TestRestartSkipsRecheck(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	state := t.TempDir()
	dst := t.TempDir()
	c1 := stateClient(t, state, Config{})
	tor, err := c1.AddTorrent(mi, AddOptions{Dir: dst})
	if err != nil {
		t.Fatal(err)
	}
	tor.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitDone(t, tor, 30*time.Second)
	c1.Close()

	if _, err := os.Stat(filepath.Join(state, "torrents", hex.EncodeToString(mi.InfoHash[:])+".json")); err != nil {
		t.Fatalf("no resume file: %v", err)
	}

	c2 := stateClient(t, state, Config{})
	restored := c2.Torrent(mi.InfoHash)
	if restored == nil {
		t.Fatal("torrent not restored")
	}
	s := waitState(t, restored, StateSeeding, 5*time.Second)
	if s.PiecesChecked != 0 || s.Downloaded != int64(mi.Info.TotalLength) || s.AddedAt.IsZero() || s.CompletedAt.IsZero() {
		t.Fatalf("restored stats: %+v", s)
	}
	c2.Close()

	// Touch a file: the next start must recheck everything.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dst, "data", "two.bin"), later, later); err != nil {
		t.Fatal(err)
	}
	c3 := stateClient(t, state, Config{})
	defer c3.Close()
	s = waitState(t, c3.Torrent(mi.InfoHash), StateSeeding, 5*time.Second)
	if s.PiecesChecked != s.PiecesTotal {
		t.Fatalf("expected a full recheck, checked %d/%d", s.PiecesChecked, s.PiecesTotal)
	}
}

func TestPauseAndStart(t *testing.T) {
	mi, src := makeTorrent(t)
	c := quietClient(t)
	tor, err := c.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, tor, StateSeeding, 5*time.Second)

	tor.Pause()
	if s := tor.Stats(); s.State != StatePaused || s.Peers != 0 {
		t.Fatalf("after pause: %+v", s)
	}
	tor.Start()
	if s := waitState(t, tor, StateSeeding, 5*time.Second); s.PiecesChecked != 0 {
		t.Fatalf("unchanged files should not be rechecked, checked %d", s.PiecesChecked)
	}

	tor.Recheck()
	if s := waitState(t, tor, StateSeeding, 5*time.Second); s.PiecesChecked != s.PiecesTotal {
		t.Fatalf("recheck checked %d/%d", s.PiecesChecked, s.PiecesTotal)
	}
}

func TestSeedRatioLimitPauses(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := stateClient(t, "", Config{SeedRatioLimit: 1.0})
	defer seeder.Close()
	st, err := seeder.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, st, StateSeeding, 5*time.Second)

	leech := quietClient(t)
	lt, err := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitDone(t, lt, 30*time.Second)

	s := waitState(t, st, StatePaused, 5*time.Second)
	if !s.Finished || s.Ratio < 1.0 {
		t.Fatalf("seeder: %+v", s)
	}
	// Starting it by hand lifts the limit for this torrent.
	st.Start()
	time.Sleep(1500 * time.Millisecond)
	if s := st.Stats(); s.State != StateSeeding || s.Finished {
		t.Fatalf("manual start should keep seeding: %+v", s)
	}
}

// A tracker added to a running torrent is announced to at once, and the
// peers it returns are used.
func TestAddTrackersWhileRunning(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer := compact.AppendPeer(nil, addrOf(seeder))
		fmt.Fprintf(w, "d8:intervali1800e5:peers%d:%se", len(peer), peer)
	}))
	defer srv.Close()

	leech := quietClient(t)
	lt, err := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, lt, StateDownloading, 5*time.Second)
	lt.AddTrackers([]string{srv.URL + "/announce"})
	waitDone(t, lt, 30*time.Second)
	if ts := lt.Trackers(); len(ts) != 1 || ts[0].Err != "" || ts[0].Peers != 1 {
		t.Fatalf("tracker status: %+v", ts)
	}
}

func TestRemoveDeletesDataAndState(t *testing.T) {
	mi, src := makeTorrent(t)
	state := t.TempDir()
	c := stateClient(t, state, Config{})
	defer c.Close()
	tor, err := c.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, tor, StateSeeding, 5*time.Second)
	if err := c.RemoveTorrent(tor, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "data")); !os.IsNotExist(err) {
		t.Fatalf("data folder still exists: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(state, "torrents"))
	if len(entries) != 0 || c.Torrent(mi.InfoHash) != nil {
		t.Fatalf("state left behind: %v", entries)
	}
}
