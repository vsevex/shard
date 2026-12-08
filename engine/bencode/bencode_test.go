package bencode

import (
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	v := map[string]any{
		"name":   "shard",
		"n":      int64(-42),
		"list":   []any{"a", int64(1), []any{}},
		"nested": map[string]any{"z": "", "a": int64(0)},
	}
	enc, err := Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	want := "d4:listl1:ai1elee1:ni-42e4:name5:shard6:nestedd1:ai0e1:z0:ee"
	if string(enc) != want {
		t.Fatalf("Encode = %s, want %s", enc, want)
	}
	got, err := Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, v) {
		t.Fatalf("Decode = %#v, want %#v", got, v)
	}
}

func TestInvalid(t *testing.T) {
	for _, s := range []string{
		"", "i", "ie", "i-0e", "i03e", "i+3e", "i1x2e", "5:abc", "-1:a", "01:a",
		"l", "d1:a", "d1:ai1e", "di1ei2ee", "x", "i1ei2e",
	} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Errorf("Decode(%q) succeeded, want error", s)
		}
	}
}

func TestRawDictValue(t *testing.T) {
	data := []byte("d8:announce3:url4:infod4:name1:xe5:otheri1ee")
	raw, err := RawDictValue(data, "info")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "d4:name1:xe" {
		t.Fatalf("got %q", raw)
	}
	if _, err := RawDictValue(data, "missing"); err == nil {
		t.Fatal("expected error for missing key")
	}
}

func TestDecodePrefix(t *testing.T) {
	v, n, err := DecodePrefix([]byte("d1:ai1eeTRAILING"))
	if err != nil || n != 8 || v.(map[string]any)["a"] != int64(1) {
		t.Fatalf("got %v %d %v", v, n, err)
	}
}
