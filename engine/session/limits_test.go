package session

import (
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"shard/engine/metainfo"
)

// A seeder's upload limit slows the transfer; lifting it mid-way speeds it up.
func TestUploadLimit(t *testing.T) {
	src := t.TempDir()
	root := filepath.Join(src, "payload")
	writeRandom(t, filepath.Join(root, "big.bin"), 3<<20, 7)
	mi, _, err := metainfo.Create(root, 64<<10, nil)
	if err != nil {
		t.Fatal(err)
	}

	seeder := stateClient(t, "", Config{UploadLimit: 512 << 10})
	defer seeder.Close()
	st, _ := seeder.AddTorrent(mi, AddOptions{Dir: src})
	waitDone(t, st, 10*time.Second)

	leech := quietClient(t)
	lt, _ := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	lt.AddPeers([]netip.AddrPort{addrOf(seeder)})

	time.Sleep(2 * time.Second)
	got := lt.Stats().BytesCompleted
	// 2 s at 512 KiB/s plus a small burst: well under 1.5 MiB.
	if got > 3<<19 {
		t.Fatalf("limited seeder sent %d bytes in 2 s", got)
	}
	if got == 0 {
		t.Fatal("nothing transferred")
	}

	seeder.SetRateLimits(0, 0)
	if d, u := seeder.RateLimits(); d != 0 || u != 0 {
		t.Fatalf("limits = %d, %d", d, u)
	}
	waitDone(t, lt, 5*time.Second) // the remaining ~2 MiB would take 4 s limited
}

// A BT-SEARCH from the LAN (sent here by unicast to the group port, which
// the listening socket also receives) makes the leecher connect.
func TestLSDPeerFound(t *testing.T) {
	mi, src := makeTorrent(t)
	seeder := quietClient(t)
	st, _ := seeder.AddTorrent(mi, AddOptions{Dir: src})
	waitDone(t, st, 10*time.Second)

	const group = "239.192.152.143:16774"
	leech := stateClient(t, "", Config{LSD: true, LSDAddr: group})
	defer leech.Close()
	if leech.lsd == nil {
		t.Skip("multicast unavailable")
	}
	lt, _ := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
	waitState(t, lt, StateDownloading, 5*time.Second)

	c, err := net.Dial("udp4", "127.0.0.1:16774")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "BT-SEARCH * HTTP/1.1\r\nHost: %s\r\nPort: %d\r\nInfohash: %x\r\ncookie: x\r\n\r\n\r\n", group, seeder.Port(), mi.InfoHash)
	waitDone(t, lt, 10*time.Second)
}
