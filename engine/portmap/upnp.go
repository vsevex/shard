package portmap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/ipv4"
)

// ssdpAddr and ssdpWait control gateway discovery; tests override discover.
var (
	ssdpAddr = "239.255.255.250:1900"
	ssdpWait = 2 * time.Second
	discover = discoverIGD
)

var igdTypes = []string{
	"urn:schemas-upnp-org:device:InternetGatewayDevice:1",
	"urn:schemas-upnp-org:device:InternetGatewayDevice:2",
}

// discoverIGD sends SSDP searches on every IPv4 multicast interface and
// returns the description URLs of the gateways that answer.
func discoverIGD(ctx context.Context) ([]string, error) {
	group, err := net.ResolveUDPAddr("udp4", ssdpAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)
	_ = pc.SetMulticastTTL(2)
	ifaces, _ := net.Interfaces()
	for i := range ifaces {
		if ifaces[i].Flags&net.FlagUp == 0 || ifaces[i].Flags&net.FlagMulticast == 0 || ifaces[i].Flags&net.FlagLoopback != 0 {
			continue
		}
		if pc.SetMulticastInterface(&ifaces[i]) != nil {
			continue
		}
		for _, st := range igdTypes {
			msg := fmt.Sprintf("M-SEARCH * HTTP/1.1\r\nHOST: %s\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n", ssdpAddr, st)
			_, _ = conn.WriteToUDP([]byte(msg), group)
		}
	}
	deadline := time.Now().Add(ssdpWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	seen := map[string]bool{}
	var out []string
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(buf[:n])), nil)
		if err != nil {
			continue
		}
		loc := resp.Header.Get("Location")
		if loc != "" && !seen[loc] && strings.Contains(strings.ToLower(resp.Header.Get("St")), "internetgatewaydevice") {
			seen[loc] = true
			out = append(out, loc)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("upnp: no gateway answered")
	}
	return out, nil
}

type igd struct {
	control     string
	serviceType string
	localIP     netip.Addr
}

type xmlService struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

type xmlDevice struct {
	Services []xmlService `xml:"serviceList>service"`
	Devices  []xmlDevice  `xml:"deviceList>device"`
}

func (d xmlDevice) find() (xmlService, bool) {
	for _, s := range d.Services {
		if strings.Contains(s.ServiceType, ":WANIPConnection:") || strings.Contains(s.ServiceType, ":WANPPPConnection:") {
			return s, true
		}
	}
	for _, sub := range d.Devices {
		if s, ok := sub.find(); ok {
			return s, true
		}
	}
	return xmlService{}, false
}

var httpClient = &http.Client{Timeout: 5 * time.Second}

// fetchIGD reads a gateway description and finds its WAN connection service.
func fetchIGD(ctx context.Context, location string) (*igd, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", location, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var root struct {
		URLBase string    `xml:"URLBase"`
		Device  xmlDevice `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&root); err != nil {
		return nil, fmt.Errorf("upnp: bad description: %w", err)
	}
	svc, ok := root.Device.find()
	if !ok {
		return nil, errors.New("upnp: gateway has no WAN connection service")
	}
	base, err := url.Parse(location)
	if err != nil {
		return nil, err
	}
	if root.URLBase != "" {
		if b, err := url.Parse(root.URLBase); err == nil {
			base = b
		}
	}
	ctl, err := base.Parse(strings.TrimSpace(svc.ControlURL))
	if err != nil {
		return nil, err
	}
	// Our address as the gateway sees it: the source address of a route to it.
	c, err := net.Dial("udp4", ctl.Host)
	if err != nil {
		if c, err = net.Dial("udp4", net.JoinHostPort(ctl.Hostname(), "80")); err != nil {
			return nil, err
		}
	}
	local := c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	c.Close()
	return &igd{control: ctl.String(), serviceType: strings.TrimSpace(svc.ServiceType), localIP: local}, nil
}

// soapError carries a UPnP error code (e.g. 718 conflict, 725 permanent leases only).
type soapError struct{ code int }

func (e soapError) Error() string { return fmt.Sprintf("upnp: error %d", e.code) }

func (g *igd) soap(ctx context.Context, action string, args [][2]string) ([]byte, error) {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&body, `<u:%s xmlns:u="%s">`, action, g.serviceType)
	for _, a := range args {
		fmt.Fprintf(&body, "<%s>", a[0])
		_ = xml.EscapeText(&body, []byte(a[1]))
		fmt.Fprintf(&body, "</%s>", a[0])
	}
	fmt.Fprintf(&body, `</u:%s></s:Body></s:Envelope>`, action)
	req, err := http.NewRequestWithContext(ctx, "POST", g.control, strings.NewReader(body.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", fmt.Sprintf(`"%s#%s"`, g.serviceType, action))
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		var fault struct {
			Code int `xml:"Body>Fault>detail>UPnPError>errorCode"`
		}
		if xml.Unmarshal(data, &fault) == nil && fault.Code != 0 {
			return nil, soapError{fault.Code}
		}
		return nil, fmt.Errorf("upnp: %s: HTTP %d", action, resp.StatusCode)
	}
	return data, nil
}

func (g *igd) addMapping(ctx context.Context, proto string, port uint16, lease uint32) error {
	_, err := g.soap(ctx, "AddPortMapping", [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", fmt.Sprint(port)},
		{"NewProtocol", proto},
		{"NewInternalPort", fmt.Sprint(port)},
		{"NewInternalClient", g.localIP.String()},
		{"NewEnabled", "1"},
		{"NewPortMappingDescription", "shard " + proto},
		{"NewLeaseDuration", fmt.Sprint(lease)},
	})
	return err
}

func (g *igd) deleteMapping(ctx context.Context, proto string, port uint16) error {
	_, err := g.soap(ctx, "DeletePortMapping", [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", fmt.Sprint(port)},
		{"NewProtocol", proto},
	})
	return err
}

func (g *igd) externalIP(ctx context.Context) (netip.Addr, error) {
	data, err := g.soap(ctx, "GetExternalIPAddress", nil)
	if err != nil {
		return netip.Addr{}, err
	}
	var r struct {
		IP string `xml:"Body>GetExternalIPAddressResponse>NewExternalIPAddress"`
	}
	if err := xml.Unmarshal(data, &r); err != nil {
		return netip.Addr{}, err
	}
	return netip.ParseAddr(strings.TrimSpace(r.IP))
}
