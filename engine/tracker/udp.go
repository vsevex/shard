package tracker

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/url"
	"time"

	"shard/engine/compact"
)

const udpProtocolID = 0x41727101980

const (
	actionConnect  = 0
	actionAnnounce = 1
	actionError    = 3
)

// udpTimeout is the first retry timeout; it doubles on each of the 3 attempts.
var udpTimeout = 4 * time.Second

func announceUDP(ctx context.Context, u *url.URL, req Request) (*Response, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", u.Host)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()

	connID, err := udpConnect(ctx, conn)
	if err != nil {
		return nil, err
	}

	tid := rand.Uint32()
	pkt := make([]byte, 98)
	binary.BigEndian.PutUint64(pkt[0:], connID)
	binary.BigEndian.PutUint32(pkt[8:], actionAnnounce)
	binary.BigEndian.PutUint32(pkt[12:], tid)
	copy(pkt[16:36], req.InfoHash[:])
	copy(pkt[36:56], req.PeerID[:])
	binary.BigEndian.PutUint64(pkt[56:], uint64(req.Downloaded))
	binary.BigEndian.PutUint64(pkt[64:], uint64(req.Left))
	binary.BigEndian.PutUint64(pkt[72:], uint64(req.Uploaded))
	binary.BigEndian.PutUint32(pkt[80:], uint32(req.Event))
	binary.BigEndian.PutUint32(pkt[84:], 0) // IP: let the tracker use the source address
	binary.BigEndian.PutUint32(pkt[88:], req.Key)
	binary.BigEndian.PutUint32(pkt[92:], uint32(req.NumWant))
	binary.BigEndian.PutUint16(pkt[96:], req.Port)

	resp, err := udpRoundTrip(ctx, conn, pkt, tid, actionAnnounce)
	if err != nil {
		return nil, err
	}
	if len(resp) < 20 {
		return nil, errors.New("tracker: short UDP announce response")
	}
	r := &Response{
		Interval: time.Duration(binary.BigEndian.Uint32(resp[8:])) * time.Second,
		Leechers: int(binary.BigEndian.Uint32(resp[12:])),
		Seeders:  int(binary.BigEndian.Uint32(resp[16:])),
	}
	ipLen := 4
	if ra, ok := conn.RemoteAddr().(*net.UDPAddr); ok && ra.IP.To4() == nil {
		ipLen = 16
	}
	r.Peers = compact.ParsePeers(resp[20:], ipLen)
	return r, nil
}

func udpConnect(ctx context.Context, conn net.Conn) (uint64, error) {
	tid := rand.Uint32()
	pkt := make([]byte, 16)
	binary.BigEndian.PutUint64(pkt[0:], udpProtocolID)
	binary.BigEndian.PutUint32(pkt[8:], actionConnect)
	binary.BigEndian.PutUint32(pkt[12:], tid)
	resp, err := udpRoundTrip(ctx, conn, pkt, tid, actionConnect)
	if err != nil {
		return 0, err
	}
	if len(resp) < 16 {
		return 0, errors.New("tracker: short UDP connect response")
	}
	return binary.BigEndian.Uint64(resp[8:]), nil
}

func udpRoundTrip(ctx context.Context, conn net.Conn, pkt []byte, tid, action uint32) ([]byte, error) {
	buf := make([]byte, 8192)
	for attempt := 0; attempt < 3; attempt++ {
		if _, err := conn.Write(pkt); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(udpTimeout << attempt)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		_ = conn.SetReadDeadline(deadline)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					break // retry
				}
				return nil, err
			}
			if n < 8 || binary.BigEndian.Uint32(buf[4:]) != tid {
				continue
			}
			switch got := binary.BigEndian.Uint32(buf[0:]); got {
			case action:
				return append([]byte(nil), buf[:n]...), nil
			case actionError:
				return nil, fmt.Errorf("tracker: %s", buf[8:n])
			default:
				return nil, fmt.Errorf("tracker: unexpected UDP action %d", got)
			}
		}
	}
	return nil, errors.New("tracker: UDP tracker did not respond")
}
