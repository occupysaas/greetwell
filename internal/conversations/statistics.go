package conversations

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/sla"
)

// statistics are for programs that make reports. The comments are what the description of the
// API says. Times are in seconds. What didn't happen is left out.
type statistics struct {
	Type string `json:"type"`
	// Until the last assignment before the first reply of a teammate.
	ToAssignment *int64 `json:"time_to_assignment,omitempty"`
	// These four only count office hours.
	ToReply       *int64 `json:"time_to_admin_reply,omitempty"`
	ToFirstClose  *int64 `json:"time_to_first_close,omitempty"`
	ToLastClose   *int64 `json:"time_to_last_close,omitempty"`
	MedianToReply *int64 `json:"median_time_to_reply,omitempty"`

	FirstContactReply *int64 `json:"first_contact_reply_at,omitempty"`
	// All these are after the first message of a contact.
	FirstAssignment *int64 `json:"first_assignment_at,omitempty"`
	FirstReply      *int64 `json:"first_admin_reply_at,omitempty"`
	FirstClose      *int64 `json:"first_close_at,omitempty"`
	LastAssignment  *int64 `json:"last_assignment_at,omitempty"`
	// The first reply since the last assignment.
	LastAssignmentReply *int64  `json:"last_assignment_admin_reply_at,omitempty"`
	LastContactReply    *int64  `json:"last_contact_reply_at,omitempty"`
	LastReply           *int64  `json:"last_admin_reply_at,omitempty"`
	LastClose           *int64  `json:"last_close_at,omitempty"`
	LastClosedBy        *string `json:"last_closed_by_id,omitempty"`
	Reopens             int     `json:"count_reopens"`
	Assignments         int     `json:"count_assignments"`
	Parts               int     `json:"count_conversation_parts"`

	// Until the first reply while a team had it.
	TeamReply         []teamReply `json:"assigned_team_first_response_time"`
	TeamReplyInOffice []teamReply `json:"assigned_team_first_response_time_in_office_hours"`
	// From the first assignment until it was closed last.
	Handling *int64 `json:"handling_time,omitempty"`
	// This would need to know when a teammate works on it.
	Adjusted *int64 `json:"adjusted_handling_time"`
}

type teamReply struct {
	// Without a team there is no id, and the name of one that was deleted is null.
	Team *int64  `json:"team_id,omitempty"`
	Name *string `json:"team_name"`
	Time int64   `json:"response_time"`
}

// step is a part of a conversation, without what is in it.
type step struct {
	kind, author, state string
	public              bool
	admin, team         *int64
	teamName            *string
	toPerson, nobody    bool
	at                  time.Time
}

func (s *step) assigns() bool { return s.kind == "assignment" || s.kind == "assign_and_reopen" }

// hours finds the office hours that counted for a message of a conversation.
type hours struct {
	office *sla.Office
	team   *int64
	kept   []keptHours
}
type keptHours struct {
	closing  bool
	started  time.Time
	schedule *string
}

// took prefers the clocks for closing, or those for a reply. They can have the hours of
// different teams, if the conversation moved between them.
func (h *hours) took(from, to time.Time, closing bool) int64 {
	var schedule *string
	found := false
	for _, k := range h.kept {
		if !k.started.After(from) && (k.closing == closing || !found) {
			schedule, found = k.schedule, found || k.closing == closing
		}
	}
	return int64(h.office.Hours(schedule, h.team).Elapsed(from, to) / time.Second)
}

// count returns the statistics of conversations.
func count(ctx context.Context, db querier, ids []int64) (map[int64]*statistics, error) {
	office, err := sla.ReadOffice(ctx, db)
	if err != nil {
		return nil, err
	}
	all := map[int64]*hours{}
	rows, err := db.Query(ctx, "SELECT id, team FROM conversations WHERE id = ANY ($1)", ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var team *int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &team}, func() error {
		all[id] = &hours{office: office, team: team}
		return nil
	}); err != nil {
		return nil, err
	}
	if rows, err = db.Query(ctx, "SELECT k.conversation_id, k.kind = 'closing', k.started_at, "+sla.KeptSQL+" FROM response_clocks k WHERE k.conversation_id = ANY ($1) ORDER BY k.started_at, k.id", ids); err != nil {
		return nil, err
	}
	var k keptHours
	if _, err := pgx.ForEachRow(rows, []any{&id, &k.closing, &k.started, &k.schedule}, func() error {
		if h := all[id]; h != nil {
			h.kept = append(h.kept, k)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// By id, because a message can have an older date.
	if rows, err = db.Query(ctx, `SELECT p.conversation_id, p.kind, p.author_type, p.state, p.public, p.admin, p.assigned_team, t.name, p.assigned_to IS NOT NULL, p.unassigned, p.created_at
		FROM conversation_parts p LEFT JOIN teams t ON t.id = p.assigned_team WHERE p.conversation_id = ANY ($1) ORDER BY p.id`, ids); err != nil {
		return nil, err
	}
	steps := map[int64][]step{}
	var s step
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.kind, &s.author, &s.state, &s.public, &s.admin, &s.team, &s.teamName, &s.toPerson, &s.nobody, &s.at}, func() error {
		steps[id] = append(steps[id], s)
		return nil
	}); err != nil {
		return nil, err
	}
	counted := map[int64]*statistics{}
	for id, h := range all {
		counted[id] = sum(steps[id], h)
	}
	return counted, nil
}

func sum(steps []step, h *hours) *statistics {
	out := &statistics{Type: "conversation_statistics", TeamReply: []teamReply{}, TeamReplyInOffice: []teamReply{}}
	var first, waiting, firstReply, assigned, firstAssigned, lastClosed *time.Time
	unassigned := "Unassigned"
	// Who has the conversation, since when, and whether they answered.
	has, since, answered := teamReply{Name: &unassigned}, time.Time{}, false
	var replies []int64
	unix := func(t time.Time) *int64 { s := t.Unix(); return &s }
	state := ""
	for i := range steps {
		s := &steps[i]
		before := state
		state = s.state
		if s.kind != "source" {
			out.Parts++
		}
		switch {
		case s.public && (s.author == "user" || s.author == "lead"):
			if first == nil {
				first, out.FirstContactReply = &s.at, unix(s.at)
				if since.Before(s.at) {
					since = s.at
				}
			}
			if waiting == nil {
				waiting = &s.at
			}
			out.LastContactReply = unix(s.at)
		case s.public && s.kind != "ticket_state" && s.author == "admin":
			out.LastReply = unix(s.at)
			if waiting != nil {
				replies = append(replies, h.took(*waiting, s.at, false))
				waiting = nil
			}
			if first == nil {
				break
			}
			if firstReply == nil {
				took := h.took(*first, s.at, false)
				firstReply, out.FirstReply, out.ToReply = &s.at, unix(s.at), &took
			}
			if assigned != nil && out.LastAssignmentReply == nil {
				out.LastAssignmentReply = unix(s.at)
			}
			if !answered {
				answered = true
				one, inOffice := has, has
				one.Time, inOffice.Time = max(0, int64(s.at.Sub(since)/time.Second)), h.took(since, s.at, false)
				out.TeamReply, out.TeamReplyInOffice = append(out.TeamReply, one), append(out.TeamReplyInOffice, inOffice)
			}
		}
		if s.assigns() {
			// Whether nobody or no team has it now looks the same, so the team stays.
			if !s.toPerson && !s.nobody && (s.team == nil || has.Team == nil || *has.Team != *s.team) {
				has, since, answered = teamReply{Team: s.team, Name: s.teamName}, s.at, false
			}
			if first != nil {
				out.Assignments++
				assigned, out.LastAssignment, out.LastAssignmentReply = &s.at, unix(s.at), nil
				if firstAssigned == nil {
					firstAssigned, out.FirstAssignment = &s.at, unix(s.at)
				}
				if firstReply == nil {
					took := max(0, int64(s.at.Sub(*first)/time.Second))
					out.ToAssignment = &took
				}
			}
		}
		if s.kind == "close" && before != "closed" {
			lastClosed, out.LastClose, out.LastClosedBy = &s.at, unix(s.at), nil
			if s.admin != nil {
				by := strconv.FormatInt(*s.admin, 10)
				out.LastClosedBy = &by
			}
			if first != nil {
				took := h.took(*first, s.at, true)
				out.ToLastClose = &took
				if out.FirstClose == nil {
					out.FirstClose, out.ToFirstClose = unix(s.at), &took
				}
			}
		}
		if before == "closed" && state != "closed" && first != nil {
			out.Reopens++
		}
	}
	if n := len(replies); n > 0 {
		slices.Sort(replies)
		middle := (replies[(n-1)/2] + replies[n/2]) / 2
		out.MedianToReply = &middle
	}
	if firstAssigned != nil && lastClosed != nil && lastClosed.After(*firstAssigned) {
		took := int64(lastClosed.Sub(*firstAssigned) / time.Second)
		out.Handling = &took
	}
	return out
}
