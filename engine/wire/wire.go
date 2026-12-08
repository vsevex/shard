// Package wire implements the BitTorrent peer wire protocol framing (BEP 3).
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	protocol     = "BitTorrent protocol"
	HandshakeLen = 68
	// MaxMessageLen bounds a single message; large enough for a bitfield of
	// several million pieces and for 128 KiB blocks.
	MaxMessageLen = 2 << 20
)

type Handshake struct {
	Reserved [8]byte
	InfoHash [20]byte
	PeerID   [20]byte
}

func (h Handshake) SupportsExtensions() bool { return h.Reserved[5]&0x10 != 0 }
func (h Handshake) SupportsDHT() bool        { return h.Reserved[7]&0x01 != 0 }
func (h Handshake) SupportsFast() bool       { return h.Reserved[7]&0x04 != 0 }

func (h Handshake) Bytes() []byte {
	b := make([]byte, 0, HandshakeLen)
	b = append(b, byte(len(protocol)))
	b = append(b, protocol...)
	b = append(b, h.Reserved[:]...)
	b = append(b, h.InfoHash[:]...)
	return append(b, h.PeerID[:]...)
}

func WriteHandshake(w io.Writer, h Handshake) error {
	_, err := w.Write(h.Bytes())
	return err
}

func ReadHandshake(r io.Reader) (Handshake, error) {
	var b [HandshakeLen]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return Handshake{}, err
	}
	if b[0] != byte(len(protocol)) || string(b[1:20]) != protocol {
		return Handshake{}, errors.New("wire: not a BitTorrent handshake")
	}
	var h Handshake
	copy(h.Reserved[:], b[20:28])
	copy(h.InfoHash[:], b[28:48])
	copy(h.PeerID[:], b[48:68])
	return h, nil
}

type ID uint8

const (
	MsgChoke         ID = 0
	MsgUnchoke       ID = 1
	MsgInterested    ID = 2
	MsgNotInterested ID = 3
	MsgHave          ID = 4
	MsgBitfield      ID = 5
	MsgRequest       ID = 6
	MsgPiece         ID = 7
	MsgCancel        ID = 8
	MsgPort          ID = 9
	MsgExtended      ID = 20
)

func (id ID) String() string {
	names := map[ID]string{
		MsgChoke: "choke", MsgUnchoke: "unchoke", MsgInterested: "interested",
		MsgNotInterested: "not-interested", MsgHave: "have", MsgBitfield: "bitfield",
		MsgRequest: "request", MsgPiece: "piece", MsgCancel: "cancel", MsgPort: "port",
		MsgExtended: "extended",
	}
	if s, ok := names[id]; ok {
		return s
	}
	return fmt.Sprintf("msg(%d)", uint8(id))
}

// Message is one peer wire message. A nil *Message is a keep-alive.
type Message struct {
	ID      ID
	Payload []byte
}

// ReadMessage reads one length-prefixed message. It returns (nil, nil) for a keep-alive.
func ReadMessage(r io.Reader) (*Message, error) {
	var lb [4]byte
	if _, err := io.ReadFull(r, lb[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(lb[:])
	if n == 0 {
		return nil, nil
	}
	if n > MaxMessageLen {
		return nil, fmt.Errorf("wire: message of %d bytes is too long", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return &Message{ID: ID(buf[0]), Payload: buf[1:]}, nil
}

// Encode returns the message with its length prefix.
func (m *Message) Encode() []byte {
	if m == nil {
		return []byte{0, 0, 0, 0}
	}
	b := make([]byte, 5+len(m.Payload))
	binary.BigEndian.PutUint32(b, uint32(1+len(m.Payload)))
	b[4] = byte(m.ID)
	copy(b[5:], m.Payload)
	return b
}

func NewSimple(id ID) *Message { return &Message{ID: id} }

func NewHave(index uint32) *Message {
	return &Message{ID: MsgHave, Payload: binary.BigEndian.AppendUint32(nil, index)}
}

// NewPort announces our DHT node's UDP port (BEP 5).
func NewPort(port uint16) *Message {
	return &Message{ID: MsgPort, Payload: binary.BigEndian.AppendUint16(nil, port)}
}

func ParsePort(m *Message) (uint16, error) {
	if len(m.Payload) != 2 {
		return 0, errors.New("wire: bad port message")
	}
	return binary.BigEndian.Uint16(m.Payload), nil
}

func NewBitfield(b []byte) *Message { return &Message{ID: MsgBitfield, Payload: b} }

func NewRequest(index, begin, length uint32) *Message {
	return &Message{ID: MsgRequest, Payload: triple(index, begin, length)}
}

func NewCancel(index, begin, length uint32) *Message {
	return &Message{ID: MsgCancel, Payload: triple(index, begin, length)}
}

func NewPiece(index, begin uint32, data []byte) *Message {
	p := make([]byte, 8+len(data))
	binary.BigEndian.PutUint32(p, index)
	binary.BigEndian.PutUint32(p[4:], begin)
	copy(p[8:], data)
	return &Message{ID: MsgPiece, Payload: p}
}

func triple(a, b, c uint32) []byte {
	p := make([]byte, 12)
	binary.BigEndian.PutUint32(p, a)
	binary.BigEndian.PutUint32(p[4:], b)
	binary.BigEndian.PutUint32(p[8:], c)
	return p
}

func ParseHave(m *Message) (uint32, error) {
	if len(m.Payload) != 4 {
		return 0, errors.New("wire: bad have message")
	}
	return binary.BigEndian.Uint32(m.Payload), nil
}

// ParseRequest parses a request or cancel message.
func ParseRequest(m *Message) (index, begin, length uint32, err error) {
	if len(m.Payload) != 12 {
		return 0, 0, 0, fmt.Errorf("wire: bad %s message", m.ID)
	}
	p := m.Payload
	return binary.BigEndian.Uint32(p), binary.BigEndian.Uint32(p[4:]), binary.BigEndian.Uint32(p[8:]), nil
}

// ParsePiece parses a piece message. data aliases m.Payload.
func ParsePiece(m *Message) (index, begin uint32, data []byte, err error) {
	if len(m.Payload) < 8 {
		return 0, 0, nil, errors.New("wire: bad piece message")
	}
	return binary.BigEndian.Uint32(m.Payload), binary.BigEndian.Uint32(m.Payload[4:]), m.Payload[8:], nil
}
