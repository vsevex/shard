package session

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEncryptionPolicies(t *testing.T) {
	cases := []struct {
		seed, leech   Encryption
		connect, encr bool
	}{
		{EncryptionPrefer, EncryptionPrefer, true, true},
		{EncryptionPrefer, EncryptionRequire, true, true},
		{EncryptionRequire, EncryptionPrefer, true, true},
		{EncryptionOff, EncryptionPrefer, true, false}, // falls back to plaintext
		{EncryptionPrefer, EncryptionOff, true, false},
		{EncryptionOff, EncryptionRequire, false, false},
		{EncryptionRequire, EncryptionOff, false, false},
	}
	for _, tc := range cases {
		name := tc.seed.String() + "-" + tc.leech.String()
		t.Run(name, func(t *testing.T) {
			mi, src := makeTorrent(t)
			// Without two.bin the seeder stays a leecher too, so the two
			// keep their connection open for inspection.
			if err := os.Remove(filepath.Join(src, "data", "two.bin")); err != nil {
				t.Fatal(err)
			}
			seeder := stateClient(t, "", Config{Encryption: tc.seed})
			defer seeder.Close()
			st, _ := seeder.AddTorrent(mi, AddOptions{Dir: src})
			waitState(t, st, StateDownloading, 5*time.Second)

			leech := stateClient(t, "", Config{Encryption: tc.leech})
			defer leech.Close()
			lt, _ := leech.AddTorrent(mi, AddOptions{Dir: t.TempDir()})
			lt.AddPeers([]netip.AddrPort{addrOf(seeder)})

			wait := 3 * time.Second
			if !tc.connect {
				wait = time.Second // only proving nothing happens
			}
			deadline := time.Now().Add(wait)
			for lt.Stats().PiecesHave == 0 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			ps := lt.Peers()
			if !tc.connect {
				if len(ps) != 0 || lt.Stats().PiecesHave != 0 {
					t.Fatalf("connected despite policy: %+v", ps)
				}
				return
			}
			if lt.Stats().PiecesHave == 0 || len(ps) != 1 {
				t.Fatalf("no transfer: %+v peers %+v", lt.Stats(), ps)
			}
			if got := strings.Contains(ps[0].Flags, "X"); got != tc.encr || ps[0].Encrypted != tc.encr {
				t.Errorf("encrypted = %v (flags %q), want %v", got, ps[0].Flags, tc.encr)
			}
			sp := st.Peers()
			if len(sp) != 1 || sp[0].Encrypted != tc.encr {
				t.Errorf("seeder side: %+v", sp)
			}
		})
	}
}
