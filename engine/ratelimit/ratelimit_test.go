package ratelimit

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestReaderRate(t *testing.T) {
	const rate = 512 << 10
	data := make([]byte, 1<<20)
	l := New(rate)
	start := time.Now()
	n, err := io.Copy(io.Discard, Reader{R: bytes.NewReader(data), L: l})
	el := time.Since(start)
	if err != nil || n != int64(len(data)) {
		t.Fatal(n, err)
	}
	// 1 MiB at 512 KiB/s, minus the 128 KiB burst: about 1.75 s.
	if el < 1500*time.Millisecond || el > 3*time.Second {
		t.Errorf("took %v", el)
	}
}

func TestWriterSharedAndUnlimited(t *testing.T) {
	l := New(256 << 10)
	start := time.Now()
	done := make(chan struct{})
	for range 2 { // two writers share one bucket
		go func() {
			_, _ = Writer{W: io.Discard, L: l}.Write(make([]byte, 256<<10))
			done <- struct{}{}
		}()
	}
	<-done
	<-done
	// 512 KiB at 256 KiB/s minus the 64 KiB burst: about 1.75 s.
	if el := time.Since(start); el < 1500*time.Millisecond || el > 3*time.Second {
		t.Errorf("shared limit took %v", el)
	}

	l.SetRate(0)
	start = time.Now()
	_, _ = Writer{W: io.Discard, L: l}.Write(make([]byte, 8<<20))
	if el := time.Since(start); el > 200*time.Millisecond {
		t.Errorf("unlimited write took %v", el)
	}
}

func TestWaitAbandoned(t *testing.T) {
	l := New(1024)
	quit := make(chan struct{})
	go func() { time.Sleep(50 * time.Millisecond); close(quit) }()
	start := time.Now()
	if l.Wait(1<<20, quit) {
		t.Fatal("wait should be abandoned")
	}
	if time.Since(start) > time.Second {
		t.Error("abandon too slow")
	}
}
