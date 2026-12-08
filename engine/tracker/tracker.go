// Package tracker announces to HTTP(S) trackers (BEP 3, BEP 23) and UDP
// trackers (BEP 15).
package tracker

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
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
