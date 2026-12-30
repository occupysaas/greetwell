package sla

import "time"

// The kinds of clocks.
const (
	FirstReply = "first_reply"
	NextReply  = "next_reply"
	Closing    = "closing"
)

// How a clock ended.
const (
	Met       = "met"
	Missed    = "missed"
	Cancelled = "cancelled"
)

// Terms are what a clock runs against. A clock has its own copy, so that new settings
// don't change it.
type Terms struct {
	// Source is where they come from: Standard, the id of a team, or "" if there were none.
	Source string
	// Name is for people: the name of the team.
	Name     string
	Schedule Schedule
	// Target is nil if there is none for this kind. Such a clock is only kept because the
	// conversation can still go to a team that has one.
	Target *time.Duration
}

// Clock is one promise about one conversation. It runs from Since, or is paused.
type Clock struct {
	ID      int64
	Kind    string
	Terms   Terms
	Started time.Time
	// Used is the office time until Since.
	Used  time.Duration
	Since *time.Time
	// Warns and Ends are only known while it runs. Ends stays when it was missed.
	Warns, Ends *time.Time
	Warned      bool
	MissedAt    *time.Time
	EndedAt     *time.Time
	Result      string
}

func start(kind string, terms Terms, at time.Time) *Clock {
	c := &Clock{Kind: kind, Terms: terms, Started: at, Since: &at}
	c.plan()
	return c
}

func (c *Clock) schedule() *CompiledSchedule {
	// It was checked when it was saved. If a newer version of the time zones lacks this one,
	// every hour counts.
	compiled, err := Compile(&c.Terms.Schedule)
	if err != nil {
		return nil
	}
	return compiled
}

// plan sets when it warns and ends.
func (c *Clock) plan() {
	c.Warns, c.Ends = nil, nil
	if c.Since == nil || c.Terms.Target == nil {
		return
	}
	hours, target := c.schedule(), *c.Terms.Target
	warns, ends := hours.Add(*c.Since, target*3/4-c.Used), hours.Add(*c.Since, target-c.Used)
	c.Warns, c.Ends = &warns, &ends
}

// look notices that the time is over. A missed clock stays missed.
func (c *Clock) look(now time.Time) {
	if c.MissedAt == nil && c.Ends != nil && now.After(*c.Ends) {
		at := *c.Ends
		c.MissedAt = &at
	}
}

// use counts the time until now.
func (c *Clock) use(now time.Time) {
	if c.Since != nil && c.Terms.Target != nil {
		c.Used += c.schedule().Elapsed(*c.Since, now)
	}
}

func (c *Clock) pause(now time.Time) {
	if c.look(now); c.MissedAt != nil || c.Since == nil {
		return
	}
	c.use(now)
	c.Since = nil
	c.plan()
}

func (c *Clock) resume(now time.Time) {
	if c.MissedAt != nil || c.Since != nil {
		return
	}
	c.Since = &now
	c.plan()
}

// move gives it other terms. The time already used stays used. If it had no target
// until now, the time since it runs counts in the new hours.
func (c *Clock) move(terms Terms, now time.Time) {
	if c.look(now); c.MissedAt != nil || c.Terms.Source == terms.Source {
		return
	}
	if c.Terms.Target != nil && c.Since != nil {
		c.use(now)
		c.Since = &now
	}
	c.Terms = terms
	c.plan()
}

func (c *Clock) end(result string, now time.Time) {
	if c.look(now); c.MissedAt != nil {
		result = Missed
	}
	c.use(now)
	c.Since, c.EndedAt, c.Result = nil, &now, result
}
