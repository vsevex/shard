package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"shard/engine/session"
)

// ---- watch folder ----

// watchLoop adds .torrent files that appear in Settings.WatchDir, then
// renames them to *.torrent.added (or *.torrent.invalid) so they are
// picked up once.
func (a *App) watchLoop() {
	tk := time.NewTicker(5 * time.Second)
	defer tk.Stop()
	for range tk.C {
		if a.quitting.Load() {
			return
		}
		a.mu.Lock()
		dir := a.settings.WatchDir
		a.mu.Unlock()
		if dir != "" {
			a.scanWatchDir(dir)
		}
	}
}

func (a *App) scanWatchDir(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.torrent"))
	for _, p := range matches {
		if fi, err := os.Stat(p); err != nil || time.Since(fi.ModTime()) < 2*time.Second {
			continue // still being written
		}
		name, err := a.addSource(p)
		suffix := ".added"
		switch err {
		case nil:
			a.notify("info", "Added from watch folder: "+name)
		case errDuplicate:
		default:
			suffix = ".invalid"
			a.notify("error", filepath.Base(p)+": "+err.Error())
		}
		if err := os.Rename(p, p+suffix); err != nil {
			a.client.Logger().Warn("watch folder rename", "file", p, "err", err)
		}
	}
}

// ---- after a download finishes ----

// onFinished moves the download if Settings.MoveDoneTo is set, then runs
// Settings.OnDoneRun. It runs in its own goroutine.
func (a *App) onFinished(t *session.Torrent) {
	a.mu.Lock()
	s := a.settings
	a.mu.Unlock()
	if s.MoveDoneTo != "" {
		if err := t.Move(s.MoveDoneTo); err != nil {
			a.notify("error", t.Name()+": couldn't move: "+err.Error())
		}
	}
	if cmd := strings.TrimSpace(s.OnDoneRun); cmd != "" {
		if err := runDoneCommand(cmd, t); err != nil {
			a.notify("error", "After-download command failed: "+err.Error())
		}
	}
}

// expandDone fills the placeholders of the after-download command:
// %N name, %F content path, %D save folder, %I info hash, %C category.
func expandDone(cmd string, t *session.Torrent) string {
	st := t.Stats()
	content := filepath.Join(st.SaveDir, st.Name)
	return strings.NewReplacer(
		"%N", st.Name, "%F", content, "%D", st.SaveDir, "%I", t.InfoHashHex(), "%C", st.Category, "%%", "%",
	).Replace(cmd)
}

// runDoneCommand starts the command through cmd.exe without a window and
// does not wait for it.
func runDoneCommand(cmd string, t *session.Torrent) error {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `/d /c "` + expandDone(cmd, t) + `"`, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}
