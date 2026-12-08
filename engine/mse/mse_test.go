package mse

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
)

// tcpPair returns two ends of a loopback TCP connection (net.Pipe has no
// buffering, which the handshake relies on like any real socket).
func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ch := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); ch <- c }()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-ch
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func handshake(t *testing.T, provide Method, choose func(Method) Method) (a, b *Conn, ia []byte, errA, errB error) {
	t.Helper()
	ca, cb := tcpPair(t)
	ih := [20]byte{7, 7, 7}
	type res struct {
		c   *Conn
		ia  []byte
		err error
	}
	done := make(chan res, 1)
	go func() {
		c, sk, ia, err := Accept(cb, bufio.NewReader(cb), func(h [20]byte) ([20]byte, bool) {
			return ih, h == SKeyHash(ih)
		}, choose)
		if err == nil && sk != ih {
			t.Error("wrong skey")
		}
		if err != nil {
			cb.Close()
		}
		done <- res{c, ia, err}
	}()
	a, errA = Initiate(ca, ih, provide, []byte("hello initial payload"))
	if errA != nil {
		ca.Close()
	}
	r := <-done
	return a, r.c, r.ia, errA, r.err
}

func roundTrip(t *testing.T, a, b *Conn) {
	t.Helper()
	ia := make([]byte, len("hello initial payload"))
	if _, err := io.ReadFull(b, ia); err != nil || string(ia) != "hello initial payload" {
		t.Fatalf("initial payload %q %v", ia, err)
	}
	msg := bytes.Repeat([]byte("piece data "), 5000)
	go func() { _, _ = a.Write(msg); _, _ = b.Write([]byte("back")) }()
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(b, got); err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("a->b: %v", err)
	}
	back := make([]byte, 4)
	if _, err := io.ReadFull(a, back); err != nil || string(back) != "back" {
		t.Fatalf("b->a: %q %v", back, err)
	}
}

func TestRC4(t *testing.T) {
	a, b, ia, errA, errB := handshake(t, RC4|Plaintext, func(p Method) Method { return RC4 })
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if string(ia) != "hello initial payload" || a.Method != RC4 || b.Method != RC4 {
		t.Fatalf("ia=%q methods %d %d", ia, a.Method, b.Method)
	}
	roundTrip(t, a, b)
}

func TestPlaintextSelected(t *testing.T) {
	a, b, _, errA, errB := handshake(t, RC4|Plaintext, func(p Method) Method { return Plaintext })
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a.enc != nil || b.enc != nil {
		t.Fatal("plaintext selected but still encrypting")
	}
	roundTrip(t, a, b)
}

func TestRefused(t *testing.T) {
	_, _, _, errA, errB := handshake(t, Plaintext, func(p Method) Method {
		if p&RC4 == 0 {
			return 0 // "require encryption" receiver
		}
		return RC4
	})
	if errB != ErrNoMethod || errA == nil {
		t.Fatal(errA, errB)
	}
}

// A peer that answers with a plain BitTorrent handshake is not MSE.
func TestNotMSE(t *testing.T) {
	ca, cb := tcpPair(t)
	go func() {
		_, _ = io.CopyN(io.Discard, cb, 96)
		_, _ = cb.Write(append([]byte("\x13BitTorrent protocol"), make([]byte, 600)...))
		cb.Close()
	}()
	if _, err := Initiate(ca, [20]byte{}, RC4, nil); err == nil {
		t.Fatal("expected failure")
	}
}

func TestUnknownTorrent(t *testing.T) {
	ca, cb := tcpPair(t)
	go func() { _, _ = Initiate(ca, [20]byte{1}, RC4, nil) }()
	_, _, _, err := Accept(cb, bufio.NewReader(cb), func([20]byte) ([20]byte, bool) { return [20]byte{}, false },
		func(Method) Method { return RC4 })
	if err != ErrUnknown {
		t.Fatal(err)
	}
	ca.Close()
	cb.Close()
}

func TestInitialPayloadServedFirst(t *testing.T) {
	a, b, _, errA, errB := handshake(t, RC4, func(Method) Method { return RC4 })
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	go func() { _, _ = a.Write([]byte(" and then the stream")) }()
	want := "hello initial payload and then the stream"
	got := make([]byte, len(want))
	if _, err := io.ReadFull(b, got); err != nil || string(got) != want {
		t.Fatalf("%q %v", got, err)
	}
}
