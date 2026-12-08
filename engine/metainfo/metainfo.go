// Package metainfo parses and creates .torrent files (BEP 3, BEP 12, BEP 19, BEP 47).
package metainfo

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"shard/engine/bencode"
)

const (
	maxPieceLength  = 256 << 20
	maxTorrentBytes = 64 << 20
	maxTotalLength  = 1 << 50
)

// File is one file of a torrent. Path holds sanitized path components,
// including the torrent's root folder for multi-file torrents, relative to
// the download directory.
type File struct {
	Path    []string
	Length  int64
	Offset  int64 // offset of the file within the torrent's concatenated data
	Padding bool  // BEP 47 pad file: never written to disk
}

// Info is the parsed info dictionary.
type Info struct {
	Name        string
	PieceLength int64
	Pieces      [][20]byte
	Files       []File
	TotalLength int64
	Private     bool
	MultiFile   bool
}

func (i *Info) NumPieces() int { return len(i.Pieces) }

// PieceSize is the length of piece index; the last piece may be shorter.
func (i *Info) PieceSize(index int) int64 {
	if index == len(i.Pieces)-1 {
		if r := i.TotalLength % i.PieceLength; r != 0 {
			return r
		}
	}
	return i.PieceLength
}

// PieceOffset is where piece index starts in the torrent's data.
func (i *Info) PieceOffset(index int) int64 { return int64(index) * i.PieceLength }

// MetaInfo is a parsed .torrent file.
type MetaInfo struct {
	Info         Info
	InfoHash     [20]byte
	InfoBytes    []byte // the raw info dictionary, as hashed
	Announce     string
	AnnounceList [][]string
	URLList      []string
	Comment      string
	CreatedBy    string
	CreationDate time.Time
}

// Trackers returns the tracker tiers: announce-list if present, otherwise announce.
func (m *MetaInfo) Trackers() [][]string {
	if len(m.AnnounceList) > 0 {
		return m.AnnounceList
	}
	if m.Announce != "" {
		return [][]string{{m.Announce}}
	}
	return nil
}

// Load reads and parses a .torrent file.
func Load(path string) (*MetaInfo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxTorrentBytes {
		return nil, fmt.Errorf("metainfo: %s is too large (%d bytes)", path, st.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse parses the contents of a .torrent file.
func Parse(data []byte) (*MetaInfo, error) {
	v, err := bencode.Decode(data)
	if err != nil {
		return nil, err
	}
	d, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("metainfo: torrent is not a dictionary")
	}
	raw, err := bencode.RawDictValue(data, "info")
	if err != nil {
		return nil, fmt.Errorf("metainfo: %w", err)
	}
	info, err := ParseInfo(raw)
	if err != nil {
		return nil, err
	}
	m := &MetaInfo{
		Info:      *info,
		InfoHash:  sha1.Sum(raw),
		InfoBytes: append([]byte(nil), raw...),
	}
	m.Announce, _ = d["announce"].(string)
	if tiers, ok := d["announce-list"].([]any); ok {
		for _, tv := range tiers {
			list, _ := tv.([]any)
			var tier []string
			for _, u := range list {
				if s, ok := u.(string); ok && s != "" {
					tier = append(tier, s)
				}
			}
			if len(tier) > 0 {
				m.AnnounceList = append(m.AnnounceList, tier)
			}
		}
	}
	switch ul := d["url-list"].(type) {
	case string:
		if ul != "" {
			m.URLList = []string{ul}
		}
	case []any:
		for _, u := range ul {
			if s, ok := u.(string); ok && s != "" {
				m.URLList = append(m.URLList, s)
			}
		}
	}
	m.Comment, _ = d["comment"].(string)
	m.CreatedBy, _ = d["created by"].(string)
	if ts, ok := d["creation date"].(int64); ok && ts > 0 {
		m.CreationDate = time.Unix(ts, 0)
	}
	return m, nil
}

// FromInfo builds a MetaInfo from a raw info dictionary and tracker tiers,
// for torrents restored from resume data or fetched through a magnet link.
func FromInfo(raw []byte, trackers [][]string) (*MetaInfo, error) {
	info, err := ParseInfo(raw)
	if err != nil {
		return nil, err
	}
	return &MetaInfo{
		Info:         *info,
		InfoHash:     sha1.Sum(raw),
		InfoBytes:    append([]byte(nil), raw...),
		AnnounceList: trackers,
	}, nil
}

// ParseInfo parses a raw info dictionary, such as one fetched from peers for a magnet link.
func ParseInfo(raw []byte) (*Info, error) {
	v, err := bencode.Decode(raw)
	if err != nil {
		return nil, err
	}
	d, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("metainfo: info is not a dictionary")
	}
	info := &Info{}

	name, _ := d["name.utf-8"].(string)
	if name == "" {
		name, _ = d["name"].(string)
	}
	if name == "" {
		return nil, errors.New("metainfo: missing name")
	}
	info.Name = sanitizeComponent(name)

	pl, ok := d["piece length"].(int64)
	if !ok || pl <= 0 || pl > maxPieceLength {
		return nil, errors.New("metainfo: invalid piece length")
	}
	info.PieceLength = pl

	pieces, ok := d["pieces"].(string)
	if !ok {
		if _, v2 := d["file tree"]; v2 {
			return nil, errors.New("metainfo: BitTorrent v2-only torrents are not supported yet")
		}
		return nil, errors.New("metainfo: missing pieces")
	}
	if len(pieces)%20 != 0 {
		return nil, errors.New("metainfo: pieces length is not a multiple of 20")
	}
	info.Pieces = make([][20]byte, len(pieces)/20)
	for i := range info.Pieces {
		copy(info.Pieces[i][:], pieces[i*20:])
	}
	if p, _ := d["private"].(int64); p == 1 {
		info.Private = true
	}

	if files, ok := d["files"].([]any); ok {
		info.MultiFile = true
		var off int64
		for _, fv := range files {
			fd, ok := fv.(map[string]any)
			if !ok {
				return nil, errors.New("metainfo: file entry is not a dictionary")
			}
			length, ok := fd["length"].(int64)
			if !ok || length < 0 || length > maxTotalLength {
				return nil, errors.New("metainfo: invalid file length")
			}
			parts, ok := fd["path.utf-8"].([]any)
			if !ok || len(parts) == 0 {
				parts, ok = fd["path"].([]any)
			}
			if !ok || len(parts) == 0 {
				return nil, errors.New("metainfo: invalid file path")
			}
			path := []string{info.Name}
			for _, c := range parts {
				s, ok := c.(string)
				if !ok {
					return nil, errors.New("metainfo: invalid file path")
				}
				path = append(path, sanitizeComponent(s))
			}
			attr, _ := fd["attr"].(string)
			info.Files = append(info.Files, File{
				Path:    path,
				Length:  length,
				Offset:  off,
				Padding: strings.Contains(attr, "p"),
			})
			off += length
			if off > maxTotalLength {
				return nil, errors.New("metainfo: torrent is too large")
			}
		}
		info.TotalLength = off
	} else if length, ok := d["length"].(int64); ok && length >= 0 && length <= maxTotalLength {
		info.Files = []File{{Path: []string{info.Name}, Length: length}}
		info.TotalLength = length
	} else {
		return nil, errors.New("metainfo: missing length or files")
	}
	if len(info.Files) == 0 || info.TotalLength == 0 {
		return nil, errors.New("metainfo: torrent has no data")
	}
	if want := (info.TotalLength + pl - 1) / pl; int64(len(info.Pieces)) != want {
		return nil, fmt.Errorf("metainfo: %d piece hashes for %d pieces", len(info.Pieces), want)
	}
	return info, nil
}

var reservedNames = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 0; i <= 9; i++ {
		m[fmt.Sprintf("COM%d", i)] = true
		m[fmt.Sprintf("LPT%d", i)] = true
	}
	return m
}()

// sanitizeComponent turns one path component from a torrent into a safe
// Windows file name: no separators, no traversal, no reserved device names.
func sanitizeComponent(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return "_"
	}
	base := s
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if reservedNames[strings.ToUpper(strings.TrimRight(base, " "))] {
		s = "_" + s
	}
	return s
}
