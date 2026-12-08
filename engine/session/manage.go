package session

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"sort"

	"shard/engine/ipfilter"
)

// ---- categories ----

// Category returns the torrent's category ("" for none).
func (t *Torrent) Category() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.category
}

// SetCategory files the torrent under a category ("" for none).
func (t *Torrent) SetCategory(name string) {
	t.mu.Lock()
	t.category = name
	t.mu.Unlock()
	t.saveResume()
}

// ---- moving data ----

// SaveDir is the folder the torrent's files are kept in.
func (t *Torrent) SaveDir() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dir
}

// Move moves the torrent's files to dir, which becomes its save folder. A
// running torrent is stopped for the move and started again afterwards; the
// data is not rechecked, as moved files keep their size and time stamp.
func (t *Torrent) Move(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	t.opMu.Lock()
	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		t.opMu.Unlock()
		return errors.New("torrent removed")
	}
	if filepath.Clean(t.dir) == filepath.Clean(dir) {
		t.mu.Unlock()
		t.opMu.Unlock()
		return nil
	}
	if t.info == nil {
		// No metadata yet, so no files: just point the torrent elsewhere
		// without interrupting its metadata fetch.
		t.dir = dir
		t.mu.Unlock()
		t.opMu.Unlock()
		t.saveResume()
		return nil
	}
	wasRunning := t.active && t.state != StateError
	t.mu.Unlock()
	if wasRunning {
		t.stopRun(StatePaused)
	}

	t.mu.Lock()
	old := t.dir
	var moves [][2]string
	if t.info != nil {
		for _, f := range t.info.Files {
			if f.Padding {
				continue
			}
			rel := filepath.Join(f.Path...)
			moves = append(moves, [2]string{filepath.Join(old, rel), filepath.Join(dir, rel)})
		}
	}
	t.mu.Unlock()

	var moved [][2]string
	for _, m := range moves {
		if _, err := os.Stat(m[0]); errors.Is(err, os.ErrNotExist) {
			continue // never written (e.g. a skipped file)
		}
		if err := moveFile(m[0], m[1]); err != nil {
			for _, back := range moved { // put back what was already moved
				_ = moveFile(back[1], back[0])
			}
			t.opMu.Unlock()
			if wasRunning {
				t.Start()
			}
			return fmt.Errorf("move %s: %w", filepath.Base(m[0]), err)
		}
		moved = append(moved, m)
	}
	removeEmptyDirs(old, moves)

	t.mu.Lock()
	t.dir = dir
	t.mu.Unlock()
	t.saveResume()
	t.opMu.Unlock()
	if wasRunning {
		t.Start()
	}
	return nil
}

func moveFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	// Another drive: copy, keep the time stamp, then delete the original.
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(to)
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(to)
		return err
	}
	_ = os.Chtimes(to, st.ModTime(), st.ModTime())
	src.Close()
	return os.Remove(from)
}

// removeEmptyDirs deletes folders left empty under root, deepest first.
func removeEmptyDirs(root string, moves [][2]string) {
	dirs := map[string]bool{}
	for _, m := range moves {
		for d := filepath.Dir(m[0]); len(d) > len(root); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	for _, d := range list {
		_ = os.Remove(d) // fails harmlessly if not empty
	}
}

// ---- IP blocklist ----

// SetIPFilter replaces the blocklist (nil blocks nothing) and drops
// connected and known peers it blocks. It returns how many were dropped.
func (c *Client) SetIPFilter(f *ipfilter.Filter) int {
	c.ipFilter.Store(f)
	n := 0
	for _, t := range c.Torrents() {
		n += t.dropBlocked(f)
	}
	return n
}

// Blocked counts connection attempts refused by the blocklist.
func (c *Client) Blocked() int64 { return c.blocked.Load() }

func (c *Client) isBlocked(a netip.Addr) bool {
	if c.ipFilter.Load().Blocked(a) {
		c.blocked.Add(1)
		return true
	}
	return false
}

func (t *Torrent) dropBlocked(f *ipfilter.Filter) int {
	if f == nil {
		return 0
	}
	t.mu.Lock()
	var drop []*peer
	for a, p := range t.peers {
		if f.Blocked(a.Addr()) {
			drop = append(drop, p)
		}
	}
	for a := range t.known {
		if f.Blocked(a.Addr()) {
			delete(t.known, a)
		}
	}
	t.mu.Unlock()
	for _, p := range drop {
		t.dropPeer(p, errBlocked)
	}
	return len(drop)
}

var errBlocked = errors.New("blocked by the IP filter")
