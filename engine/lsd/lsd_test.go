package lsd

import (
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	msg := "BT-SEARCH * HTTP/1.1\r\nHost: 239.192.152.143:6771\r\nPort: 51413\r\n" +
		"Infohash: 0123456789abcdef0123456789ABCDEF01234567\r\nInfohash: zz\r\ncookie: abc\r\n\r\n\r\n"
	ihs, port, cookie, ok := parse([]byte(msg))
	if !ok || port != 51413 || cookie != "abc" || len(ihs) != 1 || ihs[0][19] != 0x67 {
		t.Fatal(ihs, port, cookie, ok)
	}
	for _, bad := range []string{"GET / HTTP/1.1\r\n\r\n", "BT-SEARCH * HTTP/1.1\r\nPort: 0\r\nInfohash: 0123456789abcdef0123456789abcdef01234567\r\n\r\n"} {
		if _, _, _, ok := parse([]byte(bad)); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Two services on one machine hear each other through multicast loopback,
// but not themselves.
func TestAnnounce(t *testing.T) {
	const group = "239.192.152.143:16771" // not the real port
	type hit struct {
		ih   [20]byte
		peer netip.AddrPort
	}
	got := make(chan hit, 8)
	a, err := Start(group, 1111, func(ih [20]byte, p netip.AddrPort) { got <- hit{ih, p} }, slog.Default())
	if err != nil {
		t.Skip("multicast unavailable:", err)
	}
	defer a.Close()
	b, err := Start(group, 2222, func([20]byte, netip.AddrPort) {}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ih := [20]byte{1, 2, 3}
	b.Announce(ih)
	b.Announce(ih) // rate-limited: ignored
	a.Announce(ih) // our own: never reported to a
	select {
	case h := <-got:
		if h.ih != ih || h.peer.Port() != 2222 {
			t.Fatalf("got %+v", h)
		}
	case <-time.After(3 * time.Second):
		t.Skip("no multicast loopback: likely the Windows firewall blocking inbound UDP for the test binary")
	}
	select {
	case h := <-got:
		t.Fatalf("unexpected second hit %+v", h)
	case <-time.After(300 * time.Millisecond):
	}
}

// The receive path, without relying on multicast delivery: a unicast
// BT-SEARCH to the group port reaches the listening socket.
func TestReceiveUnicast(t *testing.T) {
	got := make(chan netip.AddrPort, 2)
	ih := [20]byte{9, 9}
	s, err := Start("239.192.152.143:16773", 1111, func(h [20]byte, p netip.AddrPort) {
		if h == ih {
			got <- p
		}
	}, slog.Default())
	if err != nil {
		t.Skip("multicast unavailable:", err)
	}
	defer s.Close()
	c, err := net.Dial("udp4", "127.0.0.1:16773")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "BT-SEARCH * HTTP/1.1\r\nHost: x\r\nPort: 4444\r\nInfohash: %x\r\ncookie: other\r\n\r\n\r\n", ih)
	fmt.Fprintf(c, "BT-SEARCH * HTTP/1.1\r\nHost: x\r\nPort: 5555\r\nInfohash: %x\r\ncookie: %s\r\n\r\n\r\n", ih, s.cookie)
	select {
	case p := <-got:
		if p != netip.MustParseAddrPort("127.0.0.1:4444") {
			t.Fatal(p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing received")
	}
	select {
	case p := <-got:
		t.Fatalf("own announce reported: %v", p)
	case <-time.After(200 * time.Millisecond):
	}
}
