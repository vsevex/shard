// Package geoip maps IP addresses to countries using the DB-IP "IP to
// Country Lite" CSV (https://db-ip.com, CC BY 4.0): lines of
// "first,last,CC", plain or gzip-compressed.
package geoip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strings"
)

type span struct {
	lo, hi netip.Addr
	cc     [2]byte
}

// DB is an immutable country lookup table; a nil DB knows nothing.
type DB struct{ spans []span }

// Load reads a DB-IP country CSV.
func Load(r io.Reader) (*DB, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	if magic, _ := br.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		br = bufio.NewReaderSize(zr, 64<<10)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	var spans []span
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) < 3 || len(rec[2]) != 2 {
			continue
		}
		lo, err1 := netip.ParseAddr(strings.TrimSpace(rec[0]))
		hi, err2 := netip.ParseAddr(strings.TrimSpace(rec[1]))
		if err1 != nil || err2 != nil || lo.Is4() != hi.Is4() || hi.Less(lo) {
			continue
		}
		cc := strings.ToUpper(rec[2])
		if cc == "ZZ" { // unassigned
			continue
		}
		spans = append(spans, span{lo, hi, [2]byte{cc[0], cc[1]}})
	}
	if len(spans) == 0 {
		return nil, errors.New("geoip: no ranges found")
	}
	slices.SortFunc(spans, func(a, b span) int { return a.lo.Compare(b.lo) })
	return &DB{spans: slices.Clip(spans)}, nil
}

// Len is the number of ranges.
func (db *DB) Len() int {
	if db == nil {
		return 0
	}
	return len(db.spans)
}

// Country returns the ISO 3166 code for addr, or "" if unknown.
func (db *DB) Country(addr netip.Addr) string {
	if db == nil || !addr.IsValid() {
		return ""
	}
	addr = addr.Unmap()
	// The last span starting at or before addr.
	i, found := slices.BinarySearchFunc(db.spans, addr, func(s span, a netip.Addr) int { return s.lo.Compare(a) })
	if !found {
		i--
	}
	if i < 0 || db.spans[i].hi.Less(addr) || db.spans[i].lo.Is4() != addr.Is4() {
		return ""
	}
	return string(db.spans[i].cc[:])
}
