// Package session runs torrents: it owns the listening socket, the DHT
// node, peer connections, tracker announces, piece verification and
// persistence.
package session

import (
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"shard/engine/bitfield"
	"shard/engine/dht"
	"shard/engine/ipfilter"
	"shard/engine/lsd"
	"shard/engine/magnet"
	"shard/engine/metainfo"
	"shard/engine/portmap"
	"shard/engine/ratelimit"
	"shard/engine/tracker"
	"shard/engine/wire"
)

type Config struct {
	// ListenAddr is the TCP address for incoming peers, e.g. ":6881".
	// Empty means any free port on all interfaces. The DHT uses the same
	// port number over UDP when it is free.
	ListenAddr string
	// StateDir keeps torrents, resume data and DHT nodes across restarts.
	// Empty disables persistence.
	StateDir string
	// DHT enables the Mainline DHT node (BEP 5).
	DHT bool
	// DHTBootstrap overrides the bootstrap routers (nil: defaults, empty: none).
	DHTBootstrap       []string
	MaxPeersPerTorrent int
	// MaxUploadSlots is how many peers are unchoked at once per torrent,
	// including the optimistic slot.
	MaxUploadSlots int
	// SeedRatioLimit pauses a seeding torrent once uploaded >= ratio × size. 0 = unlimited.
	SeedRatioLimit float64
	// SeedTimeLimit pauses a torrent after it has seeded this long. 0 = unlimited.
	SeedTimeLimit time.Duration
	// DownloadLimit and UploadLimit cap peer traffic across all torrents,
	// in bytes per second. 0 = unlimited. Change them with SetRateLimits.
	DownloadLimit int64
	UploadLimit   int64
	// LSD enables Local Service Discovery (BEP 14) on the LAN. LSDAddr
	// overrides the multicast group (tests).
	LSD     bool
	LSDAddr string
	// PortMapping asks the router to forward the listening port (TCP) and
	// the DHT port (UDP) with NAT-PMP or UPnP.
	PortMapping bool
	// Encryption is the MSE/PE policy; change it with SetEncryption.
	Encryption Encryption
	// BindAddr, if set, is the only local address used: the listener, the
	// DHT, peers and trackers all go through it, so traffic stops rather
	// than leaving another way when that adapter (say, a VPN) goes down.
	BindAddr netip.Addr
	Logger   *slog.Logger
}

// AddOptions control a newly added torrent.
type AddOptions struct {
	Dir    string // download directory (required)
	Paused bool
	// Per-torrent seed limits: 0 uses the client default, a negative value means unlimited.
	SeedRatioLimit float64
	SeedTimeLimit  time.Duration
	Category       string
	// Files sets file priorities up front, by index in Files (padding files
	// left out). nil downloads everything; ignored for a magnet.
	Files []Priority
	// SelectFiles makes a magnet stop once its metadata arrives, so the
	// user can choose files; ConfirmFiles then starts it.
	SelectFiles bool
}

var ErrDuplicate = errors.New("session: torrent already added")

type Client struct {
	cfg     Config
	log     *slog.Logger
	peerID  [20]byte
	key     uint32
	ln      net.Listener
	port    uint16
	dht     *dht.Server
	dhtPort uint16
	wg      sync.WaitGroup

	downLimit, upLimit *ratelimit.Limiter
	lsd                *lsd.Service
	portmap            *portmap.Mapper
	encryption         atomic.Int32
	ipFilter           atomic.Pointer[ipfilter.Filter]
	blocked            atomic.Int64
	quit               chan struct{}

	mu       sync.Mutex
	closed   bool
	torrents map[[20]byte]*Torrent
}

func NewClient(cfg Config) (*Client, error) {
	if cfg.MaxPeersPerTorrent <= 0 {
		cfg.MaxPeersPerTorrent = 100
	}
	if cfg.MaxUploadSlots <= 0 {
		cfg.MaxUploadSlots = 4
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":0"
	}
	if cfg.BindAddr.IsValid() {
		_, port, err := net.SplitHostPort(cfg.ListenAddr)
		if err != nil {
			return nil, err
		}
		cfg.ListenAddr = net.JoinHostPort(cfg.BindAddr.String(), port)
		cfg.LSD, cfg.PortMapping = false, false // neither makes sense through a tunnel
	}
	tracker.SetLocalAddr(cfg.BindAddr)
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	if cfg.StateDir != "" {
		if err := os.MkdirAll(filepath.Join(cfg.StateDir, "torrents"), 0o755); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, err
	}
	c := &Client{
		cfg:       cfg,
		log:       log,
		peerID:    newPeerID(),
		key:       rand.Uint32(),
		ln:        ln,
		port:      uint16(ln.Addr().(*net.TCPAddr).Port),
		torrents:  map[[20]byte]*Torrent{},
		downLimit: ratelimit.New(cfg.DownloadLimit),
		upLimit:   ratelimit.New(cfg.UploadLimit),
		quit:      make(chan struct{}),
	}
	c.encryption.Store(int32(cfg.Encryption))
	if cfg.DHT {
		if err := c.startDHT(); err != nil {
			ln.Close()
			return nil, err
		}
	}
	if cfg.LSD {
		// LSD is best effort: a machine without multicast just goes without.
		if s, err := lsd.Start(cfg.LSDAddr, c.port, c.lsdFound, log); err != nil {
			log.Warn("local peer discovery unavailable", "err", err)
		} else {
			c.lsd = s
			c.wg.Add(1)
			go c.lsdLoop()
		}
	}
	if cfg.PortMapping {
		c.portmap = portmap.Start(c.port, c.dhtPort, log)
	}
	if cfg.StateDir != "" {
		c.restore()
	}
	c.wg.Add(1)
	go c.acceptLoop()
	return c, nil
}

// newPeerID returns an Azureus-style peer ID: -SH0060- plus 12 random bytes.
func newPeerID() [20]byte {
	var id [20]byte
	copy(id[:], "-SH0060-")
	crand.Read(id[8:])
	return id
}

// Port is the TCP port peers can connect to.
func (c *Client) Port() uint16 { return c.port }

// DHT returns the DHT node, or nil if disabled.
func (c *Client) DHT() *dht.Server { return c.dht }

func (c *Client) handshake(infoHash [20]byte) wire.Handshake {
	h := wire.Handshake{InfoHash: infoHash, PeerID: c.peerID}
	h.Reserved[5] |= 0x10 // extension protocol (BEP 10)
	if c.dht != nil {
		h.Reserved[7] |= 0x01 // DHT (BEP 5)
	}
	return h
}

// ---- adding and removing ----

// AddTorrent adds a torrent and, unless opts.Paused, starts it with a full check of existing data.
func (c *Client) AddTorrent(mi *metainfo.MetaInfo, opts AddOptions) (*Torrent, error) {
	return c.add(mi.InfoHash, mi.Info.Name, mi, mi.Trackers(), opts)
}

// AddMagnet adds a torrent from a magnet link. It fetches the metadata
// from peers (found through the magnet's trackers, the DHT and PEX), then
// downloads like any other torrent.
func (c *Client) AddMagnet(m *magnet.Magnet, opts AddOptions) (*Torrent, error) {
	name := m.Name
	if name == "" {
		name = hex.EncodeToString(m.InfoHash[:])
	}
	var tiers [][]string
	for _, tr := range m.Trackers {
		tiers = append(tiers, []string{tr})
	}
	t, err := c.add(m.InfoHash, name, nil, tiers, opts)
	if err != nil {
		return nil, err
	}
	var peers []netip.AddrPort
	for _, p := range m.Peers {
		if ap, err := netip.ParseAddrPort(p); err == nil {
			peers = append(peers, ap)
		}
	}
	t.AddPeers(peers)
	return t, nil
}

func (c *Client) add(ih [20]byte, name string, mi *metainfo.MetaInfo, tiers [][]string, opts AddOptions) (*Torrent, error) {
	if opts.Dir == "" {
		return nil, errors.New("session: no download directory")
	}
	dir, err := filepath.Abs(opts.Dir)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("session: client is closed")
	}
	if _, ok := c.torrents[ih]; ok {
		c.mu.Unlock()
		return nil, ErrDuplicate
	}
	t := newTorrent(c, ih, name, mi, tiers, dir)
	t.addedAt = time.Now()
	t.seedRatio = opts.SeedRatioLimit
	t.seedTime = opts.SeedTimeLimit
	t.paused = opts.Paused
	if mi != nil && opts.Files != nil {
		if err := t.setVisiblePrioritiesLocked(opts.Files); err != nil {
			c.mu.Unlock()
			return nil, err
		}
	}
	t.selectFiles = mi == nil && opts.SelectFiles
	t.category = opts.Category
	c.torrents[ih] = t
	if !opts.Paused {
		t.mu.Lock()
		t.startRunLocked(true)
		t.mu.Unlock()
	}
	c.mu.Unlock()
	t.saveResume()
	return t, nil
}

// Torrent returns the torrent with the given info hash, or nil.
func (c *Client) Torrent(infoHash [20]byte) *Torrent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.torrents[infoHash]
}

// Torrents lists all torrents, running or paused.
func (c *Client) Torrents() []*Torrent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*Torrent, 0, len(c.torrents))
	for _, t := range c.torrents {
		out = append(out, t)
	}
	return out
}

// RemoveTorrent stops a torrent and forgets it. With deleteData its
// downloaded files are deleted too.
func (c *Client) RemoveTorrent(t *Torrent, deleteData bool) error {
	c.mu.Lock()
	delete(c.torrents, t.InfoHash())
	c.mu.Unlock()
	t.remove()
	if c.cfg.StateDir != "" {
		if err := os.Remove(t.resumePath()); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if deleteData {
		return t.deleteData()
	}
	return nil
}

// Close stops every torrent (announcing "stopped" to trackers), saves
// resume data and DHT nodes, and closes the sockets.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.quit)
	ts := make([]*Torrent, 0, len(c.torrents))
	for _, t := range c.torrents {
		ts = append(ts, t)
	}
	c.mu.Unlock()

	c.ln.Close()
	var wg sync.WaitGroup
	for _, t := range ts {
		wg.Add(1)
		go func() { defer wg.Done(); t.shutdown() }()
	}
	wg.Wait()
	if c.dht != nil {
		c.saveDHT()
		c.dht.Close()
	}
	if c.lsd != nil {
		c.lsd.Close()
	}
	if c.portmap != nil {
		c.portmap.Close()
	}
	c.wg.Wait()
}

// ---- persistence ----

// restore loads every torrent saved in StateDir. Torrents whose files are
// unchanged since the last save start without a recheck.
func (c *Client) restore() {
	dir := filepath.Join(c.cfg.StateDir, "torrents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.log.Warn("reading state dir", "err", err)
		return
	}
	for _, e := range entries {
		name := e.Name()
		hexHash, ok := strings.CutSuffix(name, ".json")
		if !ok {
			continue
		}
		raw, err := hex.DecodeString(hexHash)
		if err != nil || len(raw) != 20 {
			continue
		}
		ih := [20]byte(raw)
		rd, err := loadResume(filepath.Join(dir, name))
		if err != nil {
			c.log.Warn("skipping unreadable resume file", "file", name, "err", err)
			continue
		}
		var mi *metainfo.MetaInfo
		if len(rd.InfoBytes) > 0 {
			mi, err = metainfo.FromInfo(rd.InfoBytes, rd.Trackers)
			if err != nil || mi.InfoHash != ih {
				c.log.Warn("skipping invalid resume file", "file", name, "err", err)
				continue
			}
		}
		display := rd.Name
		if display == "" {
			display = hexHash
		}
		t := newTorrent(c, ih, display, mi, rd.Trackers, rd.SaveDir)
		t.applyResume(rd)
		fullCheck := true
		if mi != nil && rd.Have != nil && stampsEqual(rd.Files, t.currentStamps()) {
			if bf, err := bitfield.FromBytes(rd.Have, mi.Info.NumPieces()); err == nil {
				t.have = bf
				t.haveValid = true
				fullCheck = false
			}
		}
		c.torrents[ih] = t
		if !t.paused {
			t.mu.Lock()
			t.startRunLocked(fullCheck)
			t.mu.Unlock()
		}
		c.log.Info("restored torrent", "name", display, "paused", t.paused, "metadata", mi != nil, "recheck", fullCheck && mi != nil)
	}
}

type dhtState struct {
	ID    string   `json:"id"`
	Nodes []string `json:"nodes"`
}

func (c *Client) dhtStatePath() string { return filepath.Join(c.cfg.StateDir, "dht.json") }

// startDHT listens on the TCP port number over UDP (falling back to any
// port), reusing the saved node ID and contacting the saved nodes.
func (c *Client) startDHT() error {
	var st dhtState
	var id [20]byte
	if c.cfg.StateDir != "" {
		if data, err := os.ReadFile(c.dhtStatePath()); err == nil && json.Unmarshal(data, &st) == nil {
			if raw, err := hex.DecodeString(st.ID); err == nil && len(raw) == 20 {
				id = [20]byte(raw)
			}
		}
	}
	host, _, _ := net.SplitHostPort(c.cfg.ListenAddr)
	cfg := dht.Config{
		Addr:      net.JoinHostPort(host, strconv.Itoa(int(c.port))),
		ID:        id,
		Bootstrap: c.cfg.DHTBootstrap,
		Logger:    c.log,
	}
	s, err := dht.New(cfg)
	if err != nil {
		cfg.Addr = net.JoinHostPort(host, "0")
		if s, err = dht.New(cfg); err != nil {
			return err
		}
	}
	c.dht = s
	c.dhtPort = s.LocalAddr().Port()
	for _, n := range st.Nodes {
		if ap, err := netip.ParseAddrPort(n); err == nil {
			s.AddNode(ap)
		}
	}
	c.log.Info("dht started", "port", c.dhtPort, "saved_nodes", len(st.Nodes))
	return nil
}

func (c *Client) saveDHT() {
	if c.cfg.StateDir == "" {
		return
	}
	id := c.dht.ID()
	st := dhtState{ID: hex.EncodeToString(id[:])}
	for _, n := range c.dht.Nodes() {
		st.Nodes = append(st.Nodes, n.String())
	}
	if data, err := json.Marshal(st); err == nil {
		if err := writeFileAtomic(c.dhtStatePath(), data); err != nil {
			c.log.Warn("save dht state", "err", err)
		}
	}
}

// ---- incoming connections ----

func (c *Client) acceptLoop() {
	defer c.wg.Done()
	for {
		conn, err := c.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			c.log.Warn("accept failed", "err", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go c.handleIncoming(conn)
	}
}

func (c *Client) handleIncoming(raw net.Conn) {
	_ = raw.SetDeadline(time.Now().Add(20 * time.Second))
	if c.isBlocked(addrPortOf(raw.RemoteAddr()).Addr()) {
		raw.Close()
		return
	}
	conn, hs, err := c.acceptHandshake(raw)
	if err != nil {
		raw.Close()
		return
	}
	c.mu.Lock()
	t := c.torrents[hs.InfoHash]
	c.mu.Unlock()
	if t == nil || hs.PeerID == c.peerID {
		raw.Close()
		return
	}
	if err := wire.WriteHandshake(conn, c.handshake(hs.InfoHash)); err != nil {
		raw.Close()
		return
	}
	_ = raw.SetDeadline(time.Time{})
	t.addConn(conn, addrPortOf(raw.RemoteAddr()), hs, true)
}

func addrPortOf(a net.Addr) netip.AddrPort {
	if ta, ok := a.(*net.TCPAddr); ok {
		ap := ta.AddrPort()
		return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	}
	ap, _ := netip.ParseAddrPort(a.String())
	return ap
}

// Logger is the client's logger.
func (c *Client) Logger() *slog.Logger { return c.log }
