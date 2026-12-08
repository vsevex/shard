package wire

import (
	"bytes"
	"testing"
)

func TestHandshakeRoundTrip(t *testing.T) {
	h := Handshake{InfoHash: [20]byte{1, 2, 3}, PeerID: [20]byte{'-', 'S', 'H'}}
	h.Reserved[5] = 0x10
	var buf bytes.Buffer
	if err := WriteHandshake(&buf, h); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHandshake(&buf)
	if err != nil || got != h || !got.SupportsExtensions() {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestMessages(t *testing.T) {
	var buf bytes.Buffer
	var nilMsg *Message
	buf.Write(nilMsg.Encode())
	buf.Write(NewRequest(7, 16384, 16384).Encode())
	buf.Write(NewPiece(7, 0, []byte("data")).Encode())

	m, err := ReadMessage(&buf)
	if err != nil || m != nil {
		t.Fatalf("keep-alive: %v %v", m, err)
	}
	m, _ = ReadMessage(&buf)
	i, b, l, err := ParseRequest(m)
	if err != nil || m.ID != MsgRequest || i != 7 || b != 16384 || l != 16384 {
		t.Fatalf("request: %v %d %d %d %v", m.ID, i, b, l, err)
	}
	m, _ = ReadMessage(&buf)
	i, b, data, err := ParsePiece(m)
	if err != nil || i != 7 || b != 0 || string(data) != "data" {
		t.Fatalf("piece: %d %d %q %v", i, b, data, err)
	}
}

func TestRejectsHugeMessage(t *testing.T) {
	if _, err := ReadMessage(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff, 0})); err == nil {
		t.Fatal("expected error")
	}
}
