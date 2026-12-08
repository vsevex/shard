package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"shard/engine/geoip"
	"shard/engine/ipfilter"
)

// ---- blocklist ----

// loadBlocklist (re)loads Settings.Blocklist: a local file, or an http(s)
// URL that is downloaded and kept in appDir for a day.
func (a *App) loadBlocklist() {
	a.mu.Lock()
	src := strings.TrimSpace(a.settings.Blocklist)
	a.mu.Unlock()
	if src == "" {
		a.client.SetIPFilter(nil)
		a.blockN.Store(0)
		return
	}
	var data []byte
	var err error
	if isURL(src) {
		data, err = a.cachedDownload(src, filepath.Join(appDir(), "blocklist.cache"), 24*time.Hour)
	} else {
		data, err = os.ReadFile(src)
	}
	if err == nil {
		var f *ipfilter.Filter
		if f, err = ipfilter.Parse(bytes.NewReader(data)); err == nil {
			dropped := a.client.SetIPFilter(f)
			a.blockN.Store(int64(f.Len()))
			a.client.Logger().Info("blocklist loaded", "ranges", f.Len(), "dropped", dropped)
			return
		}
	}
	a.notify("error", "Blocklist: "+err.Error())
}

func isURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// cachedDownload returns the cached copy at path if it is younger than
// maxAge, otherwise downloads url to it. A stale copy is used if the
// download fails.
func (a *App) cachedDownload(url, path string, maxAge time.Duration) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) < maxAge {
		return os.ReadFile(path)
	}
	data, err := a.download(url, 256<<20)
	if err != nil {
		if old, err2 := os.ReadFile(path); err2 == nil {
			return old, nil
		}
		return nil, err
	}
	_ = os.WriteFile(path, data, 0o644)
	return data, nil
}

// download fetches url through the bound adapter, up to limit bytes.
func (a *App) download(url string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "shard/"+appVersion)
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// ---- peer countries ----

// geoURL is DB-IP's free country database for a month (CC BY 4.0).
func geoURL(t time.Time) string {
	return fmt.Sprintf("https://download.db-ip.com/free/dbip-country-lite-%s.csv.gz", t.Format("2006-01"))
}

// loadGeoIP loads the country database when Settings.PeerCountry is on,
// downloading this month's edition (or last month's, early in a month)
// when the copy in appDir is missing or older.
func (a *App) loadGeoIP() {
	a.mu.Lock()
	on := a.settings.PeerCountry
	a.mu.Unlock()
	if !on {
		a.geo.Store(nil)
		return
	}
	path := filepath.Join(appDir(), "geoip.csv.gz")
	fresh := false
	if fi, err := os.Stat(path); err == nil {
		fresh = fi.ModTime().Format("2006-01") == time.Now().Format("2006-01")
	}
	if !fresh {
		now := time.Now()
		data, err := a.download(geoURL(now), 128<<20)
		if err != nil {
			data, err = a.download(geoURL(now.AddDate(0, -1, 0)), 128<<20)
		}
		if err == nil {
			_ = os.WriteFile(path, data, 0o644)
		} else if _, statErr := os.Stat(path); statErr != nil {
			a.notify("error", "Peer countries: "+err.Error())
			return
		}
	}
	f, err := os.Open(path)
	if err != nil {
		a.notify("error", "Peer countries: "+err.Error())
		return
	}
	defer f.Close()
	db, err := geoip.Load(f)
	if err != nil {
		a.notify("error", "Peer countries: "+err.Error())
		return
	}
	a.geo.Store(db)
	a.client.Logger().Info("geoip loaded", "ranges", db.Len())
}
