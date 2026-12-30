package sla

import (
	"testing"
	"time"
)

func terms(source string, hours float64, zone string) Terms {
	target := time.Duration(hours * float64(time.Hour))
	return Terms{Source: source, Schedule: weekday9to5(zone), Target: &target}
}

func is(t *testing.T, what string, got *time.Time, want string) {
	t.Helper()
	if (got == nil) != (want == "") || (got != nil && !got.Equal(utc(want))) {
		t.Errorf("%s = %v, want %q", what, got, want)
	}
}

func TestClockCountsOfficeTime(t *testing.T) {
	t.Parallel()
	// Friday 16:00, for four hours: one on Friday, three on Monday.
	c := start(FirstReply, terms("standard", 4, "UTC"), utc("2026-03-06T16:00:00Z"))
	is(t, "warns", c.Warns, "2026-03-09T11:00:00Z")
	is(t, "ends", c.Ends, "2026-03-09T12:00:00Z")
	c.end(Met, utc("2026-03-09T12:00:00Z"))
	if c.Result != Met || c.Used != 4*time.Hour {
		t.Errorf("in the last moment: %s after %v", c.Result, c.Used)
	}
	late := start(FirstReply, terms("standard", 4, "UTC"), utc("2026-03-06T16:00:00Z"))
	late.end(Cancelled, utc("2026-03-09T12:00:01Z"))
	if late.Result != Missed {
		t.Errorf("after it: %s", late.Result)
	}
	is(t, "missed at", late.MissedAt, "2026-03-09T12:00:00Z")
}

func TestClockPauses(t *testing.T) {
	t.Parallel()
	c := start(Closing, terms("standard", 4, "UTC"), utc("2026-03-09T09:00:00Z"))
	c.pause(utc("2026-03-09T10:00:00Z"))
	is(t, "ends while paused", c.Ends, "")
	c.pause(utc("2026-03-09T11:00:00Z")) // twice is once
	c.resume(utc("2026-03-10T09:00:00Z"))
	c.resume(utc("2026-03-10T10:00:00Z"))
	is(t, "ends", c.Ends, "2026-03-10T12:00:00Z")
	// What is missed doesn't pause, and stays missed.
	c.pause(utc("2026-03-10T13:00:00Z"))
	is(t, "missed at", c.MissedAt, "2026-03-10T12:00:00Z")
	is(t, "due", c.Ends, "2026-03-10T12:00:00Z")
	c.move(terms("7", 40, "UTC"), utc("2026-03-10T13:00:00Z"))
	is(t, "due after moving", c.Ends, "2026-03-10T12:00:00Z")

	// Paused at night, it goes on in the morning.
	night := start(Closing, terms("standard", 4, "UTC"), utc("2026-03-09T20:00:00Z"))
	night.pause(utc("2026-03-09T23:00:00Z"))
	if night.Used != 0 {
		t.Errorf("a night counted: %v", night.Used)
	}
}

func TestClockMoves(t *testing.T) {
	t.Parallel()
	monday := utc("2026-03-09T09:00:00Z")
	c := start(FirstReply, terms("standard", 4, "UTC"), monday)
	c.move(terms("standard", 1, "UTC"), monday.Add(2*time.Hour))
	is(t, "the same source", c.Ends, "2026-03-09T13:00:00Z")
	// Two hours are used. In New York it is 7:00, and the other six begin at 9:00.
	c.move(terms("7", 8, "America/New_York"), monday.Add(2*time.Hour))
	is(t, "ends", c.Ends, "2026-03-09T19:00:00Z")

	// Without a target until now: the time since the customer wrote counts.
	none := start(FirstReply, Terms{}, monday)
	is(t, "without a target", none.Ends, "")
	none.move(terms("7", 4, "UTC"), monday.Add(time.Hour))
	is(t, "ends", none.Ends, "2026-03-09T13:00:00Z")
	none.move(Terms{Source: "8"}, monday.Add(2*time.Hour))
	is(t, "to a team without targets", none.Ends, "")
	none.move(terms("7", 4, "UTC"), monday.Add(3*time.Hour))
	is(t, "and back", none.Ends, "2026-03-09T13:00:00Z")

	// But not what was a pause.
	paused := start(Closing, Terms{}, monday)
	paused.pause(monday.Add(time.Hour))
	paused.move(terms("7", 4, "UTC"), monday.Add(5*time.Hour))
	is(t, "still paused", paused.Ends, "")
	paused.resume(monday.Add(6 * time.Hour))
	is(t, "ends", paused.Ends, "2026-03-10T11:00:00Z")
}
