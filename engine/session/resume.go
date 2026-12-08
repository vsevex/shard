package session

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const resumeVersion = 1

// fileStamp records a file's size and modification time when resume data
// was saved. If any stamp differs on restart, the torrent is rechecked.
type fileStamp struct {
	Size  int64 `json:"size"` // -1 if the file did not exist
	MTime int64 `json:"mtime,omitempty"`
}

// resumeData is everything needed to bring a torrent back after a restart.
// One JSON file per torrent, at <StateDir>/torrents/<infohash>.json.
type resumeData struct {
	Version         int         `json:"version"`
	Name            string      `json:"name,omitempty"`
	InfoBytes       []byte      `json:"info,omitempty"` // absent for a magnet still fetching metadata
	Trackers        [][]string  `json:"trackers,omitempty"`
	SaveDir         string      `json:"save_dir"`
	AddedAt         time.Time   `json:"added_at"`
	CompletedAt     time.Time   `json:"completed_at,omitzero"`
	Paused          bool        `json:"paused,omitempty"`
	Finished        bool        `json:"finished,omitempty"`
	Have            []byte      `json:"have,omitempty"` // absent: recheck on start
	Files           []fileStamp `json:"files,omitempty"`
	Uploaded        int64       `json:"uploaded"`
	Downloaded      int64       `json:"downloaded"`
	SeedingSeconds  int64       `json:"seeding_seconds"`
	SeedRatioLimit  float64     `json:"seed_ratio_limit,omitempty"`
	SeedTimeSeconds int64       `json:"seed_time_limit,omitempty"`
	FilePriorities  []Priority  `json:"file_priorities,omitempty"` // per info file; absent = all normal
	SelectFiles     bool        `json:"select_files,omitempty"`    // waiting for the user to pick files
	Category        string      `json:"category,omitempty"`
}

func (t *Torrent) resumePath() string {
	return filepath.Join(t.c.cfg.StateDir, "torrents", hex.EncodeToString(t.ih[:])+".json")
}

func (t *Torrent) applyResume(rd *resumeData) {
	t.addedAt = rd.AddedAt
	t.completedAt = rd.CompletedAt
	t.paused = rd.Paused
	t.finished = rd.Finished
	t.totalUp = rd.Uploaded
	t.totalDown = rd.Downloaded
	t.seedingTime = time.Duration(rd.SeedingSeconds) * time.Second
	t.seedRatio = rd.SeedRatioLimit
	t.seedTime = time.Duration(rd.SeedTimeSeconds) * time.Second
	t.stamps = rd.Files
	t.selectFiles = rd.SelectFiles
	t.category = rd.Category
	if t.info != nil && len(rd.FilePriorities) == len(t.info.Files) {
		t.filePrio = rd.FilePriorities
		t.recomputePiecePrioLocked()
	}
	if !rd.CompletedAt.IsZero() {
		t.doneOnce.Do(func() { close(t.done) })
	}
}

// saveResume records the torrent's state. File stamps are taken after the
// piece snapshot, so a piece written in between only causes a recheck,
// never a piece wrongly marked as present.
func (t *Torrent) saveResume() {
	t.saveMu.Lock()
	defer t.saveMu.Unlock()

	t.mu.Lock()
	if t.removed {
		t.mu.Unlock()
		return
	}
	rd := resumeData{
		Version:         resumeVersion,
		Name:            t.name,
		Trackers:        t.tiers,
		SaveDir:         t.dir,
		AddedAt:         t.addedAt,
		CompletedAt:     t.completedAt,
		Paused:          t.paused,
		Finished:        t.finished,
		Uploaded:        t.totalUp,
		Downloaded:      t.totalDown,
		SeedingSeconds:  int64(t.seedingTime / time.Second),
		SeedRatioLimit:  t.seedRatio,
		SeedTimeSeconds: int64(t.seedTime / time.Second),
		FilePriorities:  t.filePrio,
		SelectFiles:     t.selectFiles,
		Category:        t.category,
	}
	if t.mi != nil {
		rd.InfoBytes = t.mi.InfoBytes
	}
	if t.haveValid && t.info != nil {
		rd.Have = t.have.Bytes()
	}
	t.mu.Unlock()

	rd.Files = t.currentStamps()
	t.mu.Lock()
	t.stamps = rd.Files
	t.mu.Unlock()

	if t.c.cfg.StateDir == "" {
		return
	}
	data, err := json.MarshalIndent(rd, "", "  ")
	if err == nil {
		err = writeFileAtomic(t.resumePath(), data)
	}
	if err != nil {
		t.log.Error("saving resume data failed", "err", err)
	}
}

func loadResume(path string) (*resumeData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rd resumeData
	if err := json.Unmarshal(data, &rd); err != nil {
		return nil, err
	}
	if rd.Version != resumeVersion || rd.SaveDir == "" {
		return nil, errors.New("unsupported or incomplete resume data")
	}
	return &rd, nil
}

func (t *Torrent) filePath(i int) string {
	return filepath.Join(append([]string{t.dir}, t.info.Files[i].Path...)...)
}

func (t *Torrent) currentStamps() []fileStamp {
	if t.info == nil {
		return nil
	}
	out := make([]fileStamp, len(t.info.Files))
	for i, f := range t.info.Files {
		if f.Padding {
			continue
		}
		st, err := os.Stat(t.filePath(i))
		if err != nil {
			out[i] = fileStamp{Size: -1}
			continue
		}
		out[i] = fileStamp{Size: st.Size(), MTime: st.ModTime().UnixNano()}
	}
	return out
}

func stampsEqual(a, b []fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// writeFileAtomic replaces path so that a crash leaves either the old or the new contents.
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// deleteData removes the torrent's files and any folders left empty.
func (t *Torrent) deleteData() error {
	if t.info == nil {
		return nil
	}
	var first error
	dirs := map[string]bool{}
	for i, f := range t.info.Files {
		if f.Padding {
			continue
		}
		p := t.filePath(i)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
		for d := filepath.Dir(p); len(d) > len(t.dir); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) }) // deepest first
	for _, d := range list {
		os.Remove(d) // fails harmlessly if not empty
	}
	return first
}
