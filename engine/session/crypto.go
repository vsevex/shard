package session

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"shard/engine/mse"
	"shard/engine/wire"
)

// Encryption is the MSE/PE policy.
type Encryption int32

const (
	// EncryptionPrefer tries MSE first on outgoing connections and falls
	// back to plaintext; incoming connections may use either.
	EncryptionPrefer Encryption = iota
	// EncryptionRequire only talks RC4-encrypted MSE.
	EncryptionRequire
	// EncryptionOff never uses MSE.
	EncryptionOff
)

func (e Encryption) String() string {
	return [...]string{"prefer", "require", "off"}[e]
}

// SetEncryption changes the policy for new connections.
func (c *Client) SetEncryption(e Encryption) { c.encryption.Store(int32(e)) }

func (c *Client) Encryption() Encryption { return Encryption(c.encryption.Load()) }

var errPlainRefused = errors.New("plaintext connection refused: encryption required")

const (
	// dialTimeout bounds the TCP connect. Most addresses in a big public
	// swarm are dead or behind NAT, and every attempt holds one of the
	// maxHalfOpen slots, so failing fast is what keeps new peers coming.
	dialTimeout = 5 * time.Second
	// mseTimeout bounds the encrypted handshake. A peer that doesn't speak
	// MSE often just stays silent; with "prefer" we then retry in the clear.
	mseTimeout       = 6 * time.Second
	handshakeTimeout = 20 * time.Second
)

// dialHandshake connects to a peer and exchanges BitTorrent handshakes,
// through MSE when the policy asks for it. The returned conn still has a
// deadline set.
func (c *Client) dialHandshake(ctx context.Context, addr netip.AddrPort, ih [20]byte) (net.Conn, wire.Handshake, error) {
	mode := c.Encryption()
	if mode != EncryptionOff {
		provide := mse.RC4 | mse.Plaintext
		if mode == EncryptionRequire {
			provide = mse.RC4
		}
		raw, err := c.dialPeer(ctx, addr)
		if err != nil {
			return nil, wire.Handshake{}, err
		}
		if mode == EncryptionPrefer {
			_ = raw.SetDeadline(time.Now().Add(mseTimeout))
		}
		var ia bytes.Buffer
		_ = wire.WriteHandshake(&ia, c.handshake(ih))
		mc, err := mse.Initiate(raw, ih, provide, ia.Bytes())
		if err == nil {
			_ = raw.SetDeadline(time.Now().Add(handshakeTimeout))
			hs, err := wire.ReadHandshake(mc)
			if err != nil {
				raw.Close()
				return nil, hs, err
			}
			return mc, hs, nil
		}
		raw.Close()
		if mode == EncryptionRequire || ctx.Err() != nil {
			return nil, wire.Handshake{}, err
		}
		// Prefer: the peer may not speak MSE; try again in the clear.
	}
	raw, err := c.dialPeer(ctx, addr)
	if err != nil {
		return nil, wire.Handshake{}, err
	}
	var hs wire.Handshake
	if err = wire.WriteHandshake(raw, c.handshake(ih)); err == nil {
		hs, err = wire.ReadHandshake(raw)
	}
	if err != nil {
		raw.Close()
		return nil, hs, err
	}
	return raw, hs, nil
}

func (c *Client) dialPeer(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	if c.cfg.BindAddr.IsValid() {
		d.LocalAddr = &net.TCPAddr{IP: c.cfg.BindAddr.AsSlice()}
	}
	conn, err := d.DialContext(ctx, "tcp", addr.String())
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	return conn, nil
}

// bufConn reads through a bufio.Reader that already holds peeked bytes.
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// acceptHandshake reads an incoming peer's handshake, plain or MSE, as the
// policy allows. The caller replies through the returned conn.
func (c *Client) acceptHandshake(raw net.Conn) (net.Conn, wire.Handshake, error) {
	mode := c.Encryption()
	br := bufio.NewReaderSize(raw, 4096)
	first, err := br.Peek(20)
	if err != nil {
		return nil, wire.Handshake{}, err
	}
	if first[0] == 19 && string(first[1:20]) == "BitTorrent protocol" {
		if mode == EncryptionRequire {
			return nil, wire.Handshake{}, errPlainRefused
		}
		conn := &bufConn{raw, br}
		hs, err := wire.ReadHandshake(conn)
		return conn, hs, err
	}
	if mode == EncryptionOff {
		return nil, wire.Handshake{}, mse.ErrNotMSE
	}
	byHash := map[[20]byte][20]byte{}
	c.mu.Lock()
	for ih := range c.torrents {
		byHash[mse.SKeyHash(ih)] = ih
	}
	c.mu.Unlock()
	mc, skey, _, err := mse.Accept(raw, br, func(h [20]byte) ([20]byte, bool) {
		ih, ok := byHash[h]
		return ih, ok
	}, func(p mse.Method) mse.Method {
		switch {
		case p&mse.RC4 != 0:
			return mse.RC4
		case mode != EncryptionRequire:
			return mse.Plaintext
		}
		return 0
	})
	if err != nil {
		return nil, wire.Handshake{}, err
	}
	hs, err := wire.ReadHandshake(mc)
	if err == nil && hs.InfoHash != skey {
		err = errors.New("mse: handshake for a different torrent")
	}
	return mc, hs, err
}

func encrypted(conn net.Conn) bool {
	mc, ok := conn.(*mse.Conn)
	return ok && mc.Method == mse.RC4
}
