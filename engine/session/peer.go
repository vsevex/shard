package session

import (
	"bufio"
	"net"
	"net/netip"
	"sync"
	"time"

	"shard/engine/bitfield"
	"shard/engine/picker"
	"shard/engine/ratelimit"
	"shard/engine/wire"
)

type peer struct {
	t           *Torrent
	conn        net.Conn
	addr        netip.AddrPort
	id          [20]byte
	inbound     bool
	connectedAt time.Time
	supportsExt bool
	supportsDHT bool
	encrypted   bool // RC4 via MSE

	// Guarded by t.mu.
	has            *bitfield.Bitfield
	amChoking      bool
	amInterested   bool
	peerChoking    bool
	peerInterested bool
	outstanding    map[picker.Block]struct{}
	lastActivity   time.Time
	snubbed        bool
	downloaded     int64
	uploaded       int64
	lastDownloaded int64
	lastUploaded   int64
	downRate       float64
	upRate         float64
	closed         bool

	// From the peer's extension handshake.
	ext        map[string]uint8 // extension name -> the peer's message ID
	listenPort uint16
	reqq       int
	client     string
	metaSize   int

	metaOutstanding int
	metaLastReq     time.Time
	metaRejected    bool
	pexSent         map[netip.AddrPort]bool

	wmu  sync.Mutex
	wq   []*wire.Message
	wake chan struct{}
	quit chan struct{}
}

func newPeer(t *Torrent, conn net.Conn, addr netip.AddrPort, hs wire.Handshake, inbound bool) *peer {
	return &peer{
		t:           t,
		conn:        conn,
		addr:        addr,
		id:          hs.PeerID,
		inbound:     inbound,
		connectedAt: time.Now(),
		supportsExt: hs.SupportsExtensions(),
		supportsDHT: hs.SupportsDHT(),
		has:         bitfield.New(t.have.Len()),
		amChoking:   true,
		peerChoking: true,
		outstanding: map[picker.Block]struct{}{},
		ext:         map[string]uint8{},
		wake:        make(chan struct{}, 1),
		quit:        make(chan struct{}),
	}
}

// queueDepth is how many block requests to keep in flight: about two
// seconds' worth at the peer's current rate, within the peer's own limit.
func (p *peer) queueDepth() int {
	if p.snubbed {
		return 1
	}
	d := min(max(int(p.downRate*2/picker.BlockSize), 16), 250)
	if p.reqq > 0 {
		d = min(d, p.reqq)
	}
	return d
}

// send queues m (nil for keep-alive). It never blocks, so it is safe under t.mu.
func (p *peer) send(m *wire.Message) {
	p.wmu.Lock()
	p.wq = append(p.wq, m)
	p.wmu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *peer) readLoop() {
	defer p.t.wg.Done()
	r := bufio.NewReaderSize(ratelimit.Reader{R: p.conn, L: p.t.c.downLimit, Done: p.quit}, 64<<10)
	var err error
	for {
		_ = p.conn.SetReadDeadline(time.Now().Add(3 * time.Minute))
		var m *wire.Message
		if m, err = wire.ReadMessage(r); err != nil {
			break
		}
		if err = p.t.handleMessage(p, m); err != nil {
			break
		}
	}
	p.t.dropPeer(p, err)
}

func (p *peer) writeLoop() {
	defer p.t.wg.Done()
	w := bufio.NewWriterSize(ratelimit.Writer{W: p.conn, L: p.t.c.upLimit, Done: p.quit}, 64<<10)
	keepalive := time.NewTicker(90 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-p.quit:
			return
		case <-p.wake:
		case <-keepalive.C:
			p.send(nil)
			continue
		}
		p.wmu.Lock()
		q := p.wq
		p.wq = nil
		p.wmu.Unlock()
		if len(q) == 0 {
			continue
		}
		for _, m := range q {
			// Per message: under an upload limit a long queue may take minutes.
			_ = p.conn.SetWriteDeadline(time.Now().Add(time.Minute))
			if _, err := w.Write(m.Encode()); err != nil {
				p.t.dropPeer(p, err)
				return
			}
		}
		if err := w.Flush(); err != nil {
			p.t.dropPeer(p, err)
			return
		}
	}
}
