package main

import (
	"testing"
	"time"
)

func TestInSchedule(t *testing.T) {
	at := func(day time.Weekday, hh, mm int) time.Time {
		// 2026-12-06 is a Sunday.
		return time.Date(2026, 12, 6+int(day), hh, mm, 0, 0, time.Local)
	}
	night := Settings{Schedule: true, ScheduleFrom: "23:00", ScheduleTo: "07:00"}
	for _, c := range []struct {
		when time.Time
		want bool
	}{
		{at(time.Monday, 23, 30), true},
		{at(time.Tuesday, 6, 59), true},
		{at(time.Tuesday, 7, 0), false},
		{at(time.Tuesday, 12, 0), false},
	} {
		if got := night.inSchedule(c.when); got != c.want {
			t.Errorf("night %v: %v", c.when, got)
		}
	}
	// Weekdays only: Friday night's window runs into Saturday morning, but
	// Saturday night's does not start.
	wd := night
	wd.ScheduleDays = []bool{false, true, true, true, true, true, false}
	if !wd.inSchedule(at(time.Saturday, 3, 0)) {
		t.Error("Friday night window should cover Saturday 03:00")
	}
	if wd.inSchedule(at(time.Saturday, 23, 30)) || wd.inSchedule(at(time.Monday, 3, 0)) {
		t.Error("weekend window active")
	}
	day := Settings{Schedule: true, ScheduleFrom: "09:00", ScheduleTo: "17:30"}
	if !day.inSchedule(at(time.Wednesday, 17, 29)) || day.inSchedule(at(time.Wednesday, 17, 30)) {
		t.Error("day window edges")
	}
	if (Settings{ScheduleFrom: "09:00", ScheduleTo: "17:00"}).inSchedule(at(time.Wednesday, 10, 0)) {
		t.Error("schedule off but active")
	}
	if !(Settings{AltSpeed: true}).altSpeedActive(time.Now()) {
		t.Error("manual alt speed")
	}
}
