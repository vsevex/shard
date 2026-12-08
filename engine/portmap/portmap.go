// Package portmap asks the home router to forward the client's ports,
// with NAT-PMP (RFC 6886) or UPnP IGD, and keeps the mappings alive.
package portmap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

// Status is what the GUI shows about port forwarding.
type Status struct {
	Method       string // "NAT-PMP", "UPnP", or "" while unmapped
	ExternalIP   netip.Addr
	ExternalPort uint16 // the TCP port peers should use
	Err          string // last failure, if unmapped
	Since        time.Time
}

// lease is the mapping lifetime requested; mappings are renewed at half of it.
var (
	lease      = uint32(3600)
	retryAfter = 5 * time.Minute
	gateways   = defaultGateways
)

type Mapper struct {
	tcp, udp uint16
	log      *slog.Logger
	cancel   context.CancelFunc
	done     chan struct{}

	mu     sync.Mutex
	status Status
	cur    *mapping // what to delete on Close
}

type mapping struct {
	method  string
	gw      netip.Addr // NAT-PMP
	igd     *igd       // UPnP
	extTCP  uint16
	renewIn time.Duration
}

// Start maps tcpPort/TCP and udpPort/UDP in the background (udpPort 0: TCP only).
func Start(tcpPort, udpPort uint16, log *slog.Logger) *Mapper {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Mapper{tcp: tcpPort, udp: udpPort, log: log, cancel: cancel, done: make(chan struct{})}
	m.status.Err = "searching for a router"
	go m.run(ctx)
	return m
}

func (m *Mapper) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// Close stops renewing and removes the mappings (best effort, a few seconds at most).
func (m *Mapper) Close() {
	m.cancel()
	<-m.done
	m.mu.Lock()
	cur := m.cur
	m.mu.Unlock()
	if cur == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	switch cur.method {
	case "NAT-PMP":
		_, _, _ = natpmpMap(ctx, cur.gw, "TCP", m.tcp, 0, 0)
		if m.udp != 0 {
			_, _, _ = natpmpMap(ctx, cur.gw, "UDP", m.udp, 0, 0)
		}
	case "UPnP":
		_ = cur.igd.deleteMapping(ctx, "TCP", m.tcp)
		if m.udp != 0 {
			_ = cur.igd.deleteMapping(ctx, "UDP", m.udp)
		}
	}
}

func (m *Mapper) run(ctx context.Context) {
	defer close(m.done)
	for {
		cur, err := m.mapOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := retryAfter
		m.mu.Lock()
		if err != nil {
			if m.status.Method != "" || m.status.Err != err.Error() {
				m.log.Info("port mapping failed", "err", err)
			}
			m.status = Status{Err: err.Error()}
			m.cur = nil
		} else {
			if m.status.Method != cur.method || m.status.ExternalPort != cur.extTCP {
				m.log.Info("port mapped", "method", cur.method, "external", m.status.ExternalIP, "port", cur.extTCP)
			}
			wait = cur.renewIn
			m.cur = cur
		}
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (m *Mapper) mapOnce(ctx context.Context) (*mapping, error) {
	var errs []error
	for _, gw := range gateways() {
		cur, err := m.tryNATPMP(ctx, gw)
		if err == nil {
			return cur, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", gw, err))
	}
	cur, err := m.tryUPnP(ctx)
	if err == nil {
		return cur, nil
	}
	errs = append(errs, err)
	return nil, errors.Join(errs...)
}

func (m *Mapper) tryNATPMP(ctx context.Context, gw netip.Addr) (*mapping, error) {
	ip, err := natpmpExternalIP(ctx, gw)
	if err != nil {
		return nil, err
	}
	ext, life, err := natpmpMap(ctx, gw, "TCP", m.tcp, m.tcp, lease)
	if err != nil {
		return nil, err
	}
	if m.udp != 0 {
		if _, _, err := natpmpMap(ctx, gw, "UDP", m.udp, m.udp, lease); err != nil {
			return nil, err
		}
	}
	m.setMapped("NAT-PMP", ip, ext)
	return &mapping{method: "NAT-PMP", gw: gw, extTCP: ext, renewIn: renew(life)}, nil
}

func (m *Mapper) tryUPnP(ctx context.Context) (*mapping, error) {
	m.mu.Lock()
	prev := m.cur
	m.mu.Unlock()
	var g *igd
	if prev != nil && prev.igd != nil {
		g = prev.igd // renewing: skip discovery
	} else {
		locs, err := discover(ctx)
		if err != nil {
			return nil, err
		}
		var errs []error
		for _, loc := range locs {
			if g, err = fetchIGD(ctx, loc); err == nil {
				break
			}
			errs = append(errs, err)
		}
		if g == nil {
			return nil, errors.Join(errs...)
		}
	}
	l := lease
	err := g.addMapping(ctx, "TCP", m.tcp, l)
	var se soapError
	if errors.As(err, &se) && se.code == 725 { // only permanent leases
		l = 0
		err = g.addMapping(ctx, "TCP", m.tcp, l)
	}
	if err != nil {
		return nil, fmt.Errorf("upnp: map TCP %d: %w", m.tcp, err)
	}
	if m.udp != 0 {
		if err := g.addMapping(ctx, "UDP", m.udp, l); err != nil {
			return nil, fmt.Errorf("upnp: map UDP %d: %w", m.udp, err)
		}
	}
	ip, _ := g.externalIP(ctx)
	m.setMapped("UPnP", ip, m.tcp)
	return &mapping{method: "UPnP", igd: g, extTCP: m.tcp, renewIn: renew(l)}, nil
}

func (m *Mapper) setMapped(method string, ip netip.Addr, port uint16) {
	m.mu.Lock()
	defer m.mu.Unlock()
	since := m.status.Since
	if m.status.Method != method || since.IsZero() {
		since = time.Now()
	}
	m.status = Status{Method: method, ExternalIP: ip, ExternalPort: port, Since: since}
}

func renew(life uint32) time.Duration {
	if life == 0 { // permanent: still re-check now and then, in case the router rebooted
		return 20 * time.Minute
	}
	return max(time.Duration(life)*time.Second/2, time.Minute)
}
