package portmap

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// natpmpPort is the gateway's NAT-PMP port (RFC 6886); tests override it.
var natpmpPort uint16 = 5351

// natpmpTimeout is the first retry interval; it doubles on each try.
var natpmpTimeout = 250 * time.Millisecond

const natpmpTries = 4

// natpmpCall sends req to the gateway and returns the response for op.
func natpmpCall(ctx context.Context, gw netip.Addr, req []byte) ([]byte, error) {
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(gw, natpmpPort)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	op := req[1]
	buf := make([]byte, 64)
	wait := natpmpTimeout
	for try := 0; try < natpmpTries; try++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := conn.Write(req); err != nil {
			return nil, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(wait))
		for {
			n, err := conn.Read(buf)
			if err != nil {
				break // timeout (or ICMP refusal): retry
			}
			r := buf[:n]
			if n < 8 || r[0] != 0 || r[1] != op+128 {
				continue
			}
			if code := binary.BigEndian.Uint16(r[2:]); code != 0 {
				return nil, fmt.Errorf("nat-pmp: result code %d", code)
			}
			return r, nil
		}
		wait *= 2
	}
	return nil, errors.New("nat-pmp: no answer from gateway")
}

func natpmpExternalIP(ctx context.Context, gw netip.Addr) (netip.Addr, error) {
	r, err := natpmpCall(ctx, gw, []byte{0, 0})
	if err != nil {
		return netip.Addr{}, err
	}
	if len(r) < 12 {
		return netip.Addr{}, errors.New("nat-pmp: short response")
	}
	return netip.AddrFrom4([4]byte(r[8:12])), nil
}

// natpmpMap maps an internal port; lifetime 0 deletes the mapping.
func natpmpMap(ctx context.Context, gw netip.Addr, proto string, port, external uint16, lifetime uint32) (uint16, uint32, error) {
	op := byte(1) // UDP
	if proto == "TCP" {
		op = 2
	}
	req := make([]byte, 12)
	req[1] = op
	binary.BigEndian.PutUint16(req[4:], port)
	binary.BigEndian.PutUint16(req[6:], external)
	binary.BigEndian.PutUint32(req[8:], lifetime)
	r, err := natpmpCall(ctx, gw, req)
	if err != nil {
		return 0, 0, err
	}
	if len(r) < 16 {
		return 0, 0, errors.New("nat-pmp: short response")
	}
	return binary.BigEndian.Uint16(r[10:]), binary.BigEndian.Uint32(r[12:]), nil
}
