// Package reports counts conversations: how many come in, how long customers wait, and who
// has how many. Every number is about conversations that the reader could open.
package reports

import (
	"regexp"
	"time"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

// maxDays is a year with some room, so that a report stays fast.
const maxDays = 400

// span is from one moment until just before another.
type span struct{ from, to time.Time }

func (s span) has(t time.Time) bool { return !t.Before(s.from) && t.Before(s.to) }

// period is what a report is about.
type period struct {
	// days are such as 2027-01-31, and starts when each begins.
	days   []string
	starts []time.Time
	now    span
	// before is as long, and ends at the same time of day.
	before span
}

var zoneName = regexp.MustCompile(`^[A-Za-z0-9+_-]+(/[A-Za-z0-9+_-]+)*$`)

// readPeriod reads the days from and to, in the time zone of the reader. Today ends now, and
// there are no later days.
func readPeriod(q *httpapi.Query, now time.Time) period {
	const wrongDay = "It must be a day, such as 2027-01-31."
	wrong := map[string]string{}
	day, err := time.Parse(time.DateOnly, q.Text("from"))
	if err != nil || day.Year() < 1970 {
		wrong["from"] = wrongDay
	}
	end, err := time.Parse(time.DateOnly, q.Text("to"))
	if err != nil {
		wrong["to"] = wrongDay
	}
	name := q.Text("timeZone")
	zone, err := time.LoadLocation(name)
	if err != nil || !zoneName.MatchString(name) || name == "Local" {
		wrong["timeZone"] = "It must be a time zone, such as Europe/Berlin."
	}
	switch {
	case len(wrong) > 0:
	case end.Before(day):
		wrong["to"] = "The last day must not be before the first."
	case !end.Before(day.AddDate(0, 0, maxDays)):
		wrong["to"] = "It can be at most 400 days."
	case !start(day, zone).Before(now):
		wrong["from"] = "This day hasn't begun yet."
	}
	if len(wrong) > 0 {
		for name, message := range wrong {
			q.Wrong(name, message)
		}
		return period{}
	}
	p := period{now: span{from: start(day, zone)}}
	first := day
	for ; !day.After(end) && start(day, zone).Before(now); day = day.AddDate(0, 0, 1) {
		p.days, p.starts = append(p.days, day.Format(time.DateOnly)), append(p.starts, start(day, zone))
	}
	p.now.to, p.before = start(day, zone), span{start(first.AddDate(0, 0, -len(p.days)), zone), p.now.from}
	if p.now.to.After(now) {
		p.now.to = now
		p.before.to = now.In(zone).AddDate(0, 0, -len(p.days))
	}
	return p
}

// start returns when a day starts. In some places clocks skip midnight, or have it twice.
func start(day time.Time, zone *time.Location) time.Time {
	at := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	if at.Day() != day.Day() {
		_, at = at.ZoneBounds()
		return at
	}
	if change, _ := at.ZoneBounds(); !change.IsZero() {
		_, before := change.Add(-1).Zone()
		_, after := at.Zone()
		if first := at.Add(time.Duration(after-before) * time.Second); first.Before(change) && first.Day() == day.Day() && first.Hour() == 0 {
			return first
		}
	}
	return at
}

// day returns the place of the day that has t.
func (p *period) day(t time.Time) int {
	n := 0
	for low, high := 0, len(p.starts); low < high; {
		middle := (low + high) / 2
		if p.starts[middle].After(t) {
			high = middle
		} else {
			n, low = middle, middle+1
		}
	}
	return n
}
