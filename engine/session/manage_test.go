package session

import (
	"bytes"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shard/engine/ipfilter"
)

func TestStreamWhileDownloading(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}
	leech := quietClient(t)
	dst := t.TempDir()
	lt, err := leech.AddTorrent(mi, AddOptions{Dir: dst, Paused: true})
	if err != nil {
		t.Fatal(err)
	}
	r, err := lt.OpenFile(1) // starts the paused torrent
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})

	want, _ := os.ReadFile(filepath.Join(src, "data", "two.bin"))
	if _, err := r.Seek(int64(len(want)/2), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	tail := make([]byte, len(want)-len(want)/2)
	done := make(chan error, 1)
	go func() { _, err := io.ReadFull(r, tail); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("stream read timed out")
	}
	if !bytes.Equal(tail, want[len(want)/2:]) {
		t.Fatal("streamed data differs")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(all, want) {
		t.Fatalf("full read: %v, equal=%v", err, bytes.Equal(all, want))
	}
}

func TestMoveAndCategory(t *testing.T) {
	mi, src := makeTorrent(t)
	state := t.TempDir()
	c := stateClient(t, state, Config{})
	tor, err := c.AddTorrent(mi, AddOptions{Dir: src, Category: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, tor, StateSeeding, 10*time.Second)
	dst := filepath.Join(t.TempDir(), "moved")
	if err := tor.Move(dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "data")); !os.IsNotExist(err) {
		t.Errorf("old folder still there: %v", err)
	}
	s := waitState(t, tor, StateSeeding, 10*time.Second)
	if s.SaveDir != dst || s.PiecesChecked != 0 {
		t.Errorf("after move: dir %q, checked %d (should not recheck)", s.SaveDir, s.PiecesChecked)
	}
	c.Close()

	c = stateClient(t, state, Config{})
	defer c.Close()
	tor = c.Torrent(mi.InfoHash)
	if tor.Category() != "linux" || tor.SaveDir() != dst {
		t.Fatalf("after restart: category %q dir %q", tor.Category(), tor.SaveDir())
	}
}

func TestIPFilter(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}
	leech := quietClient(t)
	f, err := ipfilter.Parse(strings.NewReader("loopback:127.0.0.0-127.255.255.255\n"))
	if err != nil {
		t.Fatal(err)
	}
	leech.SetIPFilter(f)
	lt, _ := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	time.Sleep(1500 * time.Millisecond)
	if s := lt.Stats(); s.Peers != 0 || s.KnownPeers != 0 {
		t.Fatalf("blocked peer used: %+v", s)
	}
	if leech.Blocked() == 0 {
		t.Fatal("block not counted")
	}
	leech.SetIPFilter(nil)
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitDone(t, lt, 10*time.Second)
}
