package metainfo

import (
	"crypto/sha1"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCreateAndParseMultiFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "payload")
	write := func(rel string, size int) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, size)
		for i := range b {
			b[i] = byte(i * 7)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.bin", 40000)
	write("sub/b.bin", 30000)
	write("sub/empty", 0)

	mi, data, err := Create(dir, 16384, []string{"udp://tracker.example:1337"})
	if err != nil {
		t.Fatal(err)
	}
	if mi.Info.TotalLength != 70000 || mi.Info.NumPieces() != 5 || !mi.Info.MultiFile {
		t.Fatalf("unexpected info: %+v", mi.Info)
	}
	if got := mi.Info.PieceSize(4); got != 70000-4*16384 {
		t.Fatalf("last piece size %d", got)
	}
	wantPaths := [][]string{{"payload", "a.bin"}, {"payload", "sub", "b.bin"}, {"payload", "sub", "empty"}}
	for i, f := range mi.Info.Files {
		if !reflect.DeepEqual(f.Path, wantPaths[i]) {
			t.Errorf("file %d path %v, want %v", i, f.Path, wantPaths[i])
		}
	}
	if mi.Info.Files[1].Offset != 40000 {
		t.Errorf("offset %d", mi.Info.Files[1].Offset)
	}
	if mi.InfoHash != sha1.Sum(mi.InfoBytes) {
		t.Error("info hash mismatch")
	}
	if tr := mi.Trackers(); len(tr) != 1 || tr[0][0] != "udp://tracker.example:1337" {
		t.Errorf("trackers %v", tr)
	}
	again, err := Parse(data)
	if err != nil || again.InfoHash != mi.InfoHash {
		t.Fatal("reparse mismatch", err)
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"..":          "_",
		".":           "_",
		"a/b":         "a_b",
		`a\..\b`:      "a_.._b",
		"con":         "_con",
		"CON.txt":     "_CON.txt",
		"console":     "console",
		"name. ":      "name",
		"what?<>":     "what___",
		"normal.mkv":  "normal.mkv",
		"tab\tinside": "tab_inside",
	}
	for in, want := range cases {
		if got := sanitizeComponent(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseRejectsBadPieceCount(t *testing.T) {
	data := []byte("d4:infod6:lengthi100e4:name1:x12:piece lengthi16e6:pieces20:aaaaaaaaaaaaaaaaaaaaee")
	if _, err := Parse(data); err == nil {
		t.Fatal("expected error")
	}
}
