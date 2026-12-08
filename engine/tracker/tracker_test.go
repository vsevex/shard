package tracker

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func testRequest() Request {
	var r Request
	for i := range r.InfoHash {
		r.InfoHash[i] = byte(i * 13)
		r.PeerID[i] = byte('a' + i)
	}
	r.Port = 6881
	r.Left = 1000
	r.Event = EventStarted
	r.NumWant = 50
	return r
}

func TestHTTPAnnounce(t *testing.T) {
	req := testRequest()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := url.ParseQuery(r.URL.RawQuery)
		if q.Get("info_hash") != string(req.InfoHash[:]) || q.Get("event") != "started" || q.Get("passkey") != "abc" {
			http.Error(w, "bad query", 400)
			return
		}
		// two compact peers: 1.2.3.4:6881 and 10.0.0.1:51413
		_, _ = w.Write([]byte("d8:intervali900e8:completei5e5:peers12:\x01\x02\x03\x04\x1a\xe1\x0a\x00\x00\x01\xc8\xd5e"))
	}))
	defer srv.Close()

	resp, err := Announce(context.Background(), srv.URL+"/announce?passkey=abc", req)
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.AddrPort{netip.MustParseAddrPort("1.2.3.4:6881"), netip.MustParseAddrPort("10.0.0.1:51413")}
	if resp.Interval != 900*time.Second || resp.Seeders != 5 || len(resp.Peers) != 2 || resp.Peers[0] != want[0] || resp.Peers[1] != want[1] {
		t.Fatalf("got %+v", resp)
	}
}

func TestHTTPFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("d14:failure reason12:unregisterede"))
	}))
	defer srv.Close()
	if _, err := Announce(context.Background(), srv.URL, testRequest()); err == nil || err.Error() != "tracker: unregistered" {
		t.Fatalf("err = %v", err)
	}
}

func TestUDPAnnounce(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	req := testRequest()
	const connID = 0xDEADBEEFCAFE
	go func() {
		buf := make([]byte, 2048)
		dropped := false
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if !dropped { // drop the first packet to exercise retries
				dropped = true
				continue
			}
			tid := binary.BigEndian.Uint32(buf[12:])
			switch binary.BigEndian.Uint32(buf[8:]) {
			case actionConnect:
				out := make([]byte, 16)
				binary.BigEndian.PutUint32(out[4:], tid)
				binary.BigEndian.PutUint64(out[8:], connID)
				_, _ = pc.WriteTo(out, addr)
			case actionAnnounce:
				if n != 98 || binary.BigEndian.Uint64(buf) != connID || [20]byte(buf[16:36]) != req.InfoHash {
					return
				}
				out := make([]byte, 26)
				binary.BigEndian.PutUint32(out[0:], actionAnnounce)
				binary.BigEndian.PutUint32(out[4:], tid)
				binary.BigEndian.PutUint32(out[8:], 1800)
				binary.BigEndian.PutUint32(out[12:], 3)
				binary.BigEndian.PutUint32(out[16:], 7)
				copy(out[20:], []byte{5, 6, 7, 8, 0x1a, 0xe1})
				_, _ = pc.WriteTo(out, addr)
			}
		}
	}()

	old := udpTimeout
	udpTimeout = 200 * time.Millisecond
	defer func() { udpTimeout = old }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := Announce(ctx, "udp://"+pc.LocalAddr().String()+"/announce", req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Interval != 1800*time.Second || resp.Leechers != 3 || resp.Seeders != 7 ||
		len(resp.Peers) != 1 || resp.Peers[0] != netip.MustParseAddrPort("5.6.7.8:6881") {
		t.Fatalf("got %+v", resp)
	}
}
