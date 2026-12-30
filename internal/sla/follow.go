package sla

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Happened is what changed in a conversation, and how it is now.
type Happened struct {
	Conversation int64
	Team         *int64
	// Moved says that the team is another one than before.
	Moved bool
	// Heard is when the customer wrote, if they did. First says that no teammate has
	// written to them yet.
	Heard *time.Time
	First bool
	// Answered says that a teammate wrote to the customer.
	Answered bool
	// Waiting says that the customer waits for an answer.
	Waiting, Snoozed, Closed bool
}

// Follow starts, pauses, moves and ends the clocks of a conversation, which must be locked. It
// returns when the first target is due, and whether a warning about one still holds.
func Follow(ctx context.Context, tx pgx.Tx, h Happened, now time.Time) (due *time.Time, warned bool, err error) {
	clocks, err := load(ctx, tx, h.Conversation)
	if err != nil {
		return nil, false, err
	}
	if h.Moved || h.Heard != nil {
		times, err := timesFor(ctx, tx, h.Team)
		if err != nil {
			return nil, false, err
		}
		if h.Moved {
			for _, c := range clocks {
				c.move(times.terms(c.Kind), now)
			}
		}
		if h.Heard != nil {
			at := *h.Heard
			if at.After(now) {
				at = now
			}
			reply, closing := NextReply, true
			if h.First {
				reply = FirstReply
			}
			for _, c := range clocks {
				if c.Kind == Closing {
					closing = false
				} else {
					reply = ""
				}
			}
			if reply != "" {
				clocks = append(clocks, start(reply, times.terms(reply), at))
			}
			if closing {
				clocks = append(clocks, start(Closing, times.terms(Closing), at))
			}
		}
	}
	for _, c := range clocks {
		switch {
		case c.Kind != Closing && h.Answered:
			c.end(Met, now)
		case c.Kind != Closing && h.Closed:
			c.end(Cancelled, now)
		case c.Kind != Closing:
			c.look(now)
		case h.Closed:
			c.end(Met, now)
		case h.Waiting && !h.Snoozed:
			c.look(now)
			c.resume(now)
		default:
			c.pause(now)
		}
		if err := c.save(ctx, tx, h.Conversation); err != nil {
			return nil, false, err
		}
		if c.EndedAt != nil {
			continue
		}
		if c.Ends != nil && (due == nil || c.Ends.Before(*due)) {
			due = c.Ends
		}
		warned = warned || (c.Warned && c.Ends != nil)
	}
	if h.Closed {
		_, err = tx.Exec(ctx, "UPDATE response_clocks SET round_ended_at = $2 WHERE conversation_id = $1 AND round_ended_at IS NULL", h.Conversation, now)
	}
	return due, warned, err
}

// DueSQL is SQL for the ids of conversations with a clock that warns or is missed by now,
// which is SQL too.
func DueSQL(now string) string {
	return `(SELECT conversation_id FROM response_clocks WHERE ended_at IS NULL AND NOT warned AND warns_at <= ` + now + `
		UNION ALL SELECT conversation_id FROM response_clocks WHERE ended_at IS NULL AND missed_at IS NULL AND ends_at < ` + now + `)`
}

// Look notes which clocks of a conversation warn or are missed by now. It says whether
// someone should hear that one is due soon. The conversation must be locked.
func Look(ctx context.Context, tx pgx.Tx, conversation int64, now time.Time) (warn bool, err error) {
	clocks, err := load(ctx, tx, conversation)
	if err != nil {
		return false, err
	}
	for _, c := range clocks {
		c.look(now)
		if !c.Warned && c.Warns != nil && !now.Before(*c.Warns) {
			// It is too late to say "soon" about one that is missed already.
			c.Warned, warn = true, warn || c.MissedAt == nil
		}
		if err := c.save(ctx, tx, conversation); err != nil {
			return false, err
		}
	}
	return warn, nil
}

// load returns the clocks that didn't end yet.
func load(ctx context.Context, tx pgx.Tx, conversation int64) ([]*Clock, error) {
	rows, err := tx.Query(ctx, `SELECT id, kind, source, name, schedule, target_ms, started_at, used_ms, since, warns_at, ends_at, warned, missed_at
		FROM response_clocks WHERE conversation_id = $1 AND ended_at IS NULL ORDER BY id`, conversation)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Clock, error) {
		c := &Clock{}
		var schedule []byte
		var target *int64
		var used int64
		if err := r.Scan(&c.ID, &c.Kind, &c.Terms.Source, &c.Terms.Name, &schedule, &target, &c.Started, &used, &c.Since, &c.Warns, &c.Ends, &c.Warned, &c.MissedAt); err != nil {
			return nil, err
		}
		c.Used = time.Duration(used) * time.Millisecond
		if target != nil {
			length := time.Duration(*target) * time.Millisecond
			c.Terms.Target = &length
		}
		return c, json.Unmarshal(schedule, &c.Terms.Schedule)
	})
}

func (c *Clock) save(ctx context.Context, tx pgx.Tx, conversation int64) error {
	schedule, err := json.Marshal(c.Terms.Schedule)
	if err != nil {
		return err
	}
	var target *int64
	if c.Terms.Target != nil {
		length := c.Terms.Target.Milliseconds()
		target = &length
	}
	var result *string
	if c.Result != "" {
		result = &c.Result
	}
	values := []any{conversation, c.Kind, c.Terms.Source, c.Terms.Name, schedule, target, c.Started, c.Used.Milliseconds(), c.Since, c.Warns, c.Ends, c.Warned, c.MissedAt, c.EndedAt, result}
	if c.ID == 0 {
		return tx.QueryRow(ctx, `INSERT INTO response_clocks (conversation_id, kind, source, name, schedule, target_ms, started_at, used_ms, since, warns_at, ends_at, warned, missed_at, ended_at, result)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`, values...).Scan(&c.ID)
	}
	_, err = tx.Exec(ctx, `UPDATE response_clocks SET (conversation_id, kind, source, name, schedule, target_ms, started_at, used_ms, since, warns_at, ends_at, warned, missed_at, ended_at, result)
		= ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) WHERE id = $16`, append(values, c.ID)...)
	return err
}

// Shown is a clock in the inbox.
type Shown struct {
	Kind string `json:"kind"`
	// DueAt is nil while it is paused.
	DueAt  *int64 `json:"dueAt"`
	Missed bool   `json:"missed"`
	Paused bool   `json:"paused"`
	// OpensAt is when office hours begin again, if it stands still because of them.
	OpensAt *int64  `json:"opensAt"`
	Result  *string `json:"result"`
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// newest is SQL for the clocks k since a conversation was closed last, or of the time
// before if there are none since.
const newest = `k.target_ms IS NOT NULL AND k.round_ended_at IS NOT DISTINCT FROM
	(SELECT o.round_ended_at FROM response_clocks o WHERE o.conversation_id = k.conversation_id ORDER BY o.round_ended_at DESC NULLS FIRST LIMIT 1)`

// Show returns the newest clock of each kind, by conversation.
func Show(ctx context.Context, db querier, conversations []int64, now time.Time) (map[int64][]Shown, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT ON (k.conversation_id, k.kind = 'closing', k.kind) k.conversation_id, k.kind, k.schedule, k.since, k.ends_at, k.missed_at IS NOT NULL, k.ended_at IS NOT NULL, k.result
		FROM response_clocks k WHERE k.conversation_id = ANY ($1) AND `+newest+` ORDER BY k.conversation_id, k.kind = 'closing', k.kind, k.id DESC`, conversations)
	if err != nil {
		return nil, err
	}
	shown := map[int64][]Shown{}
	var id int64
	var c Clock
	var schedule []byte
	var missed, ended bool
	var result *string
	_, err = pgx.ForEachRow(rows, []any{&id, &c.Kind, &schedule, &c.Since, &c.Ends, &missed, &ended, &result}, func() error {
		s := Shown{Kind: c.Kind, Missed: missed, Result: result}
		if !ended {
			s.Missed = missed || (c.Ends != nil && now.After(*c.Ends))
			s.Paused = c.Since == nil && !s.Missed
			s.DueAt = seconds(c.Ends)
			if !s.Paused && !s.Missed {
				c.Terms.Schedule = Schedule{}
				if err := json.Unmarshal(schedule, &c.Terms.Schedule); err != nil {
					return err
				}
				s.OpensAt = seconds(c.schedule().Opens(now))
			}
		}
		shown[id] = append(shown[id], s)
		return nil
	})
	return shown, err
}

func seconds(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

// Applied is sla_applied in the compatible API.
type Applied struct {
	Type   string `json:"type"`
	Name   string `json:"sla_name"`
	Status string `json:"sla_status"`
}

// Status sums the clocks up, by conversation. As in the description of the API, one that is
// overdue counts as missed only when it ends, and one that was met hides those that run.
func Status(ctx context.Context, db querier, conversations []int64) (map[int64]*Applied, error) {
	rows, err := db.Query(ctx, `SELECT k.conversation_id, (array_agg(k.name ORDER BY k.id DESC))[1],
			CASE WHEN bool_or(k.result = 'missed') THEN 'missed' WHEN bool_or(k.result = 'met') THEN 'hit'
				WHEN bool_or(k.ended_at IS NULL) THEN 'active' ELSE 'cancelled' END
		FROM response_clocks k WHERE k.conversation_id = ANY ($1) AND k.target_ms IS NOT NULL GROUP BY k.conversation_id`, conversations)
	if err != nil {
		return nil, err
	}
	all := map[int64]*Applied{}
	var id int64
	a := Applied{Type: "conversation_sla_summary"}
	_, err = pgx.ForEachRow(rows, []any{&id, &a.Name, &a.Status}, func() error {
		one := a
		all[id] = &one
		return nil
	})
	return all, err
}
