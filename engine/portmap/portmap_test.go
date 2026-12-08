package portmap

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// fakeNATPMP answers NAT-PMP on 127.0.0.1 and records mappings.
type fakeNATPMP struct {
	conn *net.UDPConn
	mu   sync.Mutex
	maps map[string]uint32 // "TCP:6881" -> lifetime
}

func startFakeNATPMP(t *testing.T) *fakeNATPMP {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeNATPMP{conn: c, maps: map[string]uint32{}}
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			req := buf[:n]
			resp := make([]byte, 16)
			resp[1] = req[1] + 128
			binary.BigEndian.PutUint32(resp[4:], 1234) // epoch
			switch req[1] {
			case 0:
				copy(resp[8:12], []byte{203, 0, 113, 7})
				_, _ = c.WriteToUDP(resp[:12], from)
			case 1, 2:
				proto := map[byte]string{1: "UDP", 2: "TCP"}[req[1]]
				port := binary.BigEndian.Uint16(req[4:])
				life := binary.BigEndian.Uint32(req[8:])
				f.mu.Lock()
				f.maps[fmt.Sprintf("%s:%d", proto, port)] = life
				f.mu.Unlock()
				copy(resp[8:10], req[4:6])
				binary.BigEndian.PutUint16(resp[10:], port+1000) // the router picks another external port
				binary.BigEndian.PutUint32(resp[12:], life)
				_, _ = c.WriteToUDP(resp, from)
			}
		}
	}()
	t.Cleanup(func() { c.Close() })
	return f
}

func (f *fakeNATPMP) get(k string) (uint32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.maps[k]
	return v, ok
}

func override(t *testing.T, gws []netip.Addr, port uint16, disc func(context.Context) ([]string, error)) {
	oldG, oldP, oldD, oldT := gateways, natpmpPort, discover, natpmpTimeout
	gateways = func() []netip.Addr { return gws }
	natpmpPort = port
	discover = disc
	natpmpTimeout = 50 * time.Millisecond
	t.Cleanup(func() { gateways, natpmpPort, discover, natpmpTimeout = oldG, oldP, oldD, oldT })
}

func waitMapped(t *testing.T, m *Mapper) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s := m.Status(); s.Method != "" {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("not mapped: %+v", m.Status())
	return Status{}
}

func TestNATPMP(t *testing.T) {
	f := startFakeNATPMP(t)
	port := uint16(f.conn.LocalAddr().(*net.UDPAddr).Port)
	override(t, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, port, func(context.Context) ([]string, error) {
		return nil, fmt.Errorf("no upnp in this test")
	})
	m := Start(6881, 6882, quiet)
	s := waitMapped(t, m)
	if s.Method != "NAT-PMP" || s.ExternalIP != netip.MustParseAddr("203.0.113.7") || s.ExternalPort != 7881 {
		t.Fatalf("status = %+v", s)
	}
	if l, ok := f.get("UDP:6882"); !ok || l != lease {
		t.Fatalf("UDP mapping = %d %v", l, ok)
	}
	m.Close()
	if l, _ := f.get("TCP:6881"); l != 0 {
		t.Errorf("TCP mapping not deleted (lifetime %d)", l)
	}
}

// fakeIGD serves a description and a WANIPConnection control endpoint.
func fakeIGD(t *testing.T, permanentOnly bool) (*httptest.Server, *sync.Map) {
	maps := &sync.Map{}
	mux := http.NewServeMux()
	mux.HandleFunc("/desc.xml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType>
<deviceList><device><deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType>
<deviceList><device><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType>
<controlURL>/ctl/IPConn</controlURL></service></serviceList></device></deviceList>
</device></deviceList></device></root>`)
	})
	mux.HandleFunc("/ctl/IPConn", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		b := string(body)
		action := r.Header.Get("SOAPAction")
		field := func(name string) string {
			_, after, _ := strings.Cut(b, "<"+name+">")
			v, _, _ := strings.Cut(after, "</"+name+">")
			return v
		}
		switch {
		case strings.HasSuffix(action, `#AddPortMapping"`):
			if permanentOnly && field("NewLeaseDuration") != "0" {
				w.WriteHeader(500)
				fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>725</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			maps.Store(field("NewProtocol")+":"+field("NewExternalPort"), field("NewInternalClient"))
		case strings.HasSuffix(action, `#DeletePortMapping"`):
			maps.Delete(field("NewProtocol") + ":" + field("NewExternalPort"))
		case strings.HasSuffix(action, `#GetExternalIPAddress"`):
			fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetExternalIPAddressResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewExternalIPAddress>198.51.100.9</NewExternalIPAddress></u:GetExternalIPAddressResponse></s:Body></s:Envelope>`)
			return
		}
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body/></s:Envelope>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, maps
}

func TestUPnP(t *testing.T) {
	for _, permanent := range []bool{false, true} {
		srv, maps := fakeIGD(t, permanent)
		// No NAT-PMP gateway answers: falls back to UPnP.
		override(t, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, 1, func(context.Context) ([]string, error) {
			return []string{srv.URL + "/desc.xml"}, nil
		})
		m := Start(6881, 6881, quiet)
		s := waitMapped(t, m)
		if s.Method != "UPnP" || s.ExternalIP != netip.MustParseAddr("198.51.100.9") || s.ExternalPort != 6881 {
			t.Fatalf("status = %+v", s)
		}
		if c, ok := maps.Load("TCP:6881"); !ok || c != "127.0.0.1" {
			t.Fatalf("TCP mapping = %v %v", c, ok)
		}
		if _, ok := maps.Load("UDP:6881"); !ok {
			t.Fatal("no UDP mapping")
		}
		m.Close()
		if _, ok := maps.Load("TCP:6881"); ok {
			t.Error("mapping not deleted on close")
		}
	}
}

func TestNoRouter(t *testing.T) {
	override(t, nil, 1, func(context.Context) ([]string, error) { return nil, fmt.Errorf("upnp: no gateway answered") })
	m := Start(6881, 0, quiet)
	defer m.Close()
	deadline := time.Now().Add(2 * time.Second)
	for m.Status().Err == "searching for a router" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s := m.Status(); s.Method != "" || !strings.Contains(s.Err, "no gateway") {
		t.Fatalf("status = %+v", s)
	}
}

func TestDefaultGateways(t *testing.T) {
	for _, g := range defaultGateways() {
		if !g.Is4() || g.IsUnspecified() {
			t.Errorf("bad gateway %v", g)
		}
	}
	t.Logf("gateways: %v", defaultGateways())
}
