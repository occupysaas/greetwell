package sla

import (
	"context"
	"encoding/json"
	"time"
)

// Office knows the office hours for reports: those that were kept with a clock, or else
// those that a team has today.
type Office struct {
	// Limited says that some hours that were asked for don't cover all of the time.
	Limited  bool
	standard *CompiledSchedule
	teams    map[int64]*CompiledSchedule
	// Most clocks have the same hours, so each is read once.
	kept map[string]*CompiledSchedule
}

// ReadOffice gets today's hours.
func ReadOffice(ctx context.Context, db querier) (*Office, error) {
	return readOffice(ctx, db, "")
}

// Opens returns the next opening for a team, or nil during office hours.
func Opens(ctx context.Context, db querier, team *int64, now time.Time) (*time.Time, error) {
	office, err := readOffice(ctx, db, " WHERE team IS NULL OR team=$1", team)
	if err != nil {
		return nil, err
	}
	return office.Hours(nil, team).Opens(now), nil
}

func readOffice(ctx context.Context, db querier, filter string, args ...any) (*Office, error) {
	rows, err := db.Query(ctx, "SELECT team, zone, hours, holidays FROM response_times"+filter, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	o := &Office{teams: map[int64]*CompiledSchedule{}, kept: map[string]*CompiledSchedule{}}
	for rows.Next() {
		var team *int64
		var s Schedule
		if err := rows.Scan(&team, &s.Zone, &s.Hours, &s.Holidays); err != nil {
			return nil, err
		}
		if team == nil {
			o.standard = limited(s)
		} else {
			o.teams[*team] = limited(s)
		}
	}
	return o, rows.Err()
}

// limited returns nil if every hour counts.
func limited(s Schedule) *CompiledSchedule {
	if len(s.Hours) == 0 && len(s.Holidays) == 0 {
		return nil
	}
	c, err := Compile(&s)
	if err != nil {
		return nil // as in Clock.schedule
	}
	return c
}

// KeptSQL is SQL for the hours of the clock k, or NULL if there were none when it began.
const KeptSQL = "CASE WHEN k.source <> '' THEN k.schedule::text END"

// Hours returns the hours that count. kept is from KeptSQL.
func (o *Office) Hours(kept *string, team *int64) *CompiledSchedule {
	c := o.standard
	if kept != nil {
		known := false
		if c, known = o.kept[*kept]; !known {
			var s Schedule
			if json.Unmarshal([]byte(*kept), &s) == nil {
				c = limited(s)
			}
			o.kept[*kept] = c
		}
	} else if team != nil {
		if theirs, ok := o.teams[*team]; ok {
			c = theirs
		}
	}
	o.Limited = o.Limited || c != nil
	return c
}
