package metainfo

import (
	"crypto/sha1"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"shard/engine/bencode"
)

// Create builds a torrent from the file or directory at path. A
// pieceLength of 0 picks one automatically. It returns the parsed torrent
// and its encoded .torrent bytes.
func Create(path string, pieceLength int64, trackers []string) (*MetaInfo, []byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	type entry struct {
		abs  string
		rel  []string
		size int64
	}
	var entries []entry
	var total int64
	if st.IsDir() {
		err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(path, p)
			if err != nil {
				return err
			}
			entries = append(entries, entry{p, strings.Split(filepath.ToSlash(rel), "/"), fi.Size()})
			total += fi.Size()
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	} else {
		entries = []entry{{abs: path, size: st.Size()}}
		total = st.Size()
	}
	if total == 0 {
		return nil, nil, errors.New("metainfo: nothing to share (no data)")
	}
	if pieceLength <= 0 {
		pieceLength = autoPieceLength(total)
	}

	ph := &pieceHasher{pl: pieceLength, h: sha1.New()}
	for _, e := range entries {
		f, err := os.Open(e.abs)
		if err != nil {
			return nil, nil, err
		}
		n, err := io.Copy(ph, f)
		f.Close()
		if err != nil {
			return nil, nil, err
		}
		if n != e.size {
			return nil, nil, errors.New("metainfo: file changed while hashing: " + e.abs)
		}
	}
	ph.finish()

	info := map[string]any{
		"name":         filepath.Base(path),
		"piece length": pieceLength,
		"pieces":       ph.sums,
	}
	if st.IsDir() {
		files := make([]any, 0, len(entries))
		for _, e := range entries {
			files = append(files, map[string]any{"length": e.size, "path": e.rel})
		}
		info["files"] = files
	} else {
		info["length"] = total
	}
	rawInfo, err := bencode.Encode(info)
	if err != nil {
		return nil, nil, err
	}
	torrent := map[string]any{
		"info":          bencode.Raw(rawInfo),
		"created by":    "shard",
		"creation date": time.Now().Unix(),
	}
	if len(trackers) > 0 {
		torrent["announce"] = trackers[0]
		tiers := make([]any, len(trackers))
		for i, t := range trackers {
			tiers[i] = []any{t}
		}
		torrent["announce-list"] = tiers
	}
	data, err := bencode.Encode(torrent)
	if err != nil {
		return nil, nil, err
	}
	mi, err := Parse(data)
	if err != nil {
		return nil, nil, err
	}
	return mi, data, nil
}

// autoPieceLength aims for about 1500 pieces, between 16 KiB and 16 MiB.
func autoPieceLength(total int64) int64 {
	pl := int64(16 << 10)
	for pl < 16<<20 && total/pl > 1500 {
		pl *= 2
	}
	return pl
}

type pieceHasher struct {
	pl   int64
	h    hash.Hash
	n    int64
	sums []byte
}

func (p *pieceHasher) Write(b []byte) (int, error) {
	total := len(b)
	for len(b) > 0 {
		take := min(int64(len(b)), p.pl-p.n)
		p.h.Write(b[:take])
		p.n += take
		b = b[take:]
		if p.n == p.pl {
			p.sums = p.h.Sum(p.sums)
			p.h.Reset()
			p.n = 0
		}
	}
	return total, nil
}

func (p *pieceHasher) finish() {
	if p.n > 0 {
		p.sums = p.h.Sum(p.sums)
		p.n = 0
	}
}
