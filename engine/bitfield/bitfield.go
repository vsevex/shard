// Package bitfield is a fixed-size bitset in BitTorrent wire order
// (bit 0 is the high bit of the first byte).
package bitfield

import (
	"fmt"
	"math/bits"
)

type Bitfield struct {
	b []byte
	n int
}

// New returns an empty bitfield of n bits.
func New(n int) *Bitfield {
	return &Bitfield{b: make([]byte, (n+7)/8), n: n}
}

// FromBytes copies a wire bitfield for n bits. Spare bits in the last byte
// are cleared.
func FromBytes(b []byte, n int) (*Bitfield, error) {
	if len(b) != (n+7)/8 {
		return nil, fmt.Errorf("bitfield: got %d bytes for %d bits", len(b), n)
	}
	bf := &Bitfield{b: append([]byte(nil), b...), n: n}
	if r := n % 8; r != 0 {
		bf.b[len(bf.b)-1] &= byte(0xFF << (8 - r))
	}
	return bf, nil
}

func (f *Bitfield) Len() int { return f.n }

func (f *Bitfield) Has(i int) bool {
	if i < 0 || i >= f.n {
		return false
	}
	return f.b[i/8]&(0x80>>(i%8)) != 0
}

func (f *Bitfield) Set(i int) {
	if i >= 0 && i < f.n {
		f.b[i/8] |= 0x80 >> (i % 8)
	}
}

func (f *Bitfield) Clear(i int) {
	if i >= 0 && i < f.n {
		f.b[i/8] &^= 0x80 >> (i % 8)
	}
}

func (f *Bitfield) Count() int {
	c := 0
	for _, x := range f.b {
		c += bits.OnesCount8(x)
	}
	return c
}

func (f *Bitfield) All() bool { return f.Count() == f.n }

// Bytes returns a copy in wire format.
func (f *Bitfield) Bytes() []byte { return append([]byte(nil), f.b...) }

func (f *Bitfield) Clone() *Bitfield { return &Bitfield{b: f.Bytes(), n: f.n} }
