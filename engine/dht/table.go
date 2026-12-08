package dht

import (
	"math/bits"
	"net/netip"
	"sort"
	"time"
)

// K is the bucket size and the number of closest nodes a lookup converges on.
const K = 8

type node struct {
	id    [20]byte
	addr  netip.AddrPort
	seen  time.Time
	fails int
}

// table is a simplified Kademlia routing table: 160 fixed buckets indexed
// by the length of the common prefix with our ID, K nodes each.
type table struct {
	self    [20]byte
	buckets [160][]*node
}

func (t *table) bucketIndex(id [20]byte) int {
	for i := 0; i < 20; i++ {
		if x := t.self[i] ^ id[i]; x != 0 {
			return i*8 + bits.LeadingZeros8(x)
		}
	}
	return -1 // our own ID
}

// add records a node. verified nodes (ones that answered a query) may
// replace failing or stale entries; unverified ones only fill free space.
func (t *table) add(id [20]byte, addr netip.AddrPort, verified bool) {
	b := t.bucketIndex(id)
	if b < 0 || !addr.Addr().Is4() || addr.Port() == 0 {
		return
	}
	now := time.Now()
	bucket := t.buckets[b]
	for _, n := range bucket {
		if n.id == id {
			if n.addr == addr && verified {
				n.seen, n.fails = now, 0
			}
			return
		}
	}
	nn := &node{id: id, addr: addr, seen: now}
	if len(bucket) < K {
		t.buckets[b] = append(bucket, nn)
		return
	}
	if !verified {
		return
	}
	worst := -1
	for i, n := range bucket {
		if n.fails >= 2 || now.Sub(n.seen) > 15*time.Minute {
			if worst < 0 || n.fails > bucket[worst].fails || n.seen.Before(bucket[worst].seen) {
				worst = i
			}
		}
	}
	if worst >= 0 {
		bucket[worst] = nn
	}
}

// failed notes a query to addr that timed out; repeat offenders are dropped.
func (t *table) failed(addr netip.AddrPort) {
	for b, bucket := range t.buckets {
		for i, n := range bucket {
			if n.addr == addr {
				n.fails++
				if n.fails >= 5 {
					t.buckets[b] = append(bucket[:i], bucket[i+1:]...)
				}
				return
			}
		}
	}
}

// closest returns up to n healthy nodes ordered by XOR distance to target.
func (t *table) closest(target [20]byte, n int) []*node {
	var all []*node
	for _, bucket := range t.buckets {
		for _, nd := range bucket {
			if nd.fails < 3 {
				all = append(all, nd)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return closer(target, all[i].id, all[j].id) })
	if len(all) > n {
		all = all[:n]
	}
	return all
}

func (t *table) size() int {
	n := 0
	for _, b := range t.buckets {
		n += len(b)
	}
	return n
}

func (t *table) addrs() []netip.AddrPort {
	var out []netip.AddrPort
	for _, b := range t.buckets {
		for _, n := range b {
			if n.fails < 2 {
				out = append(out, n.addr)
			}
		}
	}
	return out
}

// closer reports whether a is closer to target than b.
func closer(target, a, b [20]byte) bool {
	for i := 0; i < 20; i++ {
		da, db := a[i]^target[i], b[i]^target[i]
		if da != db {
			return da < db
		}
	}
	return false
}
