// Package magnet parses BitTorrent magnet URIs (BEP 9).
package magnet

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
)

type Magnet struct {
	InfoHash [20]byte
	Name     string
	Trackers []string
	Peers    []string // x.pe host:port hints
}

// Parse parses a magnet:?xt=urn:btih:... URI. Hex and base32 hashes are both accepted.
func Parse(uri string) (*Magnet, error) {
	if len(uri) < 8 || !strings.EqualFold(uri[:8], "magnet:?") {
		return nil, errors.New("magnet: not a magnet URI")
	}
	q, _ := url.ParseQuery(uri[8:]) // keep what parses; malformed pairs are dropped
	m := &Magnet{Name: q.Get("dn"), Trackers: q["tr"], Peers: q["x.pe"]}
	for _, xt := range q["xt"] {
		if len(xt) < 9 || !strings.EqualFold(xt[:9], "urn:btih:") {
			continue
		}
		h := xt[9:]
		var b []byte
		var err error
		switch len(h) {
		case 40:
			b, err = hex.DecodeString(h)
		case 32:
			b, err = base32.StdEncoding.DecodeString(strings.ToUpper(h))
		default:
			err = errors.New("bad length")
		}
		if err != nil || len(b) != 20 {
			return nil, errors.New("magnet: invalid info hash")
		}
		copy(m.InfoHash[:], b)
		return m, nil
	}
	return nil, errors.New("magnet: no urn:btih info hash (v2-only magnets are not supported yet)")
}

// String renders the magnet back to a URI.
func (m *Magnet) String() string {
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(hex.EncodeToString(m.InfoHash[:]))
	if m.Name != "" {
		b.WriteString("&dn=" + url.QueryEscape(m.Name))
	}
	for _, tr := range m.Trackers {
		b.WriteString("&tr=" + url.QueryEscape(tr))
	}
	return b.String()
}
