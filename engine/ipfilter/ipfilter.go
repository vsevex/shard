// Package ipfilter blocks peers by IP range. It reads the common blocklist
// formats: P2P ("name:1.2.3.0-1.2.3.255"), eMule DAT
// ("1.2.3.0 - 1.2.3.255 , 000 , name"), CIDR ranges and single addresses,
// plain or gzip-compressed.
package ipfilter

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

type ipRange struct{ lo, hi netip.Addr }

// Filter is an immutable set of blocked ranges; the zero value blocks nothing.
type Filter struct {
	ranges []ipRange // sorted by lo, merged, non-overlapping
}

// Len is the number of (merged) ranges.
func (f *Filter) Len() int {
	if f == nil {
		return 0
	}
	return len(f.ranges)
}

// Blocked reports whether addr falls in a blocked range. IPv4-mapped IPv6
// addresses are checked as IPv4.
func (f *Filter) Blocked(addr netip.Addr) bool {
	if f == nil || len(f.ranges) == 0 || !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	i, _ := slices.BinarySearchFunc(f.ranges, addr, func(r ipRange, a netip.Addr) int {
		if r.hi.Less(a) {
			return -1
		}
		if a.Less(r.lo) {
			return 1
		}
		return 0
	})
	return i < len(f.ranges) && !addr.Less(f.ranges[i].lo) && !f.ranges[i].hi.Less(addr)
}

// Parse reads a blocklist. Lines it can't read are skipped; it fails only
// when nothing at all could be read.
func Parse(r io.Reader) (*Filter, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	if magic, _ := br.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		br = bufio.NewReaderSize(zr, 64<<10)
	}
	var rs []ipRange
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if r, ok := parseLine(sc.Text()); ok {
			rs = append(rs, r)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(rs) == 0 {
		return nil, errors.New("ipfilter: no ranges found")
	}
	return build(rs), nil
}

func parseLine(line string) (ipRange, bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' || strings.HasPrefix(line, "//") {
		return ipRange{}, false
	}
	// eMule DAT: "lo - hi , level , description"; level >= 128 means allowed.
	if parts := strings.Split(line, ","); len(parts) >= 2 && strings.Contains(parts[0], "-") {
		if lvl, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && lvl >= 128 {
			return ipRange{}, false
		}
		return parseSpan(parts[0])
	}
	// P2P: "description:lo-hi" (the description may contain colons).
	if i := strings.LastIndexByte(line, ':'); i >= 0 && strings.Contains(line[i:], "-") {
		return parseSpan(line[i+1:])
	}
	if strings.Contains(line, "/") {
		p, err := netip.ParsePrefix(line)
		if err != nil {
			return ipRange{}, false
		}
		p = p.Masked()
		return ipRange{p.Addr(), lastAddr(p)}, true
	}
	if strings.Contains(line, "-") {
		return parseSpan(line)
	}
	a, err := netip.ParseAddr(line)
	if err != nil {
		return ipRange{}, false
	}
	return ipRange{a.Unmap(), a.Unmap()}, true
}

func parseSpan(s string) (ipRange, bool) {
	lo, hi, ok := strings.Cut(s, "-")
	if !ok {
		return ipRange{}, false
	}
	a, err1 := parseLoose(lo)
	b, err2 := parseLoose(hi)
	if err1 != nil || err2 != nil || a.Is4() != b.Is4() || b.Less(a) {
		return ipRange{}, false
	}
	return ipRange{a, b}, true
}

// parseLoose accepts zero-padded IPv4 octets ("001.002.003.004"), which
// eMule lists use.
func parseLoose(s string) (netip.Addr, error) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap(), nil
	}
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return netip.Addr{}, errors.New("bad address")
	}
	var b [4]byte
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 {
			return netip.Addr{}, errors.New("bad address")
		}
		b[i] = byte(n)
	}
	return netip.AddrFrom4(b), nil
}

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	bits := p.Bits()
	for i := range b {
		for j := 0; j < 8; j++ {
			if i*8+j >= bits {
				b[i] |= 0x80 >> j
			}
		}
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

// build sorts and merges ranges (IPv4 before IPv6, so they never merge).
func build(rs []ipRange) *Filter {
	slices.SortFunc(rs, func(a, b ipRange) int { return a.lo.Compare(b.lo) })
	out := rs[:0]
	for _, r := range rs {
		if n := len(out); n > 0 && out[n-1].lo.Is4() == r.lo.Is4() {
			last := &out[n-1]
			if !last.hi.Less(r.lo) || last.hi.Next() == r.lo {
				if last.hi.Less(r.hi) {
					last.hi = r.hi
				}
				continue
			}
		}
		out = append(out, r)
	}
	return &Filter{ranges: slices.Clip(out)}
}
