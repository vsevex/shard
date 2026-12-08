package session

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/metainfo"
)

func TestFilePriorities(t *testing.T) {
	src := t.TempDir()
	root := filepath.Join(src, "set")
	writeRandom(t, filepath.Join(root, "a.bin"), 100_000, 1)
	writeRandom(t, filepath.Join(root, "b.bin"), 300_000, 2)
	writeRandom(t, filepath.Join(root, "c.bin"), 100_000, 3)
	mi, _, err := metainfo.Create(root, 32<<10, nil)
	if err != nil {
		t.Fatal(err)
	}
	seeder := quietClient(t)
	st, _ := seeder.AddTorrent(mi, AddOptions{Dir: src})
	waitDone(t, st, 10*time.Second)

	state, dst := t.TempDir(), t.TempDir()
	leech := stateClient(t, state, Config{})
	lt, _ := leech.AddTorrent(mi, AddOptions{Dir: dst, Paused: true})
	if err := lt.SetFilePriority([]int{1}, PrioritySkip); err != nil {
		t.Fatal(err)
	}
	if err := lt.SetFilePriority([]int{2}, PriorityHigh); err != nil {
		t.Fatal(err)
	}
	if err := lt.SetFilePriority([]int{7}, PriorityHigh); err == nil {
		t.Fatal("bad index accepted")
	}
	lt.Start()
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	s := waitState(t, lt, StateSeeding, 10*time.Second)
	if s.WantedLength != 200_000 || s.WantedCompleted != 200_000 {
		t.Errorf("wanted %d / %d", s.WantedCompleted, s.WantedLength)
	}
	// Only the two boundary pieces of b were fetched: 32 KiB-aligned
	// pieces 3 and 12 cover the edges of the 300 kB middle file.
	if s.BytesCompleted > 200_000+2*(32<<10) {
		t.Errorf("fetched %d bytes; skipped file was downloaded", s.BytesCompleted)
	}
	sameFiles(t, src, dst, "set/a.bin", "set/c.bin")
	files := lt.Files()
	if files[1].Priority != PrioritySkip || files[2].Priority != PriorityHigh || files[0].Priority != PriorityNormal {
		t.Errorf("priorities = %+v", files)
	}

	// Priorities survive a restart.
	leech.Close()
	leech = stateClient(t, state, Config{})
	defer leech.Close()
	lt = leech.Torrent(mi.InfoHash)
	waitState(t, lt, StateSeeding, 5*time.Second)
	if f := lt.Files(); f[1].Priority != PrioritySkip {
		t.Fatalf("after restart: %+v", f)
	}

	// Wanting the skipped file again resumes the download.
	if err := lt.SetFilePriority([]int{1}, PriorityNormal); err != nil {
		t.Fatal(err)
	}
	if st := lt.Stats().State; st != StateDownloading {
		t.Fatalf("state after unskip = %s", st)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitState(t, lt, StateSeeding, 10*time.Second)
	sameFiles(t, src, dst, "set/a.bin", "set/b.bin", "set/c.bin")
	if _, err := os.Stat(filepath.Join(state, "torrents")); err != nil {
		t.Fatal(err)
	}
}
