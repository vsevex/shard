// Package feed reads RSS 2.0 and Atom feeds of torrents, as published by
// trackers and indexers.
package feed

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"
)

// Item is one entry of a feed.
type Item struct {
	GUID      string // stable id (falls back to the link)
	Title     string
	Link      string    // .torrent URL or magnet link
	Size      int64     // 0 if the feed doesn't say
	Published time.Time // zero if unknown
}

type rss struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title     string `xml:"title"`
	Link      string `xml:"link"`
	GUID      string `xml:"guid"`
	PubDate   string `xml:"pubDate"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Type   string `xml:"type,attr"`
		Length int64  `xml:"length,attr"`
	} `xml:"enclosure"`
	Magnet      string `xml:"magnetURI"`     // torrent: namespace (e.g. nyaa, ezrss)
	ContentSize int64  `xml:"contentLength"` // torrent: namespace
}

type atom struct {
	Title   string      `xml:"title"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string `xml:"title"`
	ID      string `xml:"id"`
	Updated string `xml:"updated"`
	Links   []struct {
		Href   string `xml:"href,attr"`
		Rel    string `xml:"rel,attr"`
		Type   string `xml:"type,attr"`
		Length int64  `xml:"length,attr"`
	} `xml:"link"`
}

// Parse reads a feed and returns its title and items, newest as listed.
func Parse(r io.Reader) (string, []Item, error) {
	data, err := io.ReadAll(io.LimitReader(r, 16<<20))
	if err != nil {
		return "", nil, err
	}
	var root struct{ XMLName xml.Name }
	if err := unmarshal(data, &root); err != nil {
		return "", nil, err
	}
	switch strings.ToLower(root.XMLName.Local) {
	case "rss", "rdf":
		var f rss
		if err := unmarshal(data, &f); err != nil {
			return "", nil, err
		}
		items := make([]Item, 0, len(f.Channel.Items))
		for _, it := range f.Channel.Items {
			link := firstTorrentLink(it.Magnet, it.Enclosure.URL, it.Link)
			if link == "" {
				continue
			}
			size := it.Enclosure.Length
			if it.ContentSize > 0 {
				size = it.ContentSize
			}
			items = append(items, Item{GUID: orElse(it.GUID, link), Title: strings.TrimSpace(it.Title), Link: link, Size: size, Published: parseTime(it.PubDate)})
		}
		return strings.TrimSpace(f.Channel.Title), items, nil
	case "feed":
		var f atom
		if err := unmarshal(data, &f); err != nil {
			return "", nil, err
		}
		items := make([]Item, 0, len(f.Entries))
		for _, e := range f.Entries {
			var cands []string
			var size int64
			for _, l := range e.Links {
				if l.Rel == "enclosure" || strings.Contains(l.Type, "bittorrent") {
					cands = append([]string{l.Href}, cands...)
					size = l.Length
				} else {
					cands = append(cands, l.Href)
				}
			}
			link := firstTorrentLink(cands...)
			if link == "" {
				continue
			}
			items = append(items, Item{GUID: orElse(e.ID, link), Title: strings.TrimSpace(e.Title), Link: link, Size: size, Published: parseTime(e.Updated)})
		}
		return strings.TrimSpace(f.Title), items, nil
	}
	return "", nil, errors.New("feed: not an RSS or Atom feed")
}

func unmarshal(data []byte, v any) error {
	d := xml.NewDecoder(strings.NewReader(string(data)))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d.Decode(v)
}

// firstTorrentLink prefers a magnet, then anything that looks like a
// .torrent download, then the first non-empty link.
func firstTorrentLink(cands ...string) string {
	for _, c := range cands {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(c)), "magnet:") {
			return strings.TrimSpace(c)
		}
	}
	for _, c := range cands {
		if l := strings.ToLower(c); strings.Contains(l, ".torrent") || strings.Contains(l, "/download") {
			return strings.TrimSpace(c)
		}
	}
	for _, c := range cands {
		if c = strings.TrimSpace(c); c != "" {
			return c
		}
	}
	return ""
}

func orElse(a, b string) string {
	if a = strings.TrimSpace(a); a != "" {
		return a
	}
	return b
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
