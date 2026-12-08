package tracker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shard/engine/bencode"
	"shard/engine/compact"
)

var httpClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialContext, TLSHandshakeTimeout: 15 * time.Second},
}

func announceHTTP(ctx context.Context, u *url.URL, req Request) (*Response, error) {
	params := []string{
		"info_hash=" + escapeBytes(req.InfoHash[:]),
		"peer_id=" + escapeBytes(req.PeerID[:]),
		"port=" + strconv.Itoa(int(req.Port)),
		"uploaded=" + strconv.FormatInt(req.Uploaded, 10),
		"downloaded=" + strconv.FormatInt(req.Downloaded, 10),
		"left=" + strconv.FormatInt(req.Left, 10),
		"compact=1",
		"numwant=" + strconv.Itoa(int(req.NumWant)),
		"key=" + fmt.Sprintf("%08x", req.Key),
	}
	if req.Event != EventNone {
		params = append(params, "event="+req.Event.String())
	}
	full := *u
	if full.RawQuery != "" {
		full.RawQuery += "&"
	}
	full.RawQuery += strings.Join(params, "&")

	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, full.String(), nil)
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("User-Agent", "shard/0.1")
	resp, err := httpClient.Do(hreq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tracker: HTTP %s", resp.Status)
	}
	return parseHTTPResponse(body)
}

func parseHTTPResponse(body []byte) (*Response, error) {
	v, err := bencode.Decode(body)
	if err != nil {
		return nil, fmt.Errorf("tracker: bad response: %w", err)
	}
	d, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("tracker: response is not a dictionary")
	}
	if reason, ok := d["failure reason"].(string); ok {
		return nil, fmt.Errorf("tracker: %s", reason)
	}
	r := &Response{}
	if n, ok := d["interval"].(int64); ok {
		r.Interval = time.Duration(n) * time.Second
	}
	if n, ok := d["min interval"].(int64); ok {
		r.MinInterval = time.Duration(n) * time.Second
	}
	if n, ok := d["complete"].(int64); ok {
		r.Seeders = int(n)
	}
	if n, ok := d["incomplete"].(int64); ok {
		r.Leechers = int(n)
	}
	switch p := d["peers"].(type) {
	case string:
		r.Peers = append(r.Peers, compact.ParsePeers([]byte(p), 4)...)
	case []any:
		for _, pv := range p {
			pd, _ := pv.(map[string]any)
			ip, _ := pd["ip"].(string)
			port, _ := pd["port"].(int64)
			addr, err := netip.ParseAddr(ip)
			if err != nil || port <= 0 || port > 65535 {
				continue
			}
			r.Peers = append(r.Peers, netip.AddrPortFrom(addr.Unmap(), uint16(port)))
		}
	}
	if p6, ok := d["peers6"].(string); ok {
		r.Peers = append(r.Peers, compact.ParsePeers([]byte(p6), 16)...)
	}
	return r, nil
}

// escapeBytes percent-encodes raw bytes, keeping only RFC 3986 unreserved characters.
func escapeBytes(b []byte) string {
	const hexDigits = "0123456789ABCDEF"
	var s strings.Builder
	for _, c := range b {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			s.WriteByte(c)
		} else {
			s.WriteByte('%')
			s.WriteByte(hexDigits[c>>4])
			s.WriteByte(hexDigits[c&15])
		}
	}
	return s.String()
}
