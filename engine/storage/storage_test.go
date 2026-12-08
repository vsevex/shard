package storage

import (
	"bytes"
	"context"
	"crypto/sha1"
	"os"
	"path/filepath"
	"testing"

	"shard/engine/metainfo"
)

func testInfo(data []byte, pl int64, lengths ...int64) *metainfo.Info {
	info := &metainfo.Info{Name: "t", PieceLength: pl, TotalLength: int64(len(data)), MultiFile: true}
	var off int64
	for i, l := range lengths {
		info.Files = append(info.Files, metainfo.File{Path: []string{"t", string(rune('a' + i))}, Length: l, Offset: off})
		off += l
	}
	for p := int64(0); p < int64(len(data)); p += pl {
		info.Pieces = append(info.Pieces, sha1.Sum(data[p:min(p+pl, int64(len(data)))]))
	}
	return info
}

func TestWriteReadAcrossFiles(t *testing.T) {
	data := make([]byte, 100)
	for i := range data {
		data[i] = byte(i)
	}
	info := testInfo(data, 32, 10, 0, 45, 45)
	dir := t.TempDir()
	s := New(info, dir)
	defer s.Close()
	if err := s.Prepare(); err != nil {
		t.Fatal(err)
	}

	have, err := s.Check(context.Background(), nil)
	if err != nil || have.Count() != 0 {
		t.Fatalf("fresh check: %v %v", have, err)
	}
	for i := 0; i < info.NumPieces(); i++ {
		off := info.PieceOffset(i)
		if err := s.WritePiece(i, data[off:off+info.PieceSize(i)]); err != nil {
			t.Fatal(err)
		}
	}
	got := make([]byte, 50)
	if err := s.ReadAt(got, 5); err != nil || !bytes.Equal(got, data[5:55]) {
		t.Fatalf("ReadAt: %v", err)
	}
	have, err = s.Check(context.Background(), nil)
	if err != nil || !have.All() {
		t.Fatalf("check after write: %d/%d %v", have.Count(), have.Len(), err)
	}
	if st, err := os.Stat(filepath.Join(dir, "t", "b")); err != nil || st.Size() != 0 {
		t.Fatalf("empty file: %v", err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "t", "d")); st.Size() != 45 {
		t.Fatalf("file d size %d", st.Size())
	}
}

func TestPaddingFilesNotWritten(t *testing.T) {
	data := make([]byte, 64)
	for i := 0; i < 20; i++ {
		data[i] = 0xAA
	}
	info := testInfo(data, 32, 20, 12, 32)
	info.Files[1].Padding = true
	dir := t.TempDir()
	s := New(info, dir)
	defer s.Close()
	if err := s.WritePiece(0, data[:32]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "t", "b")); !os.IsNotExist(err) {
		t.Fatal("padding file was created")
	}
	if !s.VerifyPiece(0, make([]byte, 32)) {
		t.Fatal("piece with padding should verify")
	}
}
