package reports

import (
	"errors"
	"maps"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

func read(first, last, zone string, now time.Time) (period, error) {
	q := httpapi.ReadQuery(httptest.NewRequest("GET", "/?"+url.Values{"from": {first}, "to": {last}, "timeZone": {zone}}.Encode(), nil))
	p := readPeriod(q, now)
	return p, q.Err()
}

func TestPeriod(t *testing.T) {
	now := time.Date(2027, 6, 15, 10, 30, 0, 0, time.UTC)
	for _, tc := range []struct{ first, last, zone, want string }{
		{"2027-01-30", "2027-02-01", "UTC", "3 2027-01-30T00:00:00Z 2027-02-02T00:00:00Z before 2027-01-27T00:00:00Z 2027-01-30T00:00:00Z"},
		// Clocks change on the 28th.
		{"2027-03-28", "2027-03-28", "Europe/Berlin", "1 2027-03-27T23:00:00Z 2027-03-28T22:00:00Z before 2027-03-26T23:00:00Z 2027-03-27T23:00:00Z"},
		// The 4th began at one o'clock.
		{"2018-11-04", "2018-11-04", "America/Sao_Paulo", "1 2018-11-04T03:00:00Z 2018-11-05T02:00:00Z before 2018-11-03T03:00:00Z 2018-11-04T03:00:00Z"},
		// At one o'clock it was midnight again.
		{"2021-10-29", "2021-10-29", "Asia/Amman", "1 2021-10-28T21:00:00Z 2021-10-29T22:00:00Z before 2021-10-27T21:00:00Z 2021-10-28T21:00:00Z"},
		// Today isn't over, so the period before ends at the same time.
		{"2027-06-14", "2027-06-20", "Asia/Kolkata", "2 2027-06-13T18:30:00Z 2027-06-15T10:30:00Z before 2027-06-11T18:30:00Z 2027-06-13T10:30:00Z"},
		// There it is the 16th already.
		{"2027-06-16", "2027-06-16", "Pacific/Kiritimati", "1 2027-06-15T10:00:00Z 2027-06-15T10:30:00Z before 2027-06-14T10:00:00Z 2027-06-14T10:30:00Z"},
	} {
		p, err := read(tc.first, tc.last, tc.zone, now)
		if err != nil {
			t.Fatal(tc, err)
		}
		at := func(s span) string {
			return s.from.UTC().Format(time.RFC3339) + " " + s.to.UTC().Format(time.RFC3339)
		}
		if got := string(rune('0'+len(p.days))) + " " + at(p.now) + " before " + at(p.before); got != tc.want {
			t.Errorf("%v: %s", tc, got)
		}
	}
	p, err := read("2026-01-01", "2027-02-04", "UTC", now)
	if err != nil || len(p.days) != maxDays {
		t.Errorf("the most days: %d, %v", len(p.days), err)
	}
	for i, start := range p.starts {
		if p.day(start) != i || p.day(start.Add(24*time.Hour-1)) != i {
			t.Fatalf("day %d: %d", i, p.day(start))
		}
	}
	for _, tc := range []struct{ first, last, zone, wrong string }{
		{"", "x", "", "from,timeZone,to"}, {"2027-02-30", "2027-03-01", "UTC", "from"}, {"2027-01-02", "2027-01-01", "UTC", "to"},
		{"2026-01-01", "2027-02-05", "UTC", "to"}, {"0001-01-01", "9999-12-31", "UTC", "from"}, {"2027-06-16", "2027-06-16", "UTC", "from"},
		{"2027-01-01", "2027-01-01", "Local", "timeZone"}, {"2027-01-01", "2027-01-01", "../UTC", "timeZone"},
	} {
		_, err := read(tc.first, tc.last, tc.zone, now)
		var bad *httpapi.Error
		if !errors.As(err, &bad) {
			t.Fatal(tc, err)
		}
		if got := strings.Join(slices.Sorted(maps.Keys(bad.Fields)), ","); got != tc.wrong {
			t.Errorf("%v: %s", tc, got)
		}
	}
}

func TestTimes(t *testing.T) {
	sum := func(hours ...int) [2]int64 {
		var all Times
		for _, h := range hours {
			all.add(time.Duration(h)*time.Second, time.Duration(h)*time.Second)
		}
		s := all.sum()
		return [2]int64{s.Median, s.Ninety}
	}
	for _, tc := range []struct{ got, want [2]int64 }{
		{sum(7), [2]int64{7, 7}}, {sum(4, 2), [2]int64{3, 4}}, {sum(9, 1, 5), [2]int64{5, 9}},
		{sum(1, 2, 3, 4, 5, 6, 7, 8, 9, 1000), [2]int64{6, 9}}, // five and a half
	} {
		if tc.got != tc.want {
			t.Errorf("%v, want %v", tc.got, tc.want)
		}
	}
	if (&Times{}).sum() != nil {
		t.Error("nothing has a median")
	}
}

func TestHarmless(t *testing.T) {
	for text, want := range map[string]string{"Desk": "Desk", "=1+1": "'=1+1", " @x": "' @x", "A;=1": "A;'=1", "A - B": "A - B", "דלפק": "דלפק"} {
		if got := harmless(text); got != want {
			t.Errorf("%q = %q", text, got)
		}
	}
}
