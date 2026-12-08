package portmap

import (
	"encoding/binary"
	"net/netip"
	"syscall"
	"unsafe"
)

// defaultGateways lists the next hops of every IPv4 default route,
// in route-table order (a VPN gateway may be among them; it just won't answer).
func defaultGateways() []netip.Addr {
	proc := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetIpForwardTable")
	var size uint32
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(&size)), 1)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1); r != 0 {
		return nil
	}
	// MIB_IPFORWARDTABLE: a DWORD count, then 14-DWORD MIB_IPFORWARDROWs.
	// Addresses are in network byte order; other fields host order.
	n := binary.LittleEndian.Uint32(buf)
	var out []netip.Addr
	seen := map[netip.Addr]bool{}
	for i := uint32(0); i < n; i++ {
		off := 4 + int(i)*56
		if off+56 > len(buf) {
			break
		}
		row := buf[off : off+56]
		dest, mask := binary.LittleEndian.Uint32(row[0:]), binary.LittleEndian.Uint32(row[4:])
		hop := netip.AddrFrom4([4]byte(row[12:16]))
		if dest != 0 || mask != 0 || hop.IsUnspecified() || seen[hop] {
			continue
		}
		seen[hop] = true
		out = append(out, hop)
	}
	return out
}
