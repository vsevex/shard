package session

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"shard/engine/bitfield"
	"shard/engine/metainfo"
	"shard/engine/picker"
	"shard/engine/storage"
)

type State int

const (
	StatePaused   State = iota
	StateMetadata       // magnet: fetching the info dictionary from peers
	StateChecking
	StateDownloading
	StateSeeding
	StateError
)

func (s State) String() string {
	return [...]string{"paused", "metadata", "checking", "downloading", "seeding", "error"}[s]
}

const (
	maxKnownPeers = 2000
	maxHalfOpen   = 48 // connection attempts in flight per torrent
	snubTimeout   = 45 * time.Second
	maxBlockReq   = 128 << 10
	saveInterval  = 60 // seconds between periodic resume saves
)

var (
	errStopped   = errors.New("torrent stopped")
	errBothSeeds = errors.New("both sides are seeds")
	errSelf      = errors.New("connected to ourselves")
)

// Stats is a snapshot of a torrent for display.
type Stats struct {
	Name        string
	InfoHash    [20]byte
	State       State
	Err         error
	SaveDir     string
	HasMetadata bool
	// NeedsFiles is set on a magnet added with SelectFiles once its metadata
	// has arrived: it waits for ConfirmFiles.
	NeedsFiles  bool
	Category    string
	TotalLength int64 // 0 until metadata is known
	// WantedLength is the size of the files not skipped; WantedCompleted is
	// how much of them is verified. They equal TotalLength and
	// BytesCompleted when nothing is skipped.
	WantedLength    int64
	WantedCompleted int64
	BytesCompleted  int64
	PiecesHave      int
	PiecesTotal     int
	PiecesChecked   int // progress of the last check; 0 if the run skipped checking
	DownloadRate    float64
	UploadRate      float64
	Downloaded      int64 // payload bytes, all time
	Uploaded        int64
	Ratio           float64 // uploaded / size
	SeedingTime     time.Duration
	Peers           int
	KnownPeers      int
	HashFailures    int
	AddedAt         time.Time
	CompletedAt     time.Time
	// Finished means the torrent was paused automatically after reaching its seed limits.
	Finished bool
}

// TrackerStatus is the last announce result for one tracker.
type TrackerStatus struct {
	URL      string
	Err      string
	Peers    int
	Seeders  int
	Leechers int
	Next     time.Time
}

type Torrent struct {
	c   *Client
	ih  [20]byte
	dir string

	opMu     sync.Mutex // serializes Start, Pause, Recheck, shutdown, remove and the switch from magnet to torrent
	saveMu   sync.Mutex
	done     chan struct{} // closed the first time every piece is verified
	doneOnce sync.Once
	wake     chan struct{} // nudges the connector

	// mi, info and log change only between runs (when metadata arrives),
	// so run goroutines may read them without t.mu. info is nil for a
	// magnet whose metadata has not arrived yet.
	mi   *metainfo.MetaInfo
	info *metainfo.Info
	log  *slog.Logger

	// Per-run resources, replaced only while no goroutine of the previous run is alive.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	store  *storage.Storage

	mu          sync.Mutex
	name        string
	tiers       [][]string
	active      bool // a run exists (possibly failed) and has not been cleaned up
	removed     bool
	state       State
	err         error
	paused      bool // the user (or a seed limit) wants this torrent stopped; persisted
	finished    bool // paused because seed limits were reached
	haveValid   bool // have reflects what is on disk
	stamps      []fileStamp
	have        *bitfield.Bitfield
	filePrio    []Priority                   // per info.Files entry; nil = all normal; persisted
	piecePrio   []int8                       // derived from filePrio; nil = every piece wanted
	selectFiles bool                         // magnet waiting for the user to choose files; persisted
	category    string                       // persisted
	streams     map[*FileReader]streamWindow // open readers and the pieces they need next
	pieceSig    chan struct{}                // closed and replaced whenever a piece is verified
	picker      *picker.Picker
	bufs        map[int][]byte // pieces being assembled
	peers       map[netip.AddrPort]*peer
	dialing     map[netip.AddrPort]struct{}
	known       map[netip.AddrPort]time.Time // candidate peers -> earliest next dial
	trackers    map[string]*TrackerStatus
	optimistic  *peer
	meta        *metadataFetch
	checked     int
	unchoked    int
	// session counters (reported to trackers) and all-time totals (persisted)
	downloaded, uploaded int64
	totalDown, totalUp   int64
	lastDown, lastUp     int64
	downRate, upRate     float64
	hashFails            int
	addedAt              time.Time
	completedAt          time.Time
	seedingTime          time.Duration
	seedRatio            float64       // 0 = client default, <0 = unlimited
	seedTime             time.Duration // 0 = client default, <0 = unlimited
}

// newTorrent creates a torrent. mi may be nil for a magnet link.
func newTorrent(c *Client, ih [20]byte, name string, mi *metainfo.MetaInfo, tiers [][]string, dir string) *Torrent {
	t := &Torrent{
		c:        c,
		ih:       ih,
		dir:      dir,
		done:     make(chan struct{}),
		wake:     make(chan struct{}, 1),
		pieceSig: make(chan struct{}),
		streams:  map[*FileReader]streamWindow{},
		name:     name,
		tiers:    tiers,
		state:    StatePaused,
		have:     bitfield.New(0),
		known:    map[netip.AddrPort]time.Time{},
		peers:    map[netip.AddrPort]*peer{},
		trackers: map[string]*TrackerStatus{},
	}
	t.setMetaInfo(mi)
	return t
}

// setMetaInfo installs the torrent's metadata. Only called before the
// first run or between runs.
func (t *Torrent) setMetaInfo(mi *metainfo.MetaInfo) {
	t.mi = mi
	if mi != nil {
		t.info = &mi.Info
		t.name = mi.Info.Name
		t.have = bitfield.New(mi.Info.NumPieces())
	}
	t.filePrio = nil
	t.recomputePiecePrioLocked()
	t.log = t.c.log.With("torrent", t.name)
}

func (t *Torrent) InfoHash() [20]byte { return t.ih }

func (t *Torrent) Name() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.name
}

// MetaInfo returns the torrent's metadata, or nil while a magnet is still fetching it.
func (t *Torrent) MetaInfo() *metainfo.MetaInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mi
}

// Done is closed the first time the download is complete.
func (t *Torrent) Done() <-chan struct{} { return t.done }

func (t *Torrent) public() bool { return t.info == nil || !t.info.Private }

// ---- lifecycle ----

// Start resumes a paused or failed torrent. Starting a torrent that was
// paused by its seed limits lifts those limits for it.
func (t *Torrent) Start() {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.mu.Lock()
	if t.removed || (t.active && t.state != StateError) {
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	t.stopRun(StatePaused) // clean up a failed run

	stamps := t.currentStamps()
	t.mu.Lock()
	if t.finished {
		t.finished = false
		t.seedRatio, t.seedTime = -1, -1
	}
	t.paused = false
	if t.info != nil {
		t.selectFiles = false // started without choosing: download everything
	}
	t.err = nil
	full := !t.haveValid || !stampsEqual(t.stamps, stamps)
	t.startRunLocked(full)
	t.mu.Unlock()
	t.saveResume()
}

// Pause disconnects all peers and stops the torrent until Start.
func (t *Torrent) Pause() {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.mu.Lock()
	t.paused = true
	t.mu.Unlock()
	t.stopRun(StatePaused)
}

// Recheck hashes all data again, then continues (also if it was paused).
func (t *Torrent) Recheck() {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.stopRun(StatePaused)
	t.mu.Lock()
	if !t.removed {
		t.paused = false
		t.haveValid = false
		t.startRunLocked(true)
	}
	t.mu.Unlock()
	t.saveResume()
}

// shutdown stops the torrent for client exit, keeping its paused flag.
func (t *Torrent) shutdown() {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.stopRun(StatePaused)
}

func (t *Torrent) remove() {
	t.opMu.Lock()
	defer t.opMu.Unlock()
	t.stopRun(StatePaused)
	t.mu.Lock()
	t.removed = true
	t.mu.Unlock()
}

// startRunLocked begins a run. With metadata: check (or trust) the data,
// then connect, announce and transfer. Without: find peers and fetch the
// metadata. Called with t.mu held.
func (t *Torrent) startRunLocked(fullCheck bool) {
	t.ctx, t.cancel = context.WithCancel(context.Background())
	t.store, t.picker = nil, nil
	if t.info != nil {
		t.store = storage.New(t.info, t.dir)
		t.picker = picker.New(t.info.NumPieces(), func(i int) int { return int(t.info.PieceSize(i)) })
		t.picker.SetPriorities(t.piecePrio)
	}
	t.bufs = map[int][]byte{}
	t.peers = map[netip.AddrPort]*peer{}
	t.dialing = map[netip.AddrPort]struct{}{}
	t.trackers = map[string]*TrackerStatus{}
	t.optimistic = nil
	t.meta = nil
	t.unchoked, t.checked = 0, 0
	t.downloaded, t.uploaded, t.lastDown, t.lastUp = 0, 0, 0, 0
	t.downRate, t.upRate = 0, 0
	t.state = StateChecking
	if t.info == nil {
		t.state = StateMetadata
	}
	t.err = nil
	t.active = true
	if fullCheck {
		t.haveValid = false
	}
	t.wg.Add(1)
	go t.run(fullCheck)
}

// stopRun ends the current run, if any, and saves resume data. It must
// not be called from a run goroutine.
func (t *Torrent) stopRun(newState State) {
	t.mu.Lock()
	wasActive := t.active
	t.active = false
	t.state = newState
	t.optimistic = nil
	peers := make([]*peer, 0, len(t.peers))
	for _, p := range t.peers {
		peers = append(peers, p)
	}
	t.mu.Unlock()

	if wasActive {
		t.cancel()
		for _, p := range peers {
			t.dropPeer(p, errStopped)
		}
		t.wg.Wait()
		if t.store != nil {
			if err := t.store.Sync(); err != nil {
				t.log.Warn("sync", "err", err)
			}
			t.store.Close()
		}
	}
	t.saveResume()
}

func (t *Torrent) run(fullCheck bool) {
	defer t.wg.Done()
	var checked *bitfield.Bitfield
	if t.info != nil {
		if err := t.store.Prepare(); err != nil {
			t.fail(err)
			return
		}
		if fullCheck {
			h, err := t.store.Check(t.ctx, func(n int) {
				t.mu.Lock()
				t.checked = n
				t.mu.Unlock()
			})
			if err != nil {
				if t.ctx.Err() == nil {
					t.fail(err)
				}
				return
			}
			checked = h
		}
	}

	t.mu.Lock()
	if !t.active || (t.state != StateChecking && t.state != StateMetadata) {
		t.mu.Unlock()
		return
	}
	if t.info != nil {
		if checked != nil {
			t.have = checked
			t.haveValid = true
		}
		for i := 0; i < t.have.Len(); i++ {
			if t.have.Has(i) {
				t.picker.SetHave(i)
			}
		}
		t.signalPiecesLocked()
		if t.completeLocked() {
			t.state = StateSeeding
			t.markCompleteLocked()
		} else {
			t.state = StateDownloading
		}
	}
	var urls []string
	for _, tier := range t.tiers {
		for _, u := range tier {
			if _, dup := t.trackers[u]; !dup {
				t.trackers[u] = &TrackerStatus{URL: u}
				urls = append(urls, u)
			}
		}
	}
	useDHT := t.c.dht != nil && t.public()
	t.wg.Add(2 + len(urls))
	go t.connectLoop()
	go t.tickLoop()
	for _, u := range urls {
		go t.announceLoop(u)
	}
	if useDHT {
		t.wg.Add(1)
		go t.dhtLoop()
	}
	if t.c.lsd != nil && t.public() {
		go t.c.lsd.Announce(t.ih)
	}
	t.log.Info("running", "state", t.state, "have", t.have.Count(), "pieces", t.have.Len(),
		"checked", fullCheck && t.info != nil, "trackers", len(urls), "dht", useDHT)
	t.mu.Unlock()
	if fullCheck && t.info != nil {
		t.saveResume()
	}
}

// fail puts the torrent in the error state. The run is cleaned up by the
// next Start, Pause or shutdown.
func (t *Torrent) fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		return
	}
	t.log.Error("torrent failed", "err", err)
	t.state = StateError
	t.err = err
	t.cancel()
	for _, p := range t.peers {
		p.conn.Close()
	}
}

func (t *Torrent) markCompleteLocked() {
	t.doneOnce.Do(func() { close(t.done) })
	if t.completedAt.IsZero() {
		t.completedAt = time.Now()
	}
}

// ---- display ----

// Stats returns a snapshot for display.
func (t *Torrent) Stats() Stats {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Stats{
		Name:           t.name,
		InfoHash:       t.ih,
		State:          t.state,
		Err:            t.err,
		SaveDir:        t.dir,
		HasMetadata:    t.info != nil,
		NeedsFiles:     t.selectFiles && t.info != nil,
		Category:       t.category,
		BytesCompleted: t.bytesCompleted(),
		PiecesHave:     t.have.Count(),
		PiecesTotal:    t.have.Len(),
		PiecesChecked:  t.checked,
		DownloadRate:   t.downRate,
		UploadRate:     t.upRate,
		Downloaded:     t.totalDown,
		Uploaded:       t.totalUp,
		SeedingTime:    t.seedingTime,
		Peers:          len(t.peers),
		KnownPeers:     len(t.known),
		HashFailures:   t.hashFails,
		AddedAt:        t.addedAt,
		CompletedAt:    t.completedAt,
		Finished:       t.finished,
	}
	if t.info != nil {
		s.TotalLength = t.info.TotalLength
		s.WantedLength, s.WantedCompleted = s.TotalLength, s.BytesCompleted
		if t.piecePrio != nil {
			s.WantedLength, s.WantedCompleted = t.wantedBytesLocked()
		}
		s.Ratio = float64(t.totalUp) / float64(t.info.TotalLength)
	}
	return s
}

// Trackers returns the status of each tracker in the current run.
func (t *Torrent) Trackers() []TrackerStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]TrackerStatus, 0, len(t.trackers))
	for _, ts := range t.trackers {
		out = append(out, *ts)
	}
	return out
}

func (t *Torrent) bytesCompleted() int64 {
	if t.info == nil {
		return 0
	}
	n := int64(t.have.Count()) * t.info.PieceLength
	if last := t.info.NumPieces() - 1; t.have.Has(last) {
		n -= t.info.PieceLength - t.info.PieceSize(last)
	}
	return n
}

// ---- periodic work ----

func (t *Torrent) tickLoop() {
	defer t.wg.Done()
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for n := 1; ; n++ {
		select {
		case <-t.ctx.Done():
			return
		case <-tk.C:
		}
		t.mu.Lock()
		limitHit := t.tick(n)
		t.mu.Unlock()
		if limitHit {
			go t.Pause() // Pause waits for this goroutine, so it cannot run here
		}
		if n%saveInterval == 0 {
			t.saveResume()
		}
	}
}

func ema(prev, sample float64) float64 { return prev*0.6 + sample*0.4 }

// tick runs once a second with t.mu held. It reports whether the seed
// limits were just reached.
func (t *Torrent) tick(n int) bool {
	now := time.Now()
	t.downRate = ema(t.downRate, float64(t.downloaded-t.lastDown))
	t.upRate = ema(t.upRate, float64(t.uploaded-t.lastUp))
	t.lastDown, t.lastUp = t.downloaded, t.uploaded

	released := false
	for _, p := range t.peers {
		p.downRate = ema(p.downRate, float64(p.downloaded-p.lastDownloaded))
		p.upRate = ema(p.upRate, float64(p.uploaded-p.lastUploaded))
		p.lastDownloaded, p.lastUploaded = p.downloaded, p.uploaded
		if len(p.outstanding) > 0 && now.Sub(p.lastActivity) > snubTimeout {
			p.snubbed = true
			t.releaseRequests(p, true)
			released = true
		}
		if t.state == StateMetadata && n%5 == 0 {
			t.requestMetadata(p) // retries timed-out metadata requests
		}
	}
	if released {
		for _, p := range t.peers {
			t.requestMore(p)
		}
	}
	if n%10 == 0 {
		t.rechoke(n%30 == 0)
	}
	if t.public() && n%pexInterval == 0 {
		t.sendPEX()
	}

	if t.state != StateSeeding {
		return false
	}
	t.seedingTime += time.Second
	if !t.finished && t.seedLimitReached() {
		t.finished = true
		t.paused = true
		t.log.Info("seed limit reached; pausing", "ratio", float64(t.totalUp)/float64(t.info.TotalLength), "seeding", t.seedingTime)
		return true
	}
	return false
}

func effectiveLimit[T float64 | time.Duration](own, def T) T {
	switch {
	case own < 0:
		return 0
	case own > 0:
		return own
	}
	return def
}

func (t *Torrent) seedLimitReached() bool {
	defRatio, defTime := t.c.SeedLimits()
	if r := effectiveLimit(t.seedRatio, defRatio); r > 0 && float64(t.totalUp) >= r*float64(t.info.TotalLength) {
		return true
	}
	if d := effectiveLimit(t.seedTime, defTime); d > 0 && t.seedingTime >= d {
		return true
	}
	return false
}

// SetSeedLimits overrides the client's seed limits for this torrent
// (0 = client default, negative = unlimited).
func (t *Torrent) SetSeedLimits(ratio float64, seedTime time.Duration) {
	t.mu.Lock()
	t.seedRatio, t.seedTime = ratio, seedTime
	t.mu.Unlock()
	t.saveResume()
}
