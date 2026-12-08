package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"

	"shard/engine/magnet"
	"shard/engine/metainfo"
	"shard/engine/session"
)

// Preview describes a torrent before it is added, for the add dialog.
type Preview struct {
	Source  string    `json:"source"`
	Magnet  bool      `json:"magnet"`
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Files   []FileRow `json:"files"` // empty for a magnet: they arrive with the metadata
	Comment string    `json:"comment"`
	Exists  bool      `json:"exists"` // already in the list
	Dir     string    `json:"dir"`    // default save folder
	Start   bool      `json:"start"`  // default for "start downloading"
}

// Inspect reads a .torrent file (path or URL) or magnet link without adding it.
func (a *App) Inspect(src string) (Preview, error) {
	src = strings.TrimSpace(src)
	a.mu.Lock()
	p := Preview{Source: src, Dir: a.settings.DownloadDir, Start: !a.settings.StartPaused}
	a.mu.Unlock()
	var ih [20]byte
	if isMagnet(src) {
		m, err := magnet.Parse(src)
		if err != nil {
			return p, err
		}
		ih, p.Magnet, p.Name = m.InfoHash, true, m.Name
		if p.Name == "" {
			p.Name = hex.EncodeToString(ih[:])
		}
	} else {
		var mi *metainfo.MetaInfo
		var err error
		if isURL(src) {
			var data []byte
			if data, err = a.download(src, 16<<20); err == nil {
				mi, err = metainfo.Parse(data)
			}
		} else {
			mi, err = metainfo.Load(src)
		}
		if err != nil {
			return p, fmt.Errorf("%s: %w", filepath.Base(src), err)
		}
		ih, p.Name, p.Size, p.Comment = mi.InfoHash, mi.Info.Name, mi.Info.TotalLength, mi.Comment
		for _, f := range session.VisibleFiles(&mi.Info) {
			p.Files = append(p.Files, FileRow{Path: f.Path, Size: f.Length, Priority: int(f.Priority)})
		}
	}
	p.ID = hex.EncodeToString(ih[:])
	p.Exists = a.client.Torrent(ih) != nil
	return p, nil
}

// AddRequest is what the add dialog submits.
type AddRequest struct {
	Source string `json:"source"`
	Dir    string `json:"dir"`
	Files  []int  `json:"files"` // priority per file (0 skip, 1 normal, 2 high); nil = all
	Start  bool   `json:"start"`
	// SelectFiles asks to choose a magnet's files once its metadata arrives.
	SelectFiles bool   `json:"selectFiles"`
	Category    string `json:"category"`
}

// AddResult names the torrent Add added.
type AddResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Add adds a torrent as chosen in the add dialog.
func (a *App) Add(req AddRequest) (AddResult, error) {
	opts := a.addOptions()
	if req.Dir != "" {
		opts.Dir = req.Dir
	}
	opts.Paused = !req.Start
	if req.Files != nil {
		opts.Files = make([]session.Priority, len(req.Files))
		for i, p := range req.Files {
			opts.Files[i] = session.Priority(p)
		}
	}
	opts.SelectFiles = req.SelectFiles
	opts.Category = req.Category
	t, err := a.addTorrent(req.Source, opts)
	if err != nil {
		return AddResult{}, err
	}
	return AddResult{ID: t.InfoHashHex(), Name: t.Name()}, nil
}

// ConfirmFiles answers a magnet's file choice: its folder, category and
// files. files is nil while the file list hasn't arrived (download all).
func (a *App) ConfirmFiles(id string, files []int, start bool, dir, category string) error {
	t, err := a.torrent(id)
	if err != nil {
		return err
	}
	if dir != "" {
		if err := t.Move(dir); err != nil {
			return err
		}
	}
	t.SetCategory(category)
	var prios []session.Priority
	if files != nil {
		prios = make([]session.Priority, len(files))
		for i, p := range files {
			prios[i] = session.Priority(p)
		}
	}
	if err := t.ConfirmFiles(prios, start); err != nil {
		return err
	}
	go a.emitTick()
	return nil
}

// PickTorrentFiles shows the open dialog and returns the chosen paths.
func (a *App) PickTorrentFiles() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Add torrents",
		Filters: []runtime.FileFilter{{DisplayName: "Torrent files (*.torrent)", Pattern: "*.torrent"}},
	})
}

// FreeSpace is the free space available to the user on dir's drive, or -1.
func (a *App) FreeSpace(dir string) int64 {
	dir = filepath.Clean(dir)
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return -1
		}
		dir = parent
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return -1
	}
	return int64(free)
}

func isMagnet(src string) bool { return strings.HasPrefix(strings.ToLower(src), "magnet:") }

// requestAdd handles a torrent from outside the window (command line, a
// second launch, the watch folder): with file choice on it goes to the add
// dialog, otherwise it is added straight away.
func (a *App) requestAdd(src string) {
	a.mu.Lock()
	ask := a.settings.AskFiles
	a.mu.Unlock()
	if ask && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "add-request", src)
		return
	}
	a.addAndReport(src)
}

var errDuplicate = errors.New("already in the list")
