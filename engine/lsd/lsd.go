// Package lsd implements Local Service Discovery (BEP 14): peers on the
// same LAN announce the torrents they have over IPv4 multicast.
package lsd

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

// DefaultAddr is the BEP 14 IPv4 multicast group.
const DefaultAddr = "239.192.152.143:6771"

// MinInterval is the shortest time between two announces of one torrent.
var MinInterval = time.Minute

type Service struct {
	group  *net.UDPAddr
	port   uint16
	cookie string
	found  func(ih [20]byte, peer netip.AddrPort)
	log    *slog.Logger
	recv   *net.UDPConn
	send   *net.UDPConn
	sendPC *ipv4.PacketConn
	ifaces []net.Interface

	mu   sync.Mutex
	last map[[20]byte]time.Time
	wg   sync.WaitGroup
}

// Start joins the multicast group at addr (DefaultAddr if empty). port is
// the TCP port peers should connect to; found is called for every peer
// announcing a torrent, other than ourselves.
func Start(addr string, port uint16, found func([20]byte, netip.AddrPort), log *slog.Logger) (*Service, error) {
	if addr == "" {
		addr = DefaultAddr
	}
	group, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, err
	}
	recv, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		return nil, fmt.Errorf("lsd: join %s: %w", addr, err)
	}
	send, err := net.ListenUDP("udp4", nil)
	if err != nil {
		recv.Close()
		return nil, err
	}
	// The default route may be a VPN without multicast, so join and send on
	// every multicast-capable IPv4 interface, loopback included (other
	// clients on this machine).
	ifaces := multicastInterfaces()
	rpc := ipv4.NewPacketConn(recv)
	for i := range ifaces {
		_ = rpc.JoinGroup(&ifaces[i], group) // already joined on the default one: error ignored
	}
	spc := ipv4.NewPacketConn(send)
	_ = spc.SetMulticastLoopback(true)
	_ = spc.SetMulticastTTL(1)
	c := make([]byte, 8)
	rand.Read(c)
	s := &Service{group: group, port: port, cookie: hex.EncodeToString(c), found: found,
		log: log, recv: recv, send: send, sendPC: spc, ifaces: ifaces, last: map[[20]byte]time.Time{}}
	s.wg.Add(1)
	go s.readLoop()
	return s, nil
}

// Announce tells the LAN we have these torrents. Torrents announced less
// than MinInterval ago are skipped.
func (s *Service) Announce(ihs ...[20]byte) {
	now := time.Now()
	for _, ih := range ihs {
		s.mu.Lock()
		if now.Sub(s.last[ih]) < MinInterval {
			s.mu.Unlock()
			continue
		}
		s.last[ih] = now
		s.mu.Unlock()
		msg := fmt.Sprintf("BT-SEARCH * HTTP/1.1\r\nHost: %s\r\nPort: %d\r\nInfohash: %x\r\ncookie: %s\r\n\r\n\r\n",
			s.group, s.port, ih, s.cookie)
		sent := false
		for i := range s.ifaces {
			if s.sendPC.SetMulticastInterface(&s.ifaces[i]) != nil {
				continue
			}
			if _, err := s.send.WriteToUDP([]byte(msg), s.group); err == nil {
				sent = true
			}
		}
		if !sent {
			s.log.Debug("lsd announce failed on every interface")
		}
	}
}

func (s *Service) Close() {
	s.recv.Close()
	s.send.Close()
	s.wg.Wait()
}

func (s *Service) readLoop() {
	defer s.wg.Done()
	buf := make([]byte, 1500)
	for {
		n, from, err := s.recv.ReadFromUDP(buf)
		if err != nil {
			return
		}
		ihs, port, cookie, ok := parse(buf[:n])
		if !ok || cookie == s.cookie {
			continue
		}
		ip, _ := netip.AddrFromSlice(from.IP)
		peer := netip.AddrPortFrom(ip.Unmap(), port)
		for _, ih := range ihs {
			s.found(ih, peer)
		}
	}
}

// parse reads a BT-SEARCH message.
func parse(b []byte) (ihs [][20]byte, port uint16, cookie string, ok bool) {
	r := textproto.NewReader(bufio.NewReader(bytes.NewReader(b)))
	line, err := r.ReadLine()
	if err != nil || !strings.HasPrefix(line, "BT-SEARCH * HTTP/1.") {
		return nil, 0, "", false
	}
	h, err := r.ReadMIMEHeader()
	if err != nil && len(h) == 0 {
		return nil, 0, "", false
	}
	p, err := strconv.ParseUint(h.Get("Port"), 10, 16)
	if err != nil || p == 0 {
		return nil, 0, "", false
	}
	for _, v := range h.Values("Infohash") {
		raw, err := hex.DecodeString(strings.TrimSpace(v))
		if err == nil && len(raw) == 20 {
			ihs = append(ihs, [20]byte(raw))
		}
	}
	return ihs, uint16(p), h.Get("Cookie"), len(ihs) > 0
}

func multicastInterfaces() []net.Interface {
	all, _ := net.Interfaces()
	var out []net.Interface
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				out = append(out, i)
				break
			}
		}
	}
	return out
}
