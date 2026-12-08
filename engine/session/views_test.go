package session

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shard/engine/magnet"
	"shard/engine/metainfo"
)

func TestViews(t *testing.T) {
	src := t.TempDir()
	root := filepath.Join(src, "payload")
	writeRandom(t, filepath.Join(root, "a.bin"), 100_000, 1)
	writeRandom(t, filepath.Join(root, "b.bin"), 50_000, 2)
	mi, _, err := metainfo.Create(root, 32<<10, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The seeder lacks b.bin, so pieces 3 (a/b boundary) and 4 never verify
	// and both sides stay connected.
	if err := os.Remove(filepath.Join(root, "b.bin")); err != nil {
		t.Fatal(err)
	}
	seeder := quietClient(t)
	st, err := seeder.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, st, StateDownloading, 10*time.Second)
	const piece = 32 << 10

	files := st.Files()
	if len(files) != 2 || files[0].Path != "payload/a.bin" || files[1].Path != "payload/b.bin" {
		t.Fatalf("files = %+v", files)
	}
	if files[0].Completed != 3*piece || files[1].Completed != 0 {
		t.Errorf("completed = %d, %d; want %d, 0", files[0].Completed, files[1].Completed, 3*piece)
	}
	if pm := st.PieceMap(5); string(pm) != string([]byte{200, 200, 200, 0, 0}) {
		t.Errorf("seeder piece map = %v", pm)
	}
	if pm := st.PieceMap(2); pm[0] != 200 || pm[1] != 66 {
		t.Errorf("bucketed piece map = %v", pm) // buckets [0,2) and [2,5)
	}
	if n := len(st.PieceMap(1000)); n != 5 {
		t.Errorf("piece map not capped at piece count: %d", n)
	}

	leech := quietClient(t)
	lt, err := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, lt, StateDownloading, 5*time.Second)
	for _, f := range lt.Files() {
		if f.Completed != 0 {
			t.Errorf("%s: completed %d before download", f.Path, f.Completed)
		}
	}
	if pm := lt.PieceMap(5); string(pm) != string(make([]byte, 5)) {
		t.Errorf("leecher piece map = %v", pm)
	}

	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})
	deadline := time.Now().Add(10 * time.Second)
	for lt.Stats().PiecesHave < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := lt.Files()[0].Completed; got != 3*piece {
		t.Errorf("leecher a.bin completed = %d", got)
	}
	peers := lt.Peers()
	if len(peers) != 1 {
		t.Fatalf("peers = %+v", peers)
	}
	if p := peers[0]; p.Inbound || p.Progress != 0.6 || !strings.Contains(p.Client, "shard") || !strings.Contains(p.Flags, "E") {
		t.Errorf("peer = %+v", p)
	}
	if sp := st.Peers(); len(sp) != 1 || !sp[0].Inbound || !strings.Contains(sp[0].Flags, "I") {
		t.Errorf("seeder's view of peer = %+v", sp)
	}

	m, err := magnet.Parse(lt.Magnet())
	if err != nil || m.InfoHash != mi.InfoHash {
		t.Errorf("magnet round trip: %v %v", m, err)
	}

	if s := leech.Stats(); s.Torrents != 1 || s.Port != leech.Port() {
		t.Errorf("client stats = %+v", s)
	}
}
