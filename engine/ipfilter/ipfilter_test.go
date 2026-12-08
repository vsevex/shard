package ipfilter

import (
	"bytes"
	"compress/gzip"
	"net/netip"
	"strings"
	"testing"
)

const sample = `# comment
Some ISP:1.2.3.0-1.2.3.255
Bad: actor: with colons:5.6.7.8-5.6.7.9
010.000.000.000 - 010.000.000.255 , 000 , eMule range
020.000.000.000 - 020.000.000.255 , 200 , allowed in eMule
192.168.10.0/24
9.9.9.9
2001:db8::/32
1.2.4.0-1.2.4.10
garbage line
`

func TestParseAndBlock(t *testing.T) {
	f, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	blocked := []string{"1.2.3.0", "1.2.3.200", "1.2.4.10", "5.6.7.9", "10.0.0.7", "192.168.10.255", "9.9.9.9", "2001:db8::1", "::ffff:1.2.3.4"}
	allowed := []string{"1.2.2.255", "1.2.4.11", "5.6.7.10", "20.0.0.1", "192.168.11.0", "9.9.9.8", "2001:db9::1", "8.8.8.8"}
	for _, s := range blocked {
		if !f.Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s not blocked", s)
		}
	}
	for _, s := range allowed {
		if f.Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s blocked", s)
		}
	}
	// 1.2.3.0-255 and 1.2.4.0-10 are adjacent and merge.
	if f.Len() != 6 {
		t.Errorf("ranges = %d, want 6", f.Len())
	}
}

func TestGzip(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte("x:1.1.1.1-1.1.1.1\n"))
	_ = zw.Close()
	f, err := Parse(&buf)
	if err != nil || !f.Blocked(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal(err)
	}
}

func TestEmpty(t *testing.T) {
	if _, err := Parse(strings.NewReader("nothing here\n")); err == nil {
		t.Fatal("expected error")
	}
	var f *Filter
	if f.Blocked(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("nil filter blocks")
	}
}
