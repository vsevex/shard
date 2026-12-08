// Package storage maps a torrent's pieces onto its files on disk.
package storage

import (
	"context"
	"crypto/sha1"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"shard/engine/bitfield"
	"shard/engine/metainfo"
)

type Storage struct {
	info *metainfo.Info
	dir  string

	mu    sync.Mutex
	files []*os.File
}

// New returns storage for info rooted at dir. Files are opened lazily.
func New(info *metainfo.Info, dir string) *Storage {
	return &Storage{info: info, dir: dir, files: make([]*os.File, len(info.Files))}
}

// Path is the on-disk path of file i.
func (s *Storage) Path(i int) string {
	return filepath.Join(append([]string{s.dir}, s.info.Files[i].Path...)...)
}

// Prepare creates the torrent's empty files, which hold no piece data and
// would otherwise never be written.
func (s *Storage) Prepare() error {
	for i, f := range s.info.Files {
		if f.Length != 0 || f.Padding {
			continue
		}
		p := s.Path(i)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		fh, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		fh.Close()
	}
	return nil
}

func (s *Storage) open(i int, create bool) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.files[i]; f != nil {
		return f, nil
	}
	p := s.Path(i)
	flag := os.O_RDWR
	if create {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		flag |= os.O_CREATE
	}
	f, err := os.OpenFile(p, flag, 0o644)
	if err != nil {
		return nil, err
	}
	s.files[i] = f
	return f, nil
}

// spans calls fn for each file region covering [off, off+length) of the
// torrent's data. bufStart/bufEnd index into a buffer that starts at off.
func (s *Storage) spans(off, length int64, fn func(file int, fileOff, bufStart, bufEnd int64) error) error {
	files := s.info.Files
	end := off + length
	i := sort.Search(len(files), func(i int) bool { return files[i].Offset+files[i].Length > off })
	for pos := off; i < len(files) && pos < end; i++ {
		f := files[i]
		if f.Length == 0 {
			continue
		}
		if f.Offset >= end {
			break
		}
		start := max(pos, f.Offset)
		stop := min(end, f.Offset+f.Length)
		if err := fn(i, start-f.Offset, start-off, stop-off); err != nil {
			return err
		}
		pos = stop
	}
	return nil
}

// WriteAt writes p at torrent offset off, creating files as needed.
func (s *Storage) WriteAt(p []byte, off int64) error {
	return s.spans(off, int64(len(p)), func(i int, foff, a, b int64) error {
		if s.info.Files[i].Padding {
			return nil
		}
		f, err := s.open(i, true)
		if err != nil {
			return err
		}
		_, err = f.WriteAt(p[a:b], foff)
		return err
	})
}

// ReadAt fills p from torrent offset off. Missing or short files are an error.
func (s *Storage) ReadAt(p []byte, off int64) error {
	return s.spans(off, int64(len(p)), func(i int, foff, a, b int64) error {
		if s.info.Files[i].Padding {
			clear(p[a:b])
			return nil
		}
		f, err := s.open(i, false)
		if err != nil {
			return err
		}
		n, err := f.ReadAt(p[a:b], foff)
		if int64(n) < b-a {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		return nil
	})
}

// WritePiece writes a complete piece.
func (s *Storage) WritePiece(index int, data []byte) error {
	return s.WriteAt(data, s.info.PieceOffset(index))
}

// VerifyPiece reports whether piece index is on disk with the right hash.
func (s *Storage) VerifyPiece(index int, buf []byte) bool {
	buf = buf[:s.info.PieceSize(index)]
	if err := s.ReadAt(buf, s.info.PieceOffset(index)); err != nil {
		return false
	}
	return sha1.Sum(buf) == s.info.Pieces[index]
}

// Check hashes every piece and returns the ones that are valid on disk.
// progress, if set, is called with the number of pieces checked so far.
func (s *Storage) Check(ctx context.Context, progress func(int)) (*bitfield.Bitfield, error) {
	n := s.info.NumPieces()
	have := bitfield.New(n)
	if !s.anyFileExists() {
		if progress != nil {
			progress(n)
		}
		return have, nil
	}
	buf := make([]byte, s.info.PieceLength)
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s.VerifyPiece(i, buf) {
			have.Set(i)
		}
		if progress != nil && (i%16 == 15 || i == n-1) {
			progress(i + 1)
		}
	}
	return have, nil
}

func (s *Storage) anyFileExists() bool {
	for i, f := range s.info.Files {
		if f.Length == 0 || f.Padding {
			continue
		}
		if _, err := os.Stat(s.Path(i)); err == nil {
			return true
		}
	}
	return false
}

// Sync flushes every open file to disk.
func (s *Storage) Sync() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first error
	for _, f := range s.files {
		if f != nil {
			if err := f.Sync(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// Close closes all open files.
func (s *Storage) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first error
	for i, f := range s.files {
		if f != nil {
			if err := f.Close(); err != nil && first == nil {
				first = err
			}
			s.files[i] = nil
		}
	}
	return first
}
