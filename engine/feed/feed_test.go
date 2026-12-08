package feed

import (
	"strings"
	"testing"
)

const rssSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torrent="http://xmlns.ezrss.it/0.1/">
<channel><title>Linux ISOs</title>
<item><title>Debian 13.8 netinst</title><link>https://example.org/view/1</link>
  <guid>tracker-1</guid><pubDate>Mon, 07 Dec 2026 10:00:00 +0000</pubDate>
  <enclosure url="https://example.org/dl/debian.torrent" type="application/x-bittorrent" length="61000"/></item>
<item><title>Fedora 45</title><link>https://example.org/view/2</link>
  <torrent:magnetURI>magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567</torrent:magnetURI>
  <torrent:contentLength>2100000000</torrent:contentLength></item>
<item><title>No link at all</title></item>
</channel></rss>`

const atomSample = `<?xml version="1.0"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Atom feed</title>
<entry><title>Arch 2026.12</title><id>urn:arch:2026.12</id><updated>2026-12-01T00:00:00Z</updated>
  <link rel="alternate" href="https://example.org/arch"/>
  <link rel="enclosure" type="application/x-bittorrent" href="https://example.org/arch.torrent" length="40000"/></entry>
</feed>`

func TestRSS(t *testing.T) {
	title, items, err := Parse(strings.NewReader(rssSample))
	if err != nil {
		t.Fatal(err)
	}
	if title != "Linux ISOs" || len(items) != 2 {
		t.Fatalf("%q %+v", title, items)
	}
	if items[0].Link != "https://example.org/dl/debian.torrent" || items[0].GUID != "tracker-1" || items[0].Published.IsZero() || items[0].Size != 61000 {
		t.Errorf("item 0: %+v", items[0])
	}
	if !strings.HasPrefix(items[1].Link, "magnet:") || items[1].Size != 2100000000 || items[1].GUID != items[1].Link {
		t.Errorf("item 1: %+v", items[1])
	}
}

func TestAtom(t *testing.T) {
	title, items, err := Parse(strings.NewReader(atomSample))
	if err != nil {
		t.Fatal(err)
	}
	if title != "Atom feed" || len(items) != 1 || items[0].Link != "https://example.org/arch.torrent" || items[0].GUID != "urn:arch:2026.12" {
		t.Fatalf("%q %+v", title, items)
	}
}

func TestNotAFeed(t *testing.T) {
	if _, _, err := Parse(strings.NewReader("<html><body>hi</body></html>")); err == nil {
		t.Fatal("expected error")
	}
}
