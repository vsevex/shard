package magnet

import (
	"encoding/base32"
	"encoding/hex"
	"testing"
)

func TestParse(t *testing.T) {
	const hexHash = "c9e15763f722f23e98a29decdfae341b98d53056"
	m, err := Parse("magnet:?xt=urn:btih:" + hexHash + "&dn=Some+Name&tr=udp%3A%2F%2Ft.example%3A80&tr=http://b/announce")
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(m.InfoHash[:]) != hexHash || m.Name != "Some Name" || len(m.Trackers) != 2 {
		t.Fatalf("got %+v", m)
	}
	again, err := Parse(m.String())
	if err != nil || again.InfoHash != m.InfoHash || again.Name != m.Name {
		t.Fatalf("round trip: %+v %v", again, err)
	}

	b32, err := Parse("magnet:?xt=urn:btih:" + base32.StdEncoding.EncodeToString(m.InfoHash[:]))
	if err != nil || b32.InfoHash != m.InfoHash {
		t.Fatalf("base32: %+v %v", b32, err)
	}

	for _, bad := range []string{"http://x", "magnet:?dn=x", "magnet:?xt=urn:btih:abcd"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
}
