package session

import (
	"context"
	"net/netip"
	"time"

	"shard/engine/tracker"
)

// DHT lookup cadence: every dhtInterval normally, sooner while short of
// peers, and after dhtRetry if a lookup found nobody.
var (
	dhtInterval = 15 * time.Minute
	dhtBusy     = 5 * time.Minute
	dhtRetry    = 30 * time.Second
)

// AddTrackers adds tracker URLs (each as its own tier) and, if the torrent
// is running, starts announcing to them right away.
func (t *Torrent) AddTrackers(urls []string) {
	t.mu.Lock()
	existing := map[string]bool{}
	for _, tier := range t.tiers {
		for _, u := range tier {
			existing[u] = true
		}
	}
	var added []string
	for _, u := range urls {
		if u == "" || existing[u] {
			continue
		}
		existing[u] = true
		t.tiers = append(t.tiers, []string{u})
		added = append(added, u)
	}
	// A run that is still checking picks the new trackers up when it starts transferring.
	if t.active && t.running() {
		for _, u := range added {
			t.trackers[u] = &TrackerStatus{URL: u}
			t.wg.Add(1)
			go t.announceLoop(u)
		}
	}
	t.mu.Unlock()
	if len(added) > 0 {
		t.saveResume()
	}
}

func (t *Torrent) announceRequest(ev tracker.Event) tracker.Request {
	t.mu.Lock()
	defer t.mu.Unlock()
	left := int64(1) // metadata unknown: anything but 0, which means "seeder"
	if t.info != nil {
		left = t.leftLocked()
	}
	return tracker.Request{
		InfoHash:   t.ih,
		PeerID:     t.c.peerID,
		Port:       t.c.announcePort(),
		Uploaded:   t.uploaded,
		Downloaded: t.downloaded,
		Left:       left,
		Event:      ev,
		NumWant:    100,
		Key:        t.c.key,
	}
}

func (t *Torrent) announceLoop(url string) {
	defer t.wg.Done()
	event := tracker.EventStarted
	var doneCh <-chan struct{} = t.done
	t.mu.Lock()
	if t.state == StateSeeding || t.info == nil {
		doneCh = nil // already complete (or a magnet run): never send "completed" from this run
	}
	t.mu.Unlock()

	announced := false
	failures := 0
	for {
		ctx, cancel := context.WithTimeout(t.ctx, 45*time.Second)
		resp, err := tracker.Announce(ctx, url, t.announceRequest(event))
		cancel()

		var wait time.Duration
		t.mu.Lock()
		st := t.trackers[url]
		if err != nil {
			failures++
			wait = min(time.Duration(30<<min(failures-1, 6))*time.Second, 30*time.Minute)
			st.Err = err.Error()
		} else {
			announced = true
			failures = 0
			event = tracker.EventNone
			wait = resp.Interval
			if wait <= 0 {
				wait = 30 * time.Minute
			}
			wait = min(max(wait, resp.MinInterval, time.Minute), time.Hour)
			st.Err, st.Peers, st.Seeders, st.Leechers = "", len(resp.Peers), resp.Seeders, resp.Leechers
		}
		st.Next = time.Now().Add(wait)
		t.mu.Unlock()

		if err != nil {
			if t.ctx.Err() == nil {
				t.log.Debug("announce failed", "tracker", url, "err", err)
			}
		} else {
			t.log.Debug("announced", "tracker", url, "peers", len(resp.Peers), "seeders", resp.Seeders, "leechers", resp.Leechers)
			t.AddPeers(resp.Peers)
		}

		timer := time.NewTimer(wait)
		select {
		case <-t.ctx.Done():
			timer.Stop()
			if announced {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_, _ = tracker.Announce(ctx, url, t.announceRequest(tracker.EventStopped))
				cancel()
			}
			return
		case <-timer.C:
		case <-doneCh:
			timer.Stop()
			doneCh = nil
			event = tracker.EventCompleted
		}
	}
}

// dhtLoop finds peers through the DHT and announces us there.
func (t *Torrent) dhtLoop() {
	defer t.wg.Done()
	d := t.c.dht
	for {
		ctx, cancel := context.WithTimeout(t.ctx, time.Minute)
		found := 0
		d.GetPeers(ctx, t.ih, int(t.c.announcePort()), func(ps []netip.AddrPort) {
			found += len(ps)
			t.AddPeers(ps)
		})
		cancel()
		if t.ctx.Err() != nil {
			return
		}
		t.mu.Lock()
		hungry := len(t.peers) < 10 && t.state != StateSeeding
		t.mu.Unlock()
		t.log.Debug("dht lookup done", "peers", found, "nodes", d.Size())
		wait := dhtInterval
		switch {
		case found == 0:
			wait = dhtRetry
		case hungry:
			wait = dhtBusy
		}
		timer := time.NewTimer(wait)
		select {
		case <-t.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
