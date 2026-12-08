package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Adapter is a network adapter shard can be bound to.
type Adapter struct {
	Name string `json:"name"`
	IPv4 string `json:"ipv4"` // "" while it has none (disconnected)
	Up   bool   `json:"up"`
}

// Adapters lists the network adapters with their IPv4 address.
func (a *App) Adapters() []Adapter {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Adapter
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		ad := Adapter{Name: i.Name, Up: i.Flags&net.FlagUp != 0}
		if ip, ok := adapterIPv4(i.Name); ok {
			ad.IPv4 = ip.String()
		}
		out = append(out, ad)
	}
	return out
}

// adapterIPv4 is the first IPv4 address of the named adapter.
func adapterIPv4(name string) (netip.Addr, bool) {
	i, err := net.InterfaceByName(name)
	if err != nil || i.Flags&net.FlagUp == 0 {
		return netip.Addr{}, false
	}
	addrs, err := i.Addrs()
	if err != nil {
		return netip.Addr{}, false
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLinkLocalUnicast() {
			return p.Addr(), true
		}
	}
	return netip.Addr{}, false
}

// blackhole is bound to when the chosen adapter has no address: nothing
// can leave through it, so no traffic leaks out of another adapter.
var blackhole = netip.MustParseAddr("127.0.0.1")

// resolveBind picks the local address for Settings.BindAdapter.
func resolveBind(adapter string) netip.Addr {
	if adapter == "" {
		return netip.Addr{}
	}
	if ip, ok := adapterIPv4(adapter); ok {
		return ip
	}
	return blackhole
}

// BindStatus is shown when shard is bound to an adapter.
type BindStatus struct {
	Adapter string `json:"adapter"`
	IP      string `json:"ip"`
	// State is "ok", "down" (the adapter lost its address: no traffic) or
	// "changed" (it came back with another address: restart to use it).
	State string `json:"state"`
}

func (a *App) bindStatus() *BindStatus {
	if a.bindAdapter == "" {
		return nil
	}
	st := &BindStatus{Adapter: a.bindAdapter, State: "ok"}
	if a.bindAddr == blackhole {
		st.State = "down"
	} else {
		st.IP = a.bindAddr.String()
	}
	if ip, ok := adapterIPv4(a.bindAdapter); !ok {
		st.State = "down"
	} else if ip != a.bindAddr {
		st.State = "changed"
	}
	return st
}

// httpClient is used for feeds, blocklists and the GeoIP database; it goes
// out through the bound adapter like the rest of shard.
func (a *App) httpClient() *http.Client {
	d := &net.Dialer{Timeout: 20 * time.Second}
	if a.bindAddr.IsValid() {
		d.LocalAddr = &net.TCPAddr{IP: a.bindAddr.AsSlice()}
	}
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         func(ctx context.Context, n, addr string) (net.Conn, error) { return d.DialContext(ctx, n, addr) },
		TLSHandshakeTimeout: 15 * time.Second,
	}
	return &http.Client{Timeout: 2 * time.Minute, Transport: tr}
}
