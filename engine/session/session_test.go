package session

import (
	"bytes"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/metainfo"
)

func quietClient(t *testing.T) *Client {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	c, err := NewClient(Config{ListenAddr: "127.0.0.1:0", Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func addrOf(c *Client) netip.AddrPort {
	return netip.MustParseAddrPort(fmt.Sprintf("127.0.0.1:%d", c.Port()))
}

func writeRandom(t *testing.T, path string, size int, seed uint64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(seed, seed))
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitDone(t *testing.T, tor *Torrent, d time.Duration) {
	t.Helper()
	select {
	case <-tor.Done():
	case <-time.After(d):
		t.Fatalf("timed out: %+v", tor.Stats())
	}
}

func sameFiles(t *testing.T, a, b string, rel ...string) {
	t.Helper()
	for _, r := range rel {
		x, err1 := os.ReadFile(filepath.Join(a, r))
		y, err2 := os.ReadFile(filepath.Join(b, r))
		if err1 != nil || err2 != nil || !bytes.Equal(x, y) {
			t.Fatalf("%s differs (%v, %v)", r, err1, err2)
		}
	}
}

// One seeder, two leechers: leecher B only knows about leecher A, so it can
// only finish if A re-shares pieces it downloaded.
func TestSwarmTransfer(t *testing.T) {
	src := t.TempDir()
	root := filepath.Join(src, "payload")
	writeRandom(t, filepath.Join(root, "a.bin"), 1<<20+123, 1)
	writeRandom(t, filepath.Join(root, "sub", "b.bin"), 300_000, 2)
	writeRandom(t, filepath.Join(root, "sub", "empty"), 0, 3)
	mi, _, err := metainfo.Create(root, 32<<10, nil)
	if err != nil {
		t.Fatal(err)
	}

	seeder := quietClient(t)
	st, err := seeder.AddTorrent(mi, AddOptions{Dir: src})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, st, 10*time.Second)

	leechA := quietClient(t)
	dirA := t.TempDir()
	ta, err := leechA.AddTorrent(mi, AddOptions{Dir: dirA})
	if err != nil {
		t.Fatal(err)
	}
	ta.AddPeers([]netip.AddrPort{addrOf(seeder)})

	leechB := quietClient(t)
	dirB := t.TempDir()
	tb, err := leechB.AddTorrent(mi, AddOptions{Dir: dirB})
	if err != nil {
		t.Fatal(err)
	}
	tb.AddPeers([]netip.AddrPort{addrOf(leechA)})

	waitDone(t, ta, 30*time.Second)
	waitDone(t, tb, 30*time.Second)

	files := []string{"payload/a.bin", "payload/sub/b.bin", "payload/sub/empty"}
	sameFiles(t, src, dirA, files...)
	sameFiles(t, src, dirB, files...)
	if s := st.Stats(); s.Uploaded == 0 {
		t.Error("seeder reports no upload")
	}
	if s := ta.Stats(); s.Uploaded == 0 {
		t.Error("leecher A never re-shared to B")
	}
}

// A partially present download is rechecked and only the rest is fetched.
func TestResumeFromPartialData(t *testing.T) {
	src := t.TempDir()
	file := filepath.Join(src, "single.bin")
	writeRandom(t, file, 500_000, 9)
	mi, _, err := metainfo.Create(file, 16<<10, nil)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	data, _ := os.ReadFile(file)
	partial := append([]byte(nil), data[:200_000]...)
	partial[20_000] ^= 0xFF // corrupt piece 1
	if err := os.WriteFile(filepath.Join(dst, "single.bin"), partial, 0o644); err != nil {
		t.Fatal(err)
	}

	seeder := quietClient(t)
	if _, err := seeder.AddTorrent(mi, AddOptions{Dir: src}); err != nil {
		t.Fatal(err)
	}
	leech := quietClient(t)
	tl, err := leech.AddTorrent(mi, AddOptions{Dir: dst})
	if err != nil {
		t.Fatal(err)
	}
	tl.AddPeers([]netip.AddrPort{addrOf(seeder)})
	waitDone(t, tl, 30*time.Second)
	sameFiles(t, src, dst, "single.bin")
	if s := tl.Stats(); s.Downloaded >= int64(len(data)) {
		t.Errorf("downloaded %d bytes; valid pieces should not be fetched again", s.Downloaded)
	}
}
