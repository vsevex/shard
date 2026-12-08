// Package tracker announces to HTTP(S) trackers (BEP 3, BEP 23) and UDP
// trackers (BEP 15).
package tracker

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Event values match the UDP tracker protocol numbering.
type Event int32

const (
	EventNone      Event = 0
	EventCompleted Event = 1
	EventStarted   Event = 2
	EventStopped   Event = 3
)

func (e Event) String() string {
	switch e {
	case EventCompleted:
		return "completed"
	case EventStarted:
		return "started"
	case EventStopped:
		return "stopped"
	}
	return ""
}

type Request struct {
	InfoHash   [20]byte
	PeerID     [20]byte
	Port       uint16
	Uploaded   int64
	Downloaded int64
	Left       int64
	Event      Event
	NumWant    int32 // -1 lets the tracker decide
	Key        uint32
}

type Response struct {
	Interval    time.Duration
	MinInterval time.Duration
	Seeders     int
	Leechers    int
	Peers       []netip.AddrPort
}

// Announce sends req to the tracker at rawURL.
func Announce(ctx context.Context, rawURL string, req Request) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("tracker: %w", err)
	}
	switch u.Scheme {
	case "http", "https":
		return announceHTTP(ctx, u, req)
	case "udp":
		return announceUDP(ctx, u, req)
	default:
		return nil, fmt.Errorf("tracker: unsupported scheme %q", u.Scheme)
	}
}

// localAddr, when set, is the only local address trackers are contacted from.
var localAddr atomic.Pointer[netip.Addr]

// SetLocalAddr makes HTTP and UDP announces go out from addr (an invalid
// addr lifts the restriction).
func SetLocalAddr(addr netip.Addr) {
	if !addr.IsValid() {
		localAddr.Store(nil)
		return
	}
	localAddr.Store(&addr)
}

// dialContext dials from the configured local address, if any.
func dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second}
	if a := localAddr.Load(); a != nil {
		if strings.HasPrefix(network, "udp") {
			d.LocalAddr = &net.UDPAddr{IP: a.AsSlice()}
		} else {
			d.LocalAddr = &net.TCPAddr{IP: a.AsSlice()}
		}
	}
	return d.DialContext(ctx, network, address)
}
