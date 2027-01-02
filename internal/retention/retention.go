// Package retention deletes conversations that were closed long ago, if an administrator
// has chosen after how many days.
package retention

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	fewest = 30
	most   = 3650
	// wait is how long nothing is deleted after a change, so that a mistake can be undone.
	wait = "24 hours"
	// step is how many conversations go in one transaction.
	step = 100
)

// Service answers the operations on the setting.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// Routes adds them.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/retention", s.Auth.RequireAdministrator(s.show))
	mux.HandleFunc("PUT "+auth.Path+"/retention", s.Auth.RequireAdministrator(s.change))
	mux.HandleFunc("GET "+auth.Path+"/retention/preview", s.Auth.RequireAdministrator(s.preview))
}

// old is true for conversations c that go after $1 days. Others are still in use.
const old = "c.state = 'closed' AND greatest(c.active_at,(SELECT changed_at FROM tickets WHERE conversation_id=c.id)) < now() - make_interval(days => $1)"

func (s *Service) show(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	var out struct {
		Days *int `json:"days"`
		// Starts is when the first are deleted, in seconds, or null if that is over or never.
		Starts *int64 `json:"starts"`
	}
	err := s.DB.QueryRow(r.Context(), `SELECT days, CASE WHEN days IS NOT NULL AND changed_at > now() - interval '`+wait+`' THEN extract(epoch FROM changed_at + interval '`+wait+`')::bigint END FROM retention`).
		Scan(&out.Days, &out.Starts)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) change(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Days *int `json:"days"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Days != nil && (*body.Days < fewest || *body.Days > most) {
		return httpapi.Invalid(map[string]string{"days": fmt.Sprintf("It must be a number from %d to %d, or null for ever.", fewest, most)})
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var before *int
		var deleted int
		if err := tx.QueryRow(ctx, "SELECT days, deleted FROM retention FOR UPDATE").Scan(&before, &deleted); err != nil {
			return err
		}
		e := audit.Entry{Action: audit.RetentionChanged}
		e.Changes.Text("days", number(before), number(body.Days))
		if len(e.Changes) == 0 {
			return nil // the 24 hours don't begin again
		}
		if err := expired(ctx, tx, deleted); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE retention SET days = $1, changed_at = now()", body.Days); err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	if err != nil {
		return err
	}
	return s.show(w, r, u)
}

func number(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

func (s *Service) preview(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	days := q.Int("days", 0, fewest, most)
	if !q.Has("days") {
		q.Wrong("days", "It is missing.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	var n int
	if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM conversations c WHERE "+old, days).Scan(&n); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"conversations": n})
	return nil
}

// expired writes how many were deleted since the entry before.
func expired(ctx context.Context, tx pgx.Tx, deleted int) error {
	if deleted == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, "UPDATE retention SET deleted = 0, logged_at = now()"); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Server, audit.Entry{Action: audit.ConversationsExpired, Count: &deleted})
}

// Run deletes what is due, until ctx ends. Every server does this: each step happens once.
func Run(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		if err := Clean(ctx, db); err != nil && ctx.Err() == nil {
			slog.Warn("old conversations can't be deleted", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Clean deletes everything that is due now, entries of the log after two years,
// ignored inbound email records after 90 days, and expired counters.
func Clean(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, "DELETE FROM visitor_networks WHERE at <= now() - interval '24 hours'"); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, "DELETE FROM network_blocks WHERE until <= now()"); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM sign_in_attempts WHERE key IN
		(SELECT key FROM sign_in_attempts WHERE ends <= now() FOR UPDATE SKIP LOCKED)`); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, "DELETE FROM log WHERE at < now() - interval '2 years'"); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, "DELETE FROM ignored_emails WHERE created_at < now() - interval '90 days'"); err != nil {
		return err
	}
	for {
		n, err := clean(ctx, db)
		if err != nil || n < step {
			return err
		}
		// The inbox comes first.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func clean(ctx context.Context, db *pgxpool.Pool) (n int, err error) {
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var days *int
		var deleted int
		var report bool
		// The lock keeps the setting as it is until this step is done. Another server that has it does the work.
		err := tx.QueryRow(ctx, `SELECT days, deleted, logged_at IS NULL OR logged_at < now() - interval '1 day' FROM retention
			WHERE changed_at <= now() - interval '`+wait+`' FOR UPDATE SKIP LOCKED`).Scan(&days, &deleted, &report)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && days == nil {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id FROM conversations c WHERE `+old+` ORDER BY c.active_at LIMIT $2 FOR UPDATE SKIP LOCKED`, *days, step)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		// A link can change only the ticket between the snapshot and the lock.
		// Read it again with a fresh snapshot while holding the conversation.
		tag, err := tx.Exec(ctx, `DELETE FROM conversations c WHERE c.id=ANY($2) AND `+old, *days, ids)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if _, err := tx.Exec(ctx, "UPDATE retention SET deleted = deleted + $1", n); err != nil {
			return err
		}
		if n < step && report {
			return expired(ctx, tx, deleted+n)
		}
		return nil
	})
	return n, err
}
