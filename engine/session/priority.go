package session

import (
	"errors"
	"fmt"
	"strings"

	"shard/engine/metainfo"
)

// Priority says whether and how eagerly a file is downloaded.
type Priority int8

const (
	PrioritySkip   Priority = 0
	PriorityNormal Priority = 1
	PriorityHigh   Priority = 2
)

// fileIndexes maps the visible file list (padding files left out, as in
// Files) to indexes into info.Files.
func (t *Torrent) fileIndexes() []int {
	var idx []int
	for i, f := range t.info.Files {
		if !f.Padding {
			idx = append(idx, i)
		}
	}
	return idx
}

func (t *Torrent) filePriority(infoIndex int) Priority {
	if t.filePrio == nil {
		return PriorityNormal
	}
	return t.filePrio[infoIndex]
}

// recomputePiecePrioLocked derives piece priorities from file priorities:
// a piece gets the highest priority of the files it touches, so a piece
// shared by a skipped and a wanted file is still fetched.
func (t *Torrent) recomputePiecePrioLocked() {
	t.computeFilePrioLocked()
	t.overlayStreamsLocked()
}

func (t *Torrent) computeFilePrioLocked() {
	t.piecePrio = nil
	if t.info == nil || t.filePrio == nil {
		return
	}
	allNormal := true
	for i, f := range t.info.Files {
		if !f.Padding && t.filePrio[i] != PriorityNormal {
			allNormal = false
		}
	}
	if allNormal {
		return
	}
	pp := make([]int8, t.info.NumPieces())
	pl := t.info.PieceLength
	for i, f := range t.info.Files {
		if f.Padding || f.Length == 0 {
			continue
		}
		first, last := int(f.Offset/pl), int((f.Offset+f.Length-1)/pl)
		for p := first; p <= last; p++ {
			pp[p] = max(pp[p], int8(t.filePrio[i]))
		}
	}
	t.piecePrio = pp
}

func (t *Torrent) wantedPiece(i int) bool { return t.piecePrio == nil || t.piecePrio[i] > 0 }

// completeLocked reports whether every wanted piece is verified.
func (t *Torrent) completeLocked() bool {
	if t.piecePrio == nil {
		return t.have.All()
	}
	for i, p := range t.piecePrio {
		if p > 0 && !t.have.Has(i) {
			return false
		}
	}
	return true
}

// leftLocked is how many wanted bytes are still missing.
func (t *Torrent) leftLocked() int64 {
	var n int64
	for i := 0; i < t.info.NumPieces(); i++ {
		if t.wantedPiece(i) && !t.have.Has(i) {
			n += t.info.PieceSize(i)
		}
	}
	return n
}

// VisibleFiles lists a torrent's files as Files does (padding left out),
// for showing a .torrent before it is added.
func VisibleFiles(info *metainfo.Info) []FileInfo {
	var out []FileInfo
	for _, f := range info.Files {
		if !f.Padding {
			out = append(out, FileInfo{Path: strings.Join(f.Path, "/"), Length: f.Length, Priority: PriorityNormal})
		}
	}
	return out
}

// setVisiblePrioritiesLocked sets every file's priority from a list indexed
// like Files. Called with t.mu held (or before the torrent is shared).
func (t *Torrent) setVisiblePrioritiesLocked(prios []Priority) error {
	idx := t.fileIndexes()
	if len(prios) != len(idx) {
		return fmt.Errorf("session: %d file priorities for %d files", len(prios), len(idx))
	}
	fp := make([]Priority, len(t.info.Files))
	for i := range fp {
		fp[i] = PriorityNormal
	}
	for i, p := range prios {
		if p < PrioritySkip || p > PriorityHigh {
			return fmt.Errorf("invalid priority %d", p)
		}
		fp[idx[i]] = p
	}
	t.filePrio = fp
	t.recomputePiecePrioLocked()
	return nil
}

// ConfirmFiles answers a magnet's file selection (see AddOptions.SelectFiles):
// it sets every file's priority, by index in Files, and starts the torrent
// unless start is false.
//
// Before the metadata has arrived, prios must be nil: the choice is then
// "everything", and the torrent downloads (or, without start, stays paused)
// as soon as its file list arrives.
func (t *Torrent) ConfirmFiles(prios []Priority, start bool) error {
	t.mu.Lock()
	if t.info == nil {
		if prios != nil {
			t.mu.Unlock()
			return errors.New("file list not known yet: metadata has not arrived")
		}
		t.selectFiles = false
		t.paused = !start
		idle := !t.active
		t.mu.Unlock()
		if start && idle {
			t.Start() // saves resume data
		} else {
			t.saveResume()
		}
		return nil
	}
	if err := t.setVisiblePrioritiesLocked(prios); err != nil {
		t.mu.Unlock()
		return err
	}
	t.selectFiles = false
	t.applyPrioritiesLocked()
	if !start {
		t.paused = true
	}
	t.mu.Unlock()
	if start {
		t.Start() // saves resume data
	} else {
		t.saveResume()
	}
	return nil
}

// SetFilePriority sets the priority of files, by their index in Files.
// Skipped files are not downloaded, though pieces they share with wanted
// files are, so a skipped file may still get some data written into it.
func (t *Torrent) SetFilePriority(files []int, p Priority) error {
	if p < PrioritySkip || p > PriorityHigh {
		return fmt.Errorf("invalid priority %d", p)
	}
	t.mu.Lock()
	if t.info == nil {
		t.mu.Unlock()
		return errors.New("file list not known yet: metadata has not arrived")
	}
	idx := t.fileIndexes()
	if t.filePrio == nil {
		t.filePrio = make([]Priority, len(t.info.Files))
		for i := range t.filePrio {
			t.filePrio[i] = PriorityNormal
		}
	}
	for _, f := range files {
		if f < 0 || f >= len(idx) {
			t.mu.Unlock()
			return fmt.Errorf("no file %d", f)
		}
		t.filePrio[idx[f]] = p
	}
	t.recomputePiecePrioLocked()
	save := t.applyPrioritiesLocked()
	t.mu.Unlock()
	if save {
		t.saveResume()
	}
	return nil
}

// applyPrioritiesLocked pushes new piece priorities into a running
// torrent and moves it between downloading and seeding as needed.
func (t *Torrent) applyPrioritiesLocked() bool {
	if t.picker == nil || !t.active {
		return true
	}
	t.picker.SetPriorities(t.piecePrio)
	switch complete := t.completeLocked(); {
	case t.state == StateSeeding && !complete:
		t.state = StateDownloading
		t.log.Info("more files wanted; downloading again")
	case t.state == StateDownloading && complete:
		t.state = StateSeeding
		t.markCompleteLocked()
		t.log.Info("all wanted files complete")
	}
	for _, q := range t.peers {
		t.updateInterest(q)
		t.requestMore(q)
	}
	return true
}

// wantedBytesLocked sums the sizes and verified bytes of files not skipped.
func (t *Torrent) wantedBytesLocked() (length, completed int64) {
	pl := t.info.PieceLength
	for i, f := range t.info.Files {
		if f.Padding || t.filePriority(i) == PrioritySkip {
			continue
		}
		length += f.Length
		if f.Length == 0 {
			continue
		}
		for p := int(f.Offset / pl); p <= int((f.Offset+f.Length-1)/pl); p++ {
			if t.have.Has(p) {
				start, end := t.info.PieceOffset(p), t.info.PieceOffset(p)+t.info.PieceSize(p)
				completed += min(end, f.Offset+f.Length) - max(start, f.Offset)
			}
		}
	}
	return length, completed
}
