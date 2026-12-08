package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"shard/engine/magnet"
	"shard/engine/metainfo"
	"shard/engine/session"
)

// App is bound to the frontend: its exported methods become JS functions.
type App struct {
	ctx    context.Context
	client *session.Client

	mu       sync.Mutex
	settings Settings
	hist     map[string]*ring // per torrent, by hex info hash
	global   ring
	finished map[string]bool // torrents already complete, to notify once

	quitting atomic.Bool
	args     []string // sources from the command line, added at startup

	startupErr error // shown once the window is up
}

func newApp(c *session.Client, s Settings, args []string) *App {
	return &App{client: c, settings: s, hist: map[string]*ring{}, finished: map[string]bool{}, args: args}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	for _, t := range a.client.Torrents() {
		if !t.Stats().CompletedAt.IsZero() {
			a.finished[t.InfoHashHex()] = true
		}
	}
	go a.tickLoop()
	go runTray(a)
}

func (a *App) domReady(ctx context.Context) {
	if a.startupErr != nil {
		a.notify("error", a.startupErr.Error())
		a.startupErr = nil
	}
	for _, s := range a.args {
		a.requestAdd(s)
	}
	a.args = nil
}

// beforeClose hides to the tray instead of quitting, unless asked to quit.
func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	toTray := a.settings.CloseToTray
	a.mu.Unlock()
	if toTray && !a.quitting.Load() {
		runtime.WindowHide(ctx)
		return true
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	quitTray()
	a.client.Close()
}

// secondInstance receives the arguments of a second launch (e.g. a
// double-clicked .torrent) and brings the window forward.
func (a *App) secondInstance(data options.SecondInstanceData) {
	a.Show()
	args, _ := splitFlags(data.Args)
	for _, s := range args {
		a.requestAdd(s)
	}
}

// ---- events ----

// Row is one line of the torrent list.
type Row struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	State       string  `json:"state"`
	Err         string  `json:"err,omitempty"`
	Size        int64   `json:"size"` // of the files not skipped
	Done        int64   `json:"done"`
	Total       int64   `json:"total"`    // whole torrent
	Progress    float64 `json:"progress"` // 0–1; check progress while checking
	Down        float64 `json:"down"`
	Up          float64 `json:"up"`
	ETA         int64   `json:"eta"` // seconds, -1 unknown
	Peers       int     `json:"peers"`
	KnownPeers  int     `json:"knownPeers"`
	Downloaded  int64   `json:"downloaded"`
	Uploaded    int64   `json:"uploaded"`
	Ratio       float64 `json:"ratio"`
	AddedAt     int64   `json:"addedAt"` // unix ms
	CompletedAt int64   `json:"completedAt"`
	SaveDir     string  `json:"saveDir"`
	Finished    bool    `json:"finished"`
	HasMeta     bool    `json:"hasMeta"`
	NeedsFiles  bool    `json:"needsFiles"` // magnet waiting for the file choice
}

// Tick is pushed to the frontend once a second.
type Tick struct {
	Torrents  []Row   `json:"torrents"`
	Down      float64 `json:"down"`
	Up        float64 `json:"up"`
	DHTNodes  int     `json:"dhtNodes"`
	Port      uint16  `json:"port"`
	History   Series  `json:"history"`
	DownLimit int64   `json:"downLimit"` // bytes/s, 0 = none
	UpLimit   int64   `json:"upLimit"`
	NAT       *NAT    `json:"nat"` // nil when port forwarding is off
}

// NAT is the router port-forwarding state.
type NAT struct {
	Method       string `json:"method"` // "" while not forwarded
	ExternalIP   string `json:"externalIP"`
	ExternalPort uint16 `json:"externalPort"`
	Err          string `json:"err"`
}

func unixMs(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func rowOf(s session.Stats) Row {
	r := Row{
		ID: hex.EncodeToString(s.InfoHash[:]), Name: s.Name, State: s.State.String(),
		Size: s.WantedLength, Done: s.WantedCompleted, Total: s.TotalLength, Down: s.DownloadRate, Up: s.UploadRate, ETA: -1,
		Peers: s.Peers, KnownPeers: s.KnownPeers, Downloaded: s.Downloaded, Uploaded: s.Uploaded,
		Ratio: s.Ratio, AddedAt: unixMs(s.AddedAt), CompletedAt: unixMs(s.CompletedAt),
		SaveDir: s.SaveDir, Finished: s.Finished, HasMeta: s.HasMetadata, NeedsFiles: s.NeedsFiles,
	}
	if s.Err != nil {
		r.Err = s.Err.Error()
	}
	if s.State == session.StateChecking && s.PiecesTotal > 0 {
		r.Progress = float64(s.PiecesChecked) / float64(s.PiecesTotal)
	} else if s.WantedLength > 0 {
		r.Progress = float64(s.WantedCompleted) / float64(s.WantedLength)
	} else if s.HasMetadata {
		r.Progress = 1 // every file skipped
	}
	if s.State == session.StateDownloading && s.DownloadRate > 1 {
		r.ETA = int64(float64(s.WantedLength-s.WantedCompleted) / s.DownloadRate)
	}
	return r
}

func (a *App) tickLoop() {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for range tk.C {
		if a.quitting.Load() {
			return
		}
		a.emitTick()
	}
}

func (a *App) snapshot() Tick {
	ts := a.client.Torrents()
	tick := Tick{Torrents: make([]Row, 0, len(ts)), Port: a.client.Port()}
	var done []string
	a.mu.Lock()
	seen := map[string]bool{}
	for _, t := range ts {
		r := rowOf(t.Stats())
		tick.Torrents = append(tick.Torrents, r)
		tick.Down += r.Down
		tick.Up += r.Up
		seen[r.ID] = true
		h := a.hist[r.ID]
		if h == nil {
			h = &ring{}
			a.hist[r.ID] = h
		}
		h.push(r.Down, r.Up)
		if r.CompletedAt != 0 && !a.finished[r.ID] {
			a.finished[r.ID] = true
			done = append(done, r.Name)
		}
	}
	for id := range a.hist {
		if !seen[id] {
			delete(a.hist, id)
		}
	}
	a.global.push(tick.Down, tick.Up)
	tick.History = a.global.series()
	a.mu.Unlock()
	if d := a.client.DHT(); d != nil {
		tick.DHTNodes = d.Size()
	}
	tick.DownLimit, tick.UpLimit = a.client.RateLimits()
	if st, ok := a.client.PortMapStatus(); ok {
		tick.NAT = &NAT{Method: st.Method, ExternalPort: st.ExternalPort, Err: st.Err}
		if st.ExternalIP.IsValid() {
			tick.NAT.ExternalIP = st.ExternalIP.String()
		}
	}
	for _, name := range done {
		a.notify("done", "Finished: "+name)
	}
	return tick
}

func (a *App) emitTick() {
	tick := a.snapshot()
	runtime.EventsEmit(a.ctx, "tick", tick)
	setTrayTooltip(fmt.Sprintf("shard — ↓ %s  ↑ %s", rate(tick.Down), rate(tick.Up)))
}

func rate(b float64) string {
	switch {
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB/s", b/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB/s", b/(1<<10))
	}
	return fmt.Sprintf("%.0f B/s", b)
}

// notify shows a toast in the window. kind is "info", "done" or "error".
func (a *App) notify(kind, text string) {
	runtime.EventsEmit(a.ctx, "notify", map[string]string{"kind": kind, "text": text})
}

// ---- adding ----

func (a *App) addOptions() session.AddOptions {
	a.mu.Lock()
	defer a.mu.Unlock()
	return session.AddOptions{Dir: a.settings.DownloadDir, Paused: a.settings.StartPaused}
}

// addSource adds a magnet URI or a .torrent file path with the default options.
func (a *App) addSource(src string) (string, error) { return a.addWith(src, a.addOptions()) }

func (a *App) addWith(src string, opts session.AddOptions) (string, error) {
	src = strings.TrimSpace(src)
	var t *session.Torrent
	var err error
	if isMagnet(src) {
		var m *magnet.Magnet
		if m, err = magnet.Parse(src); err != nil {
			return "", err
		}
		t, err = a.client.AddMagnet(m, opts)
	} else {
		var mi *metainfo.MetaInfo
		if mi, err = metainfo.Load(src); err != nil {
			return "", fmt.Errorf("%s: %w", filepath.Base(src), err)
		}
		t, err = a.client.AddTorrent(mi, opts)
	}
	if errors.Is(err, session.ErrDuplicate) {
		return "", errDuplicate
	}
	if err != nil {
		return "", err
	}
	go a.emitTick()
	return t.Name(), nil
}

func (a *App) addAndReport(src string) {
	if name, err := a.addSource(src); err != nil {
		a.notify("error", err.Error())
	} else {
		a.notify("info", "Added: "+name)
	}
}

// ---- actions ----

func (a *App) torrent(id string) (*session.Torrent, error) {
	var ih [20]byte
	if b, err := hex.DecodeString(id); err != nil || len(b) != 20 {
		return nil, fmt.Errorf("bad id %q", id)
	} else {
		copy(ih[:], b)
	}
	t := a.client.Torrent(ih)
	if t == nil {
		return nil, errors.New("torrent not found")
	}
	return t, nil
}

func (a *App) each(ids []string, f func(*session.Torrent)) {
	for _, id := range ids {
		if t, err := a.torrent(id); err == nil {
			f(t)
		}
	}
	go a.emitTick()
}

func (a *App) Pause(ids []string)   { a.each(ids, (*session.Torrent).Pause) }
func (a *App) Resume(ids []string)  { a.each(ids, (*session.Torrent).Start) }
func (a *App) Recheck(ids []string) { a.each(ids, (*session.Torrent).Recheck) }

// Remove removes torrents, and their downloaded files if deleteData.
func (a *App) Remove(ids []string, deleteData bool) error {
	var errs []error
	a.each(ids, func(t *session.Torrent) {
		if err := a.client.RemoveTorrent(t, deleteData); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Name(), err))
		}
	})
	return errors.Join(errs...)
}

// PauseAll and ResumeAll are used by the tray menu.
func (a *App) PauseAll() {
	for _, t := range a.client.Torrents() {
		t.Pause()
	}
}

func (a *App) ResumeAll() {
	for _, t := range a.client.Torrents() {
		if s := t.Stats(); s.State == session.StatePaused && !s.Finished {
			t.Start()
		}
	}
}

// OpenFolder shows the torrent's files in Explorer.
func (a *App) OpenFolder(id string) error {
	t, err := a.torrent(id)
	if err != nil {
		return err
	}
	s := t.Stats()
	p := filepath.Join(s.SaveDir, s.Name)
	if _, err := os.Stat(p); err == nil {
		return exec.Command("explorer", "/select,", p).Start()
	}
	return exec.Command("explorer", s.SaveDir).Start()
}

// SetFilePriority sets files (indexes into the Files tab) to 0 skip, 1 normal or 2 high.
func (a *App) SetFilePriority(id string, files []int, priority int) error {
	t, err := a.torrent(id)
	if err != nil {
		return err
	}
	return t.SetFilePriority(files, session.Priority(priority))
}

// Magnet returns a magnet link for the torrent.
func (a *App) Magnet(id string) (string, error) {
	t, err := a.torrent(id)
	if err != nil {
		return "", err
	}
	return t.Magnet(), nil
}

// ---- details ----

type FileRow struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Completed int64  `json:"completed"`
	Priority  int    `json:"priority"` // 0 skip, 1 normal, 2 high
}

type PeerRow struct {
	Addr       string  `json:"addr"`
	Client     string  `json:"client"`
	Progress   float64 `json:"progress"`
	Down       float64 `json:"down"`
	Up         float64 `json:"up"`
	Downloaded int64   `json:"downloaded"`
	Uploaded   int64   `json:"uploaded"`
	Flags      string  `json:"flags"`
}

type TrackerRow struct {
	URL      string `json:"url"`
	Err      string `json:"err,omitempty"`
	Peers    int    `json:"peers"`
	Seeders  int    `json:"seeders"`
	Leechers int    `json:"leechers"`
	Next     int64  `json:"next"` // unix ms, 0 = not scheduled
}

// Info is the static part of the details drawer.
type Info struct {
	InfoHash     string `json:"infoHash"`
	PieceLength  int64  `json:"pieceLength"`
	Pieces       int    `json:"pieces"`
	Private      bool   `json:"private"`
	Comment      string `json:"comment"`
	CreatedBy    string `json:"createdBy"`
	CreationDate int64  `json:"creationDate"` // unix ms
	HashFailures int    `json:"hashFailures"`
	SeedingTime  int64  `json:"seedingTime"` // seconds
}

type Details struct {
	Row      Row          `json:"row"`
	Info     Info         `json:"info"`
	Files    []FileRow    `json:"files"`
	Peers    []PeerRow    `json:"peers"`
	Trackers []TrackerRow `json:"trackers"`
	Pieces   []int        `json:"pieces"` // see session.PieceMap
	History  Series       `json:"history"`
}

// Details returns everything the details drawer shows for one torrent.
// pieceCells is the width of the piece map.
func (a *App) Details(id string, pieceCells int) (*Details, error) {
	t, err := a.torrent(id)
	if err != nil {
		return nil, err
	}
	s := t.Stats()
	d := &Details{Row: rowOf(s), Files: []FileRow{}, Peers: []PeerRow{}, Trackers: []TrackerRow{}, Pieces: []int{}}
	d.Info = Info{InfoHash: d.Row.ID, Pieces: s.PiecesTotal, HashFailures: s.HashFailures, SeedingTime: int64(s.SeedingTime.Seconds())}
	if mi := t.MetaInfo(); mi != nil {
		d.Info.PieceLength = mi.Info.PieceLength
		d.Info.Private = mi.Info.Private
		d.Info.Comment = mi.Comment
		d.Info.CreatedBy = mi.CreatedBy
		d.Info.CreationDate = unixMs(mi.CreationDate)
	}
	for _, f := range t.Files() {
		d.Files = append(d.Files, FileRow{Path: f.Path, Size: f.Length, Completed: f.Completed, Priority: int(f.Priority)})
	}
	for _, p := range t.Peers() {
		d.Peers = append(d.Peers, PeerRow{Addr: p.Addr, Client: p.Client, Progress: p.Progress, Down: p.DownRate,
			Up: p.UpRate, Downloaded: p.Downloaded, Uploaded: p.Uploaded, Flags: p.Flags})
	}
	for _, tr := range t.Trackers() {
		d.Trackers = append(d.Trackers, TrackerRow{URL: tr.URL, Err: tr.Err, Peers: tr.Peers, Seeders: tr.Seeders,
			Leechers: tr.Leechers, Next: unixMs(tr.Next)})
	}
	for _, c := range t.PieceMap(pieceCells) {
		d.Pieces = append(d.Pieces, int(c))
	}
	a.mu.Lock()
	if h := a.hist[id]; h != nil {
		d.History = h.series()
	} else {
		d.History = Series{Down: []float64{}, Up: []float64{}}
	}
	a.mu.Unlock()
	return d, nil
}

// ---- settings & window ----

func (a *App) GetSettings() Settings {
	a.mu.Lock()
	s := a.settings
	a.mu.Unlock()
	s.RunOnStartup = autostartEnabled()
	return s
}

// SaveSettings stores and applies settings. It reports whether a restart is
// needed for some of them (port, DHT).
func (a *App) SaveSettings(s Settings) (bool, error) {
	if s.DownloadDir == "" {
		return false, errors.New("choose a download folder")
	}
	if s.ListenPort < 0 || s.ListenPort > 65535 {
		return false, errors.New("port must be 0–65535")
	}
	if s.DownloadLimit < 0 || s.UploadLimit < 0 {
		return false, errors.New("speed limits can't be negative")
	}
	switch s.Encryption {
	case "prefer", "require", "off":
	default:
		s.Encryption = "prefer"
	}
	if s.RunOnStartup != autostartEnabled() {
		if err := setAutostart(s.RunOnStartup); err != nil {
			return false, fmt.Errorf("couldn't change run on startup: %w", err)
		}
	}
	if err := saveSettings(s); err != nil {
		return false, err
	}
	a.mu.Lock()
	old := a.settings
	a.settings = s
	a.mu.Unlock()
	a.client.SetSeedLimits(s.SeedRatio, time.Duration(s.SeedMinutes)*time.Minute)
	a.client.SetRateLimits(kib(s.DownloadLimit), kib(s.UploadLimit))
	a.client.SetEncryption(s.encryption())
	return old.ListenPort != s.ListenPort || old.DHT != s.DHT || old.PortMapping != s.PortMapping || old.LSD != s.LSD, nil
}

// DefaultHandlerStatus says whether magnet links and .torrent files open in shard.
func (a *App) DefaultHandlerStatus() HandlerStatus {
	exe, err := exePath()
	if err != nil {
		return HandlerStatus{}
	}
	return handlerStatus(exe)
}

// MakeDefaultHandler registers shard for magnet links and .torrent files. If
// Windows keeps another app the user picked earlier, it opens Default apps so
// the user can switch; the returned status is what Windows does right now.
func (a *App) MakeDefaultHandler() (HandlerStatus, error) {
	exe, err := exePath()
	if err != nil {
		return HandlerStatus{}, err
	}
	if err := registerHandlers(handlerPaths, exe); err != nil {
		return HandlerStatus{}, fmt.Errorf("couldn't register shard: %w", err)
	}
	st := handlerStatus(exe)
	if !st.Magnet || !st.Torrent {
		if err := openDefaultApps(); err != nil {
			return st, fmt.Errorf("couldn't open Default apps: %w", err)
		}
	}
	return st, nil
}

// PickDirectory shows a folder dialog; "" if cancelled.
func (a *App) PickDirectory(start string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Download folder", DefaultDirectory: start})
}

func (a *App) Show() {
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}

// Quit exits for real (closing the window only hides it).
func (a *App) Quit() {
	a.quitting.Store(true)
	runtime.Quit(a.ctx)
}
