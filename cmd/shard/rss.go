package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"shard/engine/feed"
)

// FeedItem is one entry of a feed as shown in the RSS dialog.
type FeedItem struct {
	GUID      string `json:"guid"`
	Title     string `json:"title"`
	Link      string `json:"link"`
	Size      int64  `json:"size"`
	Published int64  `json:"published"` // unix ms, 0 if unknown
	Added     bool   `json:"added"`     // downloaded by a rule or by hand
}

// FeedView is a feed with its latest items.
type FeedView struct {
	URL     string     `json:"url"`
	Title   string     `json:"title"`
	Err     string     `json:"err"`
	Checked int64      `json:"checked"` // unix ms of the last check
	Items   []FeedItem `json:"items"`
}

// feedState holds fetched feeds and which items were seen or added; it is
// kept in appDir/feeds.json.
type feedState struct {
	mu      sync.Mutex
	views   map[string]*FeedView
	Seen    map[string]map[string]bool `json:"seen"`  // feed URL → GUIDs already processed by the rules
	Added   map[string]map[string]bool `json:"added"` // feed URL → GUIDs added
	refresh chan struct{}
}

func feedStatePath() string { return filepath.Join(appDir(), "feeds.json") }

func loadFeedState() *feedState {
	fs := &feedState{views: map[string]*FeedView{}, refresh: make(chan struct{}, 1)}
	if data, err := os.ReadFile(feedStatePath()); err == nil {
		_ = json.Unmarshal(data, fs)
	}
	if fs.Seen == nil {
		fs.Seen = map[string]map[string]bool{}
	}
	if fs.Added == nil {
		fs.Added = map[string]map[string]bool{}
	}
	return fs
}

// saveLocked writes the seen and added sets. Called with fs.mu held.
func (fs *feedState) saveLocked() {
	if data, err := json.Marshal(fs); err == nil {
		_ = os.WriteFile(feedStatePath(), data, 0o644)
	}
}

func mark(m map[string]map[string]bool, url, guid string) {
	if m[url] == nil {
		m[url] = map[string]bool{}
	}
	m[url][guid] = true
}

// feedLoop checks the enabled feeds every Settings.FeedMinutes, or at once
// when RefreshFeeds is called.
func (a *App) feedLoop() {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-a.feeds.refresh:
		}
		if a.quitting.Load() {
			return
		}
		a.checkFeeds()
		a.mu.Lock()
		every := time.Duration(max(a.settings.FeedMinutes, 5)) * time.Minute
		a.mu.Unlock()
		timer.Reset(every)
	}
}

// RefreshFeeds checks every enabled feed now.
func (a *App) RefreshFeeds() {
	select {
	case a.feeds.refresh <- struct{}{}:
	default:
	}
}

func (a *App) checkFeeds() {
	a.mu.Lock()
	feeds := append([]Feed(nil), a.settings.Feeds...)
	rules := append([]FeedRule(nil), a.settings.FeedRules...)
	a.mu.Unlock()

	fs := a.feeds
	fs.mu.Lock()
	for url := range fs.views { // forget feeds that were removed
		if !slicesContainsFeed(feeds, url) {
			delete(fs.views, url)
		}
	}
	fs.mu.Unlock()

	for _, f := range feeds {
		if !f.Enabled {
			continue
		}
		view := &FeedView{URL: f.URL, Checked: time.Now().UnixMilli()}
		data, err := a.download(f.URL, 16<<20)
		var items []feed.Item
		if err == nil {
			view.Title, items, err = feed.Parse(bytes.NewReader(data))
		}
		if err != nil {
			view.Err = err.Error()
			fs.mu.Lock()
			if old := fs.views[f.URL]; old != nil { // keep showing the last good items
				view.Title, view.Items = old.Title, old.Items
			}
			fs.views[f.URL] = view
			fs.mu.Unlock()
			continue
		}
		type pick struct {
			item FeedItem
			rule FeedRule
		}
		var toAdd []pick
		fs.mu.Lock()
		for _, it := range items {
			fi := FeedItem{GUID: it.GUID, Title: it.Title, Link: it.Link, Size: it.Size}
			if !it.Published.IsZero() {
				fi.Published = it.Published.UnixMilli()
			}
			if !fs.Seen[f.URL][it.GUID] {
				mark(fs.Seen, f.URL, it.GUID)
				if r, ok := matchRule(rules, f.URL, it.Title); ok && !fs.Added[f.URL][it.GUID] {
					mark(fs.Added, f.URL, it.GUID)
					toAdd = append(toAdd, pick{fi, r})
				}
			}
			fi.Added = fs.Added[f.URL][it.GUID]
			view.Items = append(view.Items, fi)
		}
		fs.views[f.URL] = view
		fs.saveLocked()
		fs.mu.Unlock()

		for _, p := range toAdd {
			if name, err := a.addFeedItem(p.item.Link, p.rule.Category); err != nil && err != errDuplicate {
				a.notify("error", "RSS "+p.item.Title+": "+err.Error())
			} else if err == nil {
				a.notify("info", "RSS rule "+p.rule.Name+": added "+name)
			}
		}
	}
	a.emitFeeds()
}

func slicesContainsFeed(fs []Feed, url string) bool {
	for _, f := range fs {
		if f.URL == url {
			return true
		}
	}
	return false
}

// matchRule returns the first enabled rule that matches a title.
func matchRule(rules []FeedRule, feedURL, title string) (FeedRule, bool) {
	for _, r := range rules {
		if !r.Enabled || (r.Feed != "" && r.Feed != feedURL) || strings.TrimSpace(r.Include) == "" {
			continue
		}
		inc, err := regexp.Compile("(?i)" + r.Include)
		if err != nil || !inc.MatchString(title) {
			continue
		}
		if strings.TrimSpace(r.Exclude) != "" {
			if exc, err := regexp.Compile("(?i)" + r.Exclude); err == nil && exc.MatchString(title) {
				continue
			}
		}
		return r, true
	}
	return FeedRule{}, false
}

// addFeedItem adds a feed link (magnet or .torrent URL) in a category.
func (a *App) addFeedItem(link, category string) (string, error) {
	opts := a.addOptions()
	opts.Category = category
	a.mu.Lock()
	if d := a.settings.categoryDir(category); d != "" {
		opts.Dir = d
	}
	a.mu.Unlock()
	return a.addWith(link, opts)
}

// Feeds returns the fetched feeds, in the order of the settings.
func (a *App) Feeds() []FeedView {
	a.mu.Lock()
	order := append([]Feed(nil), a.settings.Feeds...)
	a.mu.Unlock()
	fs := a.feeds
	fs.mu.Lock()
	defer fs.mu.Unlock()
	out := make([]FeedView, 0, len(order))
	for _, f := range order {
		if v := fs.views[f.URL]; v != nil {
			c := *v
			c.Items = append([]FeedItem(nil), v.Items...)
			sort.SliceStable(c.Items, func(i, j int) bool { return c.Items[i].Published > c.Items[j].Published })
			out = append(out, c)
		} else {
			out = append(out, FeedView{URL: f.URL})
		}
	}
	return out
}

// AddFeedItem downloads one feed item by hand.
func (a *App) AddFeedItem(feedURL, guid, category string) (string, error) {
	fs := a.feeds
	fs.mu.Lock()
	var link string
	if v := fs.views[feedURL]; v != nil {
		for i := range v.Items {
			if v.Items[i].GUID == guid {
				link = v.Items[i].Link
				v.Items[i].Added = true
			}
		}
	}
	if link == "" {
		fs.mu.Unlock()
		return "", errors.New("item not found; refresh the feed")
	}
	mark(fs.Added, feedURL, guid)
	fs.saveLocked()
	fs.mu.Unlock()
	name, err := a.addFeedItem(link, category)
	a.emitFeeds()
	return name, err
}

// CheckRule validates a rule's patterns and lists the titles it matches in
// the fetched feeds, for the rule editor.
func (a *App) CheckRule(r FeedRule) ([]string, error) {
	for _, p := range []string{r.Include, r.Exclude} {
		if _, err := regexp.Compile("(?i)" + p); err != nil {
			return nil, fmt.Errorf("pattern %q: %w", p, err)
		}
	}
	r.Enabled = true
	var out []string
	for _, v := range a.Feeds() {
		for _, it := range v.Items {
			if _, ok := matchRule([]FeedRule{r}, v.URL, it.Title); ok {
				out = append(out, it.Title)
			}
		}
	}
	return out, nil
}

func (a *App) emitFeeds() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "feeds")
	}
}
