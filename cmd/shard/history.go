package main

// historyLen is how many one-second samples the speed graph keeps.
const historyLen = 300

// ring keeps the last historyLen speed samples.
type ring struct {
	down, up [historyLen]float64
	next     int
	n        int
}

func (r *ring) push(down, up float64) {
	r.down[r.next], r.up[r.next] = down, up
	r.next = (r.next + 1) % historyLen
	r.n = min(r.n+1, historyLen)
}

// Series is a speed history, oldest sample first.
type Series struct {
	Down []float64 `json:"down"`
	Up   []float64 `json:"up"`
}

func (r *ring) series() Series {
	s := Series{Down: make([]float64, r.n), Up: make([]float64, r.n)}
	start := (r.next - r.n + historyLen) % historyLen
	for i := 0; i < r.n; i++ {
		j := (start + i) % historyLen
		s.Down[i], s.Up[i] = r.down[j], r.up[j]
	}
	return s
}
