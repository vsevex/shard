package main

import (
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// startStreamServer serves torrent files over HTTP on localhost, so a media
// player can play them while they download:
// /stream/<info hash>/<file index>/<name>.
func (a *App) startStreamServer() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	a.streamAt = "http://" + ln.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stream/{id}/{file}/{name}", a.serveStream)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (a *App) serveStream(w http.ResponseWriter, r *http.Request) {
	t, err := a.torrent(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	i, err := strconv.Atoi(r.PathValue("file"))
	if err != nil {
		http.Error(w, "bad file index", http.StatusBadRequest)
		return
	}
	fr, err := t.OpenFile(i)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer fr.Close()
	go func() { // a player that disconnects must not leave a read waiting
		<-r.Context().Done()
		fr.Close()
	}()
	name := r.PathValue("name")
	if ct := mime.TypeByExtension(strings.ToLower(path.Ext(name))); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, time.Time{}, fr)
}

// StreamURL is the address a player can open to stream a file (an index
// into the Files tab).
func (a *App) StreamURL(id string, file int) (string, error) {
	t, err := a.torrent(id)
	if err != nil {
		return "", err
	}
	files := t.Files()
	if file < 0 || file >= len(files) {
		return "", errors.New("no such file")
	}
	if a.streamAt == "" {
		return "", errors.New("streaming server is not running")
	}
	return fmt.Sprintf("%s/stream/%s/%d/%s", a.streamAt, id, file, url.PathEscape(path.Base(files[file].Path))), nil
}

// PlayFile opens a file in the default media player: through a playlist
// pointing at the stream, so playback can start before the download ends.
func (a *App) PlayFile(id string, file int) error {
	u, err := a.StreamURL(id, file)
	if err != nil {
		return err
	}
	list := filepath.Join(os.TempDir(), "shard-"+id[:8]+"-"+strconv.Itoa(file)+".m3u")
	if err := os.WriteFile(list, []byte("#EXTM3U\n"+u+"\n"), 0o644); err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	p, _ := windows.UTF16PtrFromString(list)
	if err := windows.ShellExecute(0, verb, p, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("no media player opens playlists (.m3u): %w", err)
	}
	return nil
}
