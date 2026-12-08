// Package ratelimit caps throughput with a token bucket shared by many
// connections. Callers take tokens after (reads) or before (writes) moving
// bytes; when the bucket is in debt they sleep it off, so the total across
// all connections stays near the rate.
package ratelimit

import (
	"errors"
	"io"
	"sync"
	"time"
)

// chunk is the largest single read or write while limited, so one
// connection can't take a whole second's budget in one go.
const chunk = 16 << 10

// ErrClosed is returned when a wait is abandoned because done was closed.
var ErrClosed = errors.New("ratelimit: closed")

type Limiter struct {
	mu     sync.Mutex
	rate   float64 // bytes per second; 0 = unlimited
	tokens float64
	last   time.Time
}

// New returns a limiter at bytesPerSec (0 = unlimited).
func New(bytesPerSec int64) *Limiter {
	l := &Limiter{}
	l.SetRate(bytesPerSec)
	return l
}

// SetRate changes the rate; it applies to waits that start afterwards.
func (l *Limiter) SetRate(bytesPerSec int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rate = float64(max(bytesPerSec, 0))
	l.tokens = min(l.tokens, l.burst())
	l.last = time.Now()
}

// Rate is the current rate in bytes per second (0 = unlimited).
func (l *Limiter) Rate() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return int64(l.rate)
}

// burst is how much may be saved up while idle: a quarter second, but at
// least a few chunks so small limits don't stutter.
func (l *Limiter) burst() float64 { return max(l.rate/4, 2*chunk) }

// Wait takes n tokens, sleeping while the bucket is in debt. It returns
// false if done closes first.
func (l *Limiter) Wait(n int, done <-chan struct{}) bool {
	l.mu.Lock()
	if l.rate <= 0 {
		l.mu.Unlock()
		return true
	}
	now := time.Now()
	l.tokens = min(l.tokens+now.Sub(l.last).Seconds()*l.rate, l.burst())
	l.last = now
	l.tokens -= float64(n)
	var d time.Duration
	if l.tokens < 0 {
		d = time.Duration(-l.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-done:
		return false
	}
}

// Reader limits reads from R. A nil L means unlimited.
type Reader struct {
	R    io.Reader
	L    *Limiter
	Done <-chan struct{}
}

func (r Reader) Read(p []byte) (int, error) {
	if r.L == nil {
		return r.R.Read(p)
	}
	if len(p) > chunk && r.L.Rate() > 0 {
		p = p[:chunk]
	}
	n, err := r.R.Read(p)
	if n > 0 && !r.L.Wait(n, r.Done) && err == nil {
		err = ErrClosed
	}
	return n, err
}

// Writer limits writes to W. A nil L means unlimited.
type Writer struct {
	W    io.Writer
	L    *Limiter
	Done <-chan struct{}
}

func (w Writer) Write(p []byte) (int, error) {
	if w.L == nil || w.L.Rate() <= 0 {
		return w.W.Write(p)
	}
	written := 0
	for len(p) > 0 {
		c := p[:min(len(p), chunk)]
		if !w.L.Wait(len(c), w.Done) {
			return written, ErrClosed
		}
		n, err := w.W.Write(c)
		written += n
		if err != nil {
			return written, err
		}
		p = p[n:]
	}
	return written, nil
}
