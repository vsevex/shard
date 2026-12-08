package session

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/magnet"
)

func TestAddWithFilePriorities(t *testing.T) {
	mi, src := makeTorrent(t)
	if files := VisibleFiles(&mi.Info); len(files) != 2 || files[0].Path != "data/one.bin" {
		t.Fatalf("visible files = %+v", files)
	}
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	leech := quietClient(t)
	if _, err := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir(), Files: []Priority{PrioritySkip}}); err == nil {
		t.Fatal("wrong number of priorities accepted")
	}
	dst := t.TempDir()
	lt, err := leech.AddTorrent(mi, AddOptions{Dir: dst, Files: []Priority{PrioritySkip, PriorityNormal}})
	if err != nil {
		t.Fatal(err)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitState(t, lt, StateSeeding, 10*time.Second)
	sameFiles(t, src, dst, "data/two.bin")
	if f := lt.Files(); f[0].Priority != PrioritySkip || f[1].Priority != PriorityNormal {
		t.Fatalf("priorities = %+v", f)
	}
}

func TestMagnetSelectFiles(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	leech := quietClient(t)
	dst := t.TempDir()
	lt, err := leech.AddMagnet(&magnet.Magnet{InfoHash: mi.InfoHash}, AddOptions{Dir: dst, SelectFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if lt.Stats().NeedsFiles {
		t.Fatal("needs files before metadata")
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	deadline := time.Now().Add(15 * time.Second)
	for !lt.Stats().NeedsFiles {
		if time.Now().After(deadline) {
			t.Fatalf("never asked for files: %+v", lt.Stats())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s := lt.Stats(); s.State != StatePaused {
		t.Fatalf("state while choosing = %s", s.State)
	}
	if _, err := os.Stat(filepath.Join(dst, "data")); err == nil {
		t.Fatal("data written before files were chosen")
	}
	if err := lt.ConfirmFiles([]Priority{PriorityHigh, PrioritySkip}, true); err != nil {
		t.Fatal(err)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	s := waitState(t, lt, StateSeeding, 15*time.Second)
	if s.NeedsFiles {
		t.Fatal("still needs files")
	}
	sameFiles(t, src, dst, "data/one.bin")
}

// Choosing the folder and "everything" before a magnet's metadata arrives:
// it moves without interrupting the fetch and downloads all files after.
func TestMagnetChooseBeforeMetadata(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}

	leech := quietClient(t)
	lt, err := leech.AddMagnet(&magnet.Magnet{InfoHash: mi.InfoHash}, AddOptions{Dir: t.TempDir(), SelectFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := lt.ConfirmFiles([]Priority{PriorityNormal}, true); err == nil {
		t.Fatal("per-file choice accepted before metadata")
	}
	dst := t.TempDir()
	if err := lt.Move(dst); err != nil {
		t.Fatal(err)
	}
	if s := lt.Stats(); s.State != StateMetadata || lt.SaveDir() != dst {
		t.Fatalf("after move: state %s, dir %s", s.State, lt.SaveDir())
	}
	if err := lt.ConfirmFiles(nil, true); err != nil {
		t.Fatal(err)
	}
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	s := waitState(t, lt, StateSeeding, 15*time.Second)
	if s.NeedsFiles {
		t.Fatal("asked for files after choosing everything")
	}
	sameFiles(t, src, dst, "data/one.bin", "data/two.bin")
}
