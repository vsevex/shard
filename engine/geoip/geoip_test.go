package geoip

import (
	"net/netip"
	"strings"
	"testing"
)

const sample = `1.0.0.0,1.0.0.255,AU
1.0.1.0,1.0.3.255,CN
2.0.0.0,2.15.255.255,ZZ
5.0.0.0,5.0.0.255,de
2001:db8::,2001:db8:ffff:ffff:ffff:ffff:ffff:ffff,NL
bad,line,XX
`

func TestCountry(t *testing.T) {
	db, err := Load(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"1.0.0.0": "AU", "1.0.0.255": "AU", "1.0.2.7": "CN", "1.0.4.0": "",
		"2.1.1.1": "", "5.0.0.9": "DE", "0.9.9.9": "", "2001:db8::5": "NL",
		"::ffff:1.0.1.1": "CN", "9.9.9.9": "",
	}
	for ip, want := range cases {
		if got := db.Country(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: %q, want %q", ip, got, want)
		}
	}
	var none *DB
	if none.Country(netip.MustParseAddr("1.0.0.1")) != "" {
		t.Error("nil db")
	}
}
