package main

import (
	"strconv"
	"strings"
	"time"
)

// parseClock reads "HH:MM" as minutes after midnight.
func parseClock(s string) (int, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// inSchedule reports whether now falls in the alternative-speed window. A
// window that ends before it starts runs overnight and belongs to the day
// it started on.
func (s Settings) inSchedule(now time.Time) bool {
	if !s.Schedule {
		return false
	}
	from, ok1 := parseClock(s.ScheduleFrom)
	to, ok2 := parseClock(s.ScheduleTo)
	if !ok1 || !ok2 || from == to {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	day := int(now.Weekday())
	if from > to && cur < to { // the early-morning part of last night's window
		day = (day + 6) % 7
	}
	if len(s.ScheduleDays) == 7 && !s.ScheduleDays[day] {
		return false
	}
	if from < to {
		return cur >= from && cur < to
	}
	return cur >= from || cur < to
}

// altSpeedActive reports whether the alternative limits apply now.
func (s Settings) altSpeedActive(now time.Time) bool { return s.AltSpeed || s.inSchedule(now) }

// applyLimits sets the engine's limits for the current time.
func (a *App) applyLimits() {
	a.mu.Lock()
	s := a.settings
	a.mu.Unlock()
	if s.altSpeedActive(time.Now()) {
		a.client.SetRateLimits(kib(s.AltDownloadLimit), kib(s.AltUploadLimit))
	} else {
		a.client.SetRateLimits(kib(s.DownloadLimit), kib(s.UploadLimit))
	}
}

// SetAltSpeed switches the alternative speed limits on or off by hand.
func (a *App) SetAltSpeed(on bool) error {
	a.mu.Lock()
	s := a.settings
	s.AltSpeed = on
	a.mu.Unlock()
	if err := saveSettings(s); err != nil {
		return err
	}
	a.mu.Lock()
	a.settings.AltSpeed = on
	a.mu.Unlock()
	a.applyLimits()
	go a.emitTick()
	return nil
}
