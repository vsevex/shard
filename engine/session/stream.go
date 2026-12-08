package session

import (
	"errors"
	"io"
	"time"

	"shard/engine/picker"
	"shard/engine/storage"
)

// streamWindow is the run of pieces a reader wants next.
type streamWindow struct{ first, last int }

// streamAhead is how far past the read position pieces are fetched first.
const streamAhead = 16 << 20

// FileReader reads one file of a torrent while it downloads: a read of
// missing data makes those pieces urgent and waits for them. It is safe to
// use from one goroutine; Close may be called from another.
type FileReader struct {
	t      *Torrent
	store  *storage.Storage
	base   int64 // file offset in the torrent
	size   int64
	off    int64
	closed chan struct{}
}

// ErrReaderClosed is returned by a FileReader after Close.
var ErrReaderClosed = errors.New("session: reader closed")

// OpenFile opens file i (an index into Files) for streaming. A paused
// torrent is started; a skipped file is still fetched while it is read.
func (t *Torrent) OpenFile(i int) (*FileReader, error) {
	t.mu.Lock()
	if t.info == nil {
		t.mu.Unlock()
		return nil, errors.New("file list not known yet: metadata has not arrived")
	}
	idx := t.fileIndexes()
	if i < 0 || i >= len(idx) {
		t.mu.Unlock()
		return nil, errors.New("no such file")
	}
	f := t.info.Files[idx[i]]
	r := &FileReader{t: t, store: storage.New(t.info, t.dir), base: f.Offset, size: f.Length, closed: make(chan struct{})}
	t.streams[r] = streamWindow{-1, -1}
	stopped := !t.active || t.state == StateError
	t.mu.Unlock()
	if stopped {
		t.Start()
	}
	return r, nil
}

// Size is the file's length.
func (r *FileReader) Size() int64 { return r.size }

func (r *FileReader) Read(p []byte) (int, error) {
	select {
	case <-r.closed:
		return 0, ErrReaderClosed
	default:
	}
	if r.off >= r.size {
		return 0, io.EOF
	}
	t := r.t
	abs := r.base + r.off
	pl := t.info.PieceLength
	piece := int(abs / pl)
	if err := r.waitFor(piece, abs); err != nil {
		return 0, err
	}
	n := int64(len(p))
	n = min(n, (int64(piece)+1)*pl-abs, r.size-r.off)
	if err := r.store.ReadAt(p[:n], abs); err != nil {
		return 0, err
	}
	r.off += n
	return int(n), nil
}

// waitFor marks the pieces from piece on as urgent and blocks until piece
// is verified.
func (r *FileReader) waitFor(piece int, abs int64) error {
	t := r.t
	last := int(min(abs+streamAhead, r.base+r.size-1) / t.info.PieceLength)
	for {
		t.mu.Lock()
		if t.removed {
			t.mu.Unlock()
			return errors.New("torrent removed")
		}
		if w, ok := t.streams[r]; ok && w != (streamWindow{piece, last}) {
			t.streams[r] = streamWindow{piece, last}
			t.recomputePiecePrioLocked()
			t.applyPrioritiesLocked()
		}
		if t.have.Has(piece) {
			t.mu.Unlock()
			return nil
		}
		sig := t.pieceSig
		t.mu.Unlock()
		select {
		case <-sig:
		case <-r.closed:
			return ErrReaderClosed
		case <-time.After(2 * time.Second): // re-check: the torrent may have restarted
		}
	}
}

func (r *FileReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += r.off
	case io.SeekEnd:
		offset += r.size
	default:
		return 0, errors.New("bad whence")
	}
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	r.off = offset
	return offset, nil
}

// Close stops the reader and drops its urgent pieces.
func (r *FileReader) Close() error {
	t := r.t
	t.mu.Lock()
	if _, ok := t.streams[r]; !ok {
		t.mu.Unlock()
		return nil
	}
	delete(t.streams, r)
	close(r.closed)
	t.recomputePiecePrioLocked()
	t.applyPrioritiesLocked()
	t.mu.Unlock()
	return r.store.Close()
}

// overlayStreamsLocked raises the pieces open readers wait for to the
// urgent class.
func (t *Torrent) overlayStreamsLocked() {
	if t.info == nil {
		return
	}
	any := false
	for _, w := range t.streams {
		if w.first >= 0 {
			any = true
		}
	}
	if !any {
		return
	}
	if t.piecePrio == nil {
		t.piecePrio = make([]int8, t.info.NumPieces())
		for i := range t.piecePrio {
			t.piecePrio[i] = int8(PriorityNormal)
		}
	}
	for _, w := range t.streams {
		for p := max(w.first, 0); p <= w.last && p < len(t.piecePrio); p++ {
			if !t.have.Has(p) {
				t.piecePrio[p] = picker.Urgent
			}
		}
	}
}

// signalPiecesLocked wakes readers waiting for a piece.
func (t *Torrent) signalPiecesLocked() {
	close(t.pieceSig)
	t.pieceSig = make(chan struct{})
}
