package conversations

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/notifications"
	"github.com/occupysaas/greetwell/internal/sla"
)

// follow tells the clocks of response targets what happened.
func (t *talk) follow(ctx context.Context, tx pgx.Tx) error {
	h := sla.Happened{Conversation: t.id, Team: t.team, Moved: number(t.from) != number(t.team), Heard: t.heardAt, Answered: t.answered,
		Waiting: t.waitingSince != nil, Snoozed: t.state == "snoozed", Closed: t.state == "closed"}
	if h.Heard != nil {
		if err := tx.QueryRow(ctx, "SELECT NOT EXISTS (SELECT FROM conversation_parts WHERE conversation_id = $1 AND public AND kind <> 'ticket_state' AND author_type = 'admin')", t.id).Scan(&h.First); err != nil {
			return err
		}
	}
	due, warned, err := sla.Follow(ctx, tx, h, time.Now())
	if err != nil {
		return err
	}
	t.due, t.from, t.heardAt, t.answered = due, t.team, nil, false
	if !warned {
		return notifications.Settled(ctx, tx, t.id)
	}
	return nil
}

func number(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// Warn tells whoever has a conversation that a response target is due soon, or everyone
// in its team if nobody has it. Each target warns once, also with several servers.
func Warn(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	for {
		n := 0
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "SELECT c.id FROM conversations c WHERE c.id IN "+sla.DueSQL("$1")+" ORDER BY c.id LIMIT 100 FOR UPDATE SKIP LOCKED", now)
			if err != nil {
				return err
			}
			due, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			n = len(due)
			for _, id := range due {
				warn, err := sla.Look(ctx, tx, id, now)
				if err != nil {
					return err
				}
				if warn {
					if err := warnOf(ctx, tx, id); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil || n < 100 {
			return err
		}
	}
}

func warnOf(ctx context.Context, tx pgx.Tx, id int64) error {
	news := notifications.News{Conversation: id, Kind: notifications.Due}
	// It is about what the customer wrote last.
	err := tx.QueryRow(ctx, `SELECT p.id, CASE WHEN c.assignee IS NOT NULL THEN ARRAY[c.assignee] ELSE ARRAY(SELECT m.person FROM team_members m WHERE m.team = c.team ORDER BY m.person) END
		FROM conversations c JOIN conversation_parts p ON p.conversation_id = c.id
		WHERE c.id = $1 AND p.author_type IN ('user', 'lead') ORDER BY p.id DESC LIMIT 1`, id).Scan(&news.Part, &news.To)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return notifications.Tell(ctx, tx, news)
}
