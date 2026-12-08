package picker

import (
	"testing"

	"shard/engine/bitfield"
)

func full(n int) *bitfield.Bitfield {
	b := bitfield.New(n)
	for i := 0; i < n; i++ {
		b.Set(i)
	}
	return b
}

func TestRarestFirstAndCompletion(t *testing.T) {
	// 4 pieces of 2 blocks each (32 KiB), last piece 1 block.
	sizes := []int{2 * BlockSize, 2 * BlockSize, 2 * BlockSize, 100}
	p := New(4, func(i int) int { return sizes[i] })
	all := full(4)
	p.PeerBitfield(all, 1)
	p.PeerBitfield(all, 1)
	p.PeerLost(2) // piece 2 is now the rarest

	got := p.Pick(all, 2, nil)
	if len(got) != 2 || got[0].Piece != 2 || got[1].Piece != 2 {
		t.Fatalf("want both blocks of piece 2, got %+v", got)
	}
	if c, ok := p.Received(got[0]); c || !ok {
		t.Fatal("first block should not complete the piece")
	}
	if _, ok := p.Received(got[0]); ok {
		t.Fatal("duplicate block accepted")
	}
	if c, ok := p.Received(got[1]); !c || !ok {
		t.Fatal("second block should complete the piece")
	}
	p.SetHave(2)

	last := p.Pick(all, 10, nil)
	total := 0
	for _, b := range last {
		total += b.Length
		if b.Piece == 3 && b.Length != 100 {
			t.Fatalf("last piece block length %d", b.Length)
		}
	}
	if total != 6*BlockSize+100-2*BlockSize {
		t.Fatalf("picked %d bytes", total)
	}
}

func TestCancelledBlocksAreRepicked(t *testing.T) {
	p := New(1, func(int) int { return 2 * BlockSize })
	all := full(1)
	p.PeerBitfield(all, 1)
	got := p.Pick(all, 1, nil)
	p.Cancelled(got[0])
	again := p.Pick(all, 1, nil)
	if len(again) != 1 || again[0] != got[0] {
		t.Fatalf("cancelled block not re-picked: %+v", again)
	}
}

func TestEndgame(t *testing.T) {
	p := New(1, func(int) int { return BlockSize })
	all := full(1)
	p.PeerBitfield(all, 2)
	first := p.Pick(all, 5, nil)
	if len(first) != 1 {
		t.Fatalf("got %+v", first)
	}
	mine := map[Block]bool{first[0]: true}
	if dup := p.Pick(all, 5, func(b Block) bool { return mine[b] }); len(dup) != 0 {
		t.Fatal("endgame must not re-request a block from the same peer")
	}
	if dup := p.Pick(all, 5, func(Block) bool { return false }); len(dup) != 1 || dup[0] != first[0] {
		t.Fatalf("endgame duplicate: %+v", dup)
	}
}

func TestSequential(t *testing.T) {
	p := New(5, func(int) int { return BlockSize })
	p.Sequential = true
	all := full(5)
	p.PeerBitfield(all, 1)
	p.SetHave(0)
	if got := p.Pick(all, 2, nil); got[0].Piece != 1 || got[1].Piece != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestPriorities(t *testing.T) {
	p := New(6, func(int) int { return BlockSize })
	all := bitfield.New(6)
	for i := range 6 {
		all.Set(i)
		p.PeerHas(i)
	}
	p.PeerHas(1) // piece 1 is the most common
	p.SetPriorities([]int8{0, 1, 2, 0, 1, 2})
	var got []int
	for {
		bs := p.Pick(all, 1, nil)
		if len(bs) == 0 {
			break
		}
		got = append(got, bs[0].Piece)
		p.Received(bs[0])
		p.SetHave(bs[0].Piece)
	}
	// High (2, 5) before normal; within normal, rarer 4 before 1; skipped 0 and 3 never.
	if len(got) != 4 || got[2] != 4 || got[3] != 1 || (got[0]+got[1] != 7) {
		t.Fatalf("order = %v", got)
	}

	// Sequential within a class.
	q := New(4, func(int) int { return BlockSize })
	q.Sequential = true
	q.SetPriorities([]int8{1, 1, 2, 2})
	full := bitfield.New(4)
	for i := range 4 {
		full.Set(i)
	}
	if b := q.Pick(full, 1, nil); b[0].Piece != 2 {
		t.Fatalf("sequential high = %d", b[0].Piece)
	}
	// Making a started piece unwanted forgets it.
	q.SetPriorities([]int8{1, 1, 0, 2})
	if q.Pending(2) {
		t.Fatal("unwanted piece still pending")
	}
}
