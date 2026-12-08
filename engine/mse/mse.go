// Package mse implements Message Stream Encryption (the "PE" protocol):
// a Diffie-Hellman exchange that obfuscates a BitTorrent connection with
// RC4. It hides traffic from naive shaping; it is not real security.
package mse

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rc4"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
)

// Method is a crypto method bit field: what one side provides or selects.
type Method uint32

const (
	Plaintext Method = 1
	RC4       Method = 2
)

var (
	prime, _ = new(big.Int).SetString("FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A63A36210000000000090563", 16)
	gen      = big.NewInt(2)

	ErrNotMSE   = errors.New("mse: handshake not found (peer does not speak MSE)")
	ErrNoMethod = errors.New("mse: no acceptable crypto method")
	ErrUnknown  = errors.New("mse: unknown torrent")
)

const (
	keyLen = 96
	maxPad = 512
)

// Conn is a connection after the handshake. Reads come from the buffered
// stream (and any initial payload first); RC4 applies only if selected.
type Conn struct {
	net.Conn
	Method Method
	pre    []byte // initial payload received in the handshake, already decrypted
	r      io.Reader
	enc    *rc4.Cipher // nil when plaintext
	dec    *rc4.Cipher
	wbuf   []byte
}

func (c *Conn) Read(p []byte) (int, error) {
	if len(c.pre) > 0 {
		n := copy(p, c.pre)
		c.pre = c.pre[n:]
		return n, nil
	}
	n, err := c.r.Read(p)
	if c.dec != nil && n > 0 {
		c.dec.XORKeyStream(p[:n], p[:n])
	}
	return n, err
}

func (c *Conn) Write(p []byte) (int, error) {
	if c.enc == nil {
		return c.Conn.Write(p)
	}
	if cap(c.wbuf) < len(p) {
		c.wbuf = make([]byte, len(p))
	}
	b := c.wbuf[:len(p)]
	c.enc.XORKeyStream(b, p)
	return c.Conn.Write(b)
}

// ---- crypto helpers ----

func hashOf(parts ...[]byte) [20]byte {
	h := sha1.New()
	for _, p := range parts {
		h.Write(p)
	}
	return [20]byte(h.Sum(nil))
}

func newRC4(name string, s []byte, skey [20]byte) *rc4.Cipher {
	k := hashOf([]byte(name), s, skey[:])
	c, _ := rc4.NewCipher(k[:])
	var discard [1024]byte
	c.XORKeyStream(discard[:], discard[:])
	return c
}

func keyPair() (priv *big.Int, pub []byte, err error) {
	x := make([]byte, 20)
	if _, err := rand.Read(x); err != nil {
		return nil, nil, err
	}
	priv = new(big.Int).SetBytes(x)
	pub = new(big.Int).Exp(gen, priv, prime).FillBytes(make([]byte, keyLen))
	return priv, pub, nil
}

func secret(priv *big.Int, theirPub []byte) []byte {
	y := new(big.Int).SetBytes(theirPub)
	return new(big.Int).Exp(y, priv, prime).FillBytes(make([]byte, keyLen))
}

func pad() []byte {
	var n [2]byte
	rand.Read(n[:])
	p := make([]byte, int(binary.BigEndian.Uint16(n[:]))%129) // 0–128 of the allowed 512
	rand.Read(p)
	return p
}

// sync reads until pattern appears, within at most max bytes before it.
func sync(r *bufio.Reader, pattern []byte, max int) error {
	var win []byte
	for len(win) < max+len(pattern) {
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		win = append(win, b)
		if bytes.HasSuffix(win, pattern) {
			return nil
		}
	}
	return ErrNotMSE
}

// ---- initiator ----

// Initiate runs the outgoing side. skey is the torrent's info hash,
// provide the methods offered, and ia the initial payload (usually our
// BitTorrent handshake), sent encrypted with the handshake.
func Initiate(conn net.Conn, skey [20]byte, provide Method, ia []byte) (*Conn, error) {
	priv, pub, err := keyPair()
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(pub, pad()...)); err != nil {
		return nil, err
	}
	r := bufio.NewReaderSize(conn, 4096)
	yb := make([]byte, keyLen)
	if _, err := io.ReadFull(r, yb); err != nil {
		return nil, ErrNotMSE
	}
	s := secret(priv, yb)
	enc, dec := newRC4("keyA", s, skey), newRC4("keyB", s, skey)

	// Step 3: req1, req2^req3, then encrypted VC, provide, PadC, IA.
	req1 := hashOf([]byte("req1"), s)
	req2, req3 := hashOf([]byte("req2"), skey[:]), hashOf([]byte("req3"), s)
	var x [20]byte
	for i := range x {
		x[i] = req2[i] ^ req3[i]
	}
	padC := pad()
	plain := make([]byte, 0, 8+4+2+len(padC)+2+len(ia))
	plain = append(plain, make([]byte, 8)...)
	plain = binary.BigEndian.AppendUint32(plain, uint32(provide))
	plain = binary.BigEndian.AppendUint16(plain, uint16(len(padC)))
	plain = append(plain, padC...)
	plain = binary.BigEndian.AppendUint16(plain, uint16(len(ia)))
	plain = append(plain, ia...)
	enc.XORKeyStream(plain, plain)
	msg := append(append(req1[:], x[:]...), plain...)
	if _, err := conn.Write(msg); err != nil {
		return nil, err
	}

	// Step 4: find B's encrypted VC after PadB, then crypto_select and PadD.
	vc := make([]byte, 8)
	dec.XORKeyStream(vc, vc)
	if err := sync(r, vc, maxPad); err != nil {
		return nil, err
	}
	var hdr [6]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	dec.XORKeyStream(hdr[:], hdr[:])
	sel := Method(binary.BigEndian.Uint32(hdr[:]))
	if n := int(binary.BigEndian.Uint16(hdr[4:])); n > maxPad {
		return nil, errors.New("mse: padD too long")
	} else if _, err := io.CopyN(io.Discard, decReader{r, dec}, int64(n)); err != nil {
		return nil, err
	}
	c := &Conn{Conn: conn, Method: sel, r: r}
	switch {
	case sel == RC4 && provide&RC4 != 0:
		c.enc, c.dec = enc, dec
	case sel == Plaintext && provide&Plaintext != 0:
	default:
		return nil, ErrNoMethod
	}
	return c, nil
}

// decReader decrypts as it reads (for skipping encrypted padding).
type decReader struct {
	r io.Reader
	c *rc4.Cipher
}

func (d decReader) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	d.c.XORKeyStream(p[:n], p[:n])
	return n, err
}

// ---- receiver ----

// Accept runs the incoming side on a connection whose first bytes are not
// a plaintext BitTorrent handshake. skeyFor maps HASH('req2', infohash) to
// the info hash of a torrent we have; choose picks a method from those
// provided (0 = refuse). It returns the info hash and the initial payload,
// which the returned Conn also yields first when read.
func Accept(conn net.Conn, r *bufio.Reader, skeyFor func([20]byte) ([20]byte, bool), choose func(Method) Method) (*Conn, [20]byte, []byte, error) {
	var none [20]byte
	ya := make([]byte, keyLen)
	if _, err := io.ReadFull(r, ya); err != nil {
		return nil, none, nil, err
	}
	priv, pub, err := keyPair()
	if err != nil {
		return nil, none, nil, err
	}
	if _, err := conn.Write(append(pub, pad()...)); err != nil {
		return nil, none, nil, err
	}
	s := secret(priv, ya)
	req1 := hashOf([]byte("req1"), s)
	if err := sync(r, req1[:], maxPad); err != nil {
		return nil, none, nil, err
	}
	var x [20]byte
	if _, err := io.ReadFull(r, x[:]); err != nil {
		return nil, none, nil, err
	}
	req3 := hashOf([]byte("req3"), s)
	for i := range x {
		x[i] ^= req3[i]
	}
	skey, ok := skeyFor(x)
	if !ok {
		return nil, none, nil, ErrUnknown
	}
	dec, enc := newRC4("keyA", s, skey), newRC4("keyB", s, skey)
	dr := decReader{r, dec}

	var hdr [14]byte // VC, provide, len(PadC)
	if _, err := io.ReadFull(dr, hdr[:]); err != nil {
		return nil, none, nil, err
	}
	if !bytes.Equal(hdr[:8], make([]byte, 8)) {
		return nil, none, nil, errors.New("mse: bad verification constant")
	}
	provided := Method(binary.BigEndian.Uint32(hdr[8:]))
	padLen := int(binary.BigEndian.Uint16(hdr[12:]))
	if padLen > maxPad {
		return nil, none, nil, errors.New("mse: padC too long")
	}
	if _, err := io.CopyN(io.Discard, dr, int64(padLen)); err != nil {
		return nil, none, nil, err
	}
	var l [2]byte
	if _, err := io.ReadFull(dr, l[:]); err != nil {
		return nil, none, nil, err
	}
	ia := make([]byte, binary.BigEndian.Uint16(l[:]))
	if _, err := io.ReadFull(dr, ia); err != nil {
		return nil, none, nil, err
	}
	sel := choose(provided)
	if sel != RC4 && sel != Plaintext || provided&sel == 0 {
		return nil, none, nil, ErrNoMethod
	}

	padD := pad()
	out := make([]byte, 0, 14+len(padD))
	out = append(out, make([]byte, 8)...)
	out = binary.BigEndian.AppendUint32(out, uint32(sel))
	out = binary.BigEndian.AppendUint16(out, uint16(len(padD)))
	out = append(out, padD...)
	enc.XORKeyStream(out, out)
	if _, err := conn.Write(out); err != nil {
		return nil, none, nil, err
	}
	c := &Conn{Conn: conn, Method: sel, r: r, pre: ia}
	if sel == RC4 {
		c.enc, c.dec = enc, dec
	}
	return c, skey, ia, nil
}

// SKeyHash is HASH('req2', infohash), how a receiver recognises the torrent.
func SKeyHash(ih [20]byte) [20]byte { return hashOf([]byte("req2"), ih[:]) }
