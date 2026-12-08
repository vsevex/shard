// Package compact handles the compact peer format shared by trackers, PEX
// and the DHT: a 4- or 16-byte IP followed by a 2-byte big-endian port.
package compact

import (
	"encoding/binary"
	"net/netip"
)

// ParsePeers decodes back-to-back peer records. ipLen is 4 for IPv4 and 16
// for IPv6. Records with port 0 are skipped.
func ParsePeers(b []byte, ipLen int) []netip.AddrPort {
	step := ipLen + 2
	out := make([]netip.AddrPort, 0, len(b)/step)
	for i := 0; i+step <= len(b); i += step {
		addr, ok := netip.AddrFromSlice(b[i : i+ipLen])
		if !ok {
			continue
		}
		port := binary.BigEndian.Uint16(b[i+ipLen:])
		if port == 0 {
			continue
		}
		out = append(out, netip.AddrPortFrom(addr.Unmap(), port))
	}
	return out
}

// AppendPeer appends ap in compact form (6 bytes for IPv4, 18 for IPv6).
func AppendPeer(dst []byte, ap netip.AddrPort) []byte {
	dst = append(dst, ap.Addr().Unmap().AsSlice()...)
	return binary.BigEndian.AppendUint16(dst, ap.Port())
}
