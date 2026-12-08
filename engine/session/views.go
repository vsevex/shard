package session

import (
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"shard/engine/magnet"
	"shard/engine/portmap"
)

// FileInfo describes one file of a torrent for display.
type FileInfo struct {
	Path      string // relative to the download directory, '/'-separated
	Length    int64
	Completed int64 // bytes of this file inside verified pieces
	Priority  Priority
}

// Files lists the torrent's files with their progress (nil until metadata is known).
func (t *Torrent) Files() []FileInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info == nil {
		return nil
	}
	files := t.info.Files
	done := make([]int64, len(files))
	for p := 0; p < t.have.Len(); p++ {
		if !t.have.Has(p) {
			continue
		}
		start := t.info.PieceOffset(p)
		end := start + t.info.PieceSize(p)
		i := sort.Search(len(files), func(i int) bool { return files[i].Offset+files[i].Length > start })
		for ; i < len(files) && files[i].Offset < end; i++ {
			done[i] += min(end, files[i].Offset+files[i].Length) - max(start, files[i].Offset)
		}
	}
	out := make([]FileInfo, 0, len(files))
	for i, f := range files {
		if f.Padding {
			continue
		}
		out = append(out, FileInfo{Path: strings.Join(f.Path, "/"), Length: f.Length, Completed: done[i], Priority: t.filePriority(i)})
	}
	return out
}

// PeerInfo describes one connected peer for display.
type PeerInfo struct {
	Addr       string
	Client     string
	Inbound    bool
	Encrypted  bool
	Progress   float64 // fraction of pieces the peer has
	DownRate   float64 // bytes/s we receive from it
	UpRate     float64
	Downloaded int64
	Uploaded   int64
	// Flags in the usual client shorthand: D downloading from it, d we want
	// to but it chokes us, U uploading to it, u it wants to but we choke it,
	// I incoming, E extension protocol, X encrypted (RC4), S snubbed.
	Flags string
}

// Peers lists connected peers, fastest first.
func (t *Torrent) Peers() []PeerInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]PeerInfo, 0, len(t.peers))
	for _, p := range t.peers {
		var f strings.Builder
		switch {
		case p.amInterested && !p.peerChoking:
			f.WriteByte('D')
		case p.amInterested:
			f.WriteByte('d')
		}
		switch {
		case p.peerInterested && !p.amChoking:
			f.WriteByte('U')
		case p.peerInterested:
			f.WriteByte('u')
		}
		if p.inbound {
			f.WriteByte('I')
		}
		if p.supportsExt {
			f.WriteByte('E')
		}
		if p.encrypted {
			f.WriteByte('X')
		}
		if p.snubbed {
			f.WriteByte('S')
		}
		progress := 0.0
		if n := p.has.Len(); n > 0 {
			progress = float64(p.has.Count()) / float64(n)
		}
		out = append(out, PeerInfo{
			Addr: p.addr.String(), Client: p.client, Inbound: p.inbound, Encrypted: p.encrypted, Progress: progress,
			DownRate: p.downRate, UpRate: p.upRate, Downloaded: p.downloaded, Uploaded: p.uploaded,
			Flags: f.String(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].DownRate+out[i].UpRate > out[j].DownRate+out[j].UpRate
	})
	return out
}

// PieceMap summarizes piece states into at most buckets cells for drawing.
// Each cell is 0–200 for the share of verified pieces it covers, or 255
// if none are verified but some are being downloaded.
func (t *Torrent) PieceMap(buckets int) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.have == nil {
		return nil
	}
	n := t.have.Len()
	if n == 0 || buckets <= 0 {
		return nil
	}
	buckets = min(buckets, n)
	out := make([]byte, buckets)
	for b := 0; b < buckets; b++ {
		lo, hi := b*n/buckets, (b+1)*n/buckets
		have, pending := 0, false
		for i := lo; i < hi; i++ {
			if t.have.Has(i) {
				have++
			} else if t.picker != nil && t.picker.Pending(i) {
				pending = true
			}
		}
		switch {
		case have > 0:
			out[b] = byte(200 * have / (hi - lo))
		case pending:
			out[b] = 255
		}
	}
	return out
}

// Magnet returns a magnet link for the torrent, with its trackers.
func (t *Torrent) Magnet() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := magnet.Magnet{InfoHash: t.ih, Name: t.name}
	for _, tier := range t.tiers {
		m.Trackers = append(m.Trackers, tier...)
	}
	return m.String()
}

// InfoHashHex is the info hash as 40 lowercase hex characters.
func (t *Torrent) InfoHashHex() string { return hex.EncodeToString(t.ih[:]) }

// ---- client-wide ----

// ClientStats sums all torrents.
type ClientStats struct {
	DownloadRate float64
	UploadRate   float64
	Torrents     int
	Active       int
	DHTNodes     int
	Port         uint16
}

func (c *Client) Stats() ClientStats {
	s := ClientStats{Port: c.port}
	for _, t := range c.Torrents() {
		ts := t.Stats()
		s.Torrents++
		s.DownloadRate += ts.DownloadRate
		s.UploadRate += ts.UploadRate
		if ts.State != StatePaused && ts.State != StateError {
			s.Active++
		}
	}
	if c.dht != nil {
		s.DHTNodes = c.dht.Size()
	}
	return s
}

// limitsMu guards the clients' seed limits, which can change while torrents run.
var limitsMu sync.Mutex

// SetSeedLimits changes the default seed limits for all torrents (0 = unlimited).
func (c *Client) SetSeedLimits(ratio float64, seedTime time.Duration) {
	limitsMu.Lock()
	c.cfg.SeedRatioLimit, c.cfg.SeedTimeLimit = ratio, seedTime
	limitsMu.Unlock()
}

// SetRateLimits changes the global speed limits in bytes per second (0 = unlimited).
func (c *Client) SetRateLimits(down, up int64) {
	c.downLimit.SetRate(down)
	c.upLimit.SetRate(up)
}

// RateLimits returns the global speed limits.
func (c *Client) RateLimits() (down, up int64) { return c.downLimit.Rate(), c.upLimit.Rate() }

// PortMapStatus reports router port forwarding; ok is false when it is disabled.
func (c *Client) PortMapStatus() (s portmap.Status, ok bool) {
	if c.portmap == nil {
		return s, false
	}
	return c.portmap.Status(), true
}

// announcePort is the port trackers should give out: the router's
// external port if it mapped ours to a different one.
func (c *Client) announcePort() uint16 {
	if c.portmap != nil {
		if s := c.portmap.Status(); s.ExternalPort != 0 {
			return s.ExternalPort
		}
	}
	return c.port
}

// SeedLimits returns the default seed limits.
func (c *Client) SeedLimits() (float64, time.Duration) {
	limitsMu.Lock()
	defer limitsMu.Unlock()
	return c.cfg.SeedRatioLimit, c.cfg.SeedTimeLimit
}
