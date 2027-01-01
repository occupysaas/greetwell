package widget

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/notifications"
)

// Floods checks for unusually many new chats from visitors who aren't signed in.
type Floods struct {
	DB *pgxpool.Pool
	// Now is the clock, or nil for that of the database.
	Now func() time.Time
}

// Run keeps the check out of the visitor's request.
func (f Floods) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		if err := f.Check(ctx); err != nil && ctx.Err() == nil {
			slog.Error("couldn't check for a flood of chats", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Check locks the last report so several servers tell the team only once.
func (f Floods) Check(ctx context.Context) error {
	return pgx.BeginFunc(ctx, f.DB, func(tx pgx.Tx) error {
		var now time.Time
		var last *time.Time
		if err := tx.QueryRow(ctx, "SELECT now(), reported_at FROM widget_flood FOR UPDATE").Scan(&now, &last); err != nil {
			return err
		}
		if f.Now != nil {
			now = f.Now()
		}
		if last != nil && now.Sub(*last) < 24*time.Hour {
			return nil
		}

		hour := now.Add(-time.Hour)
		const week = 7 * 24
		var recent, previous int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE created_at >= $1), count(*) FILTER (WHERE created_at < $1)
			FROM conversations WHERE widget_anonymous AND created_at >= $2 AND created_at <= $3`, hour, hour.Add(-week*time.Hour), now).Scan(&recent, &previous); err != nil {
			return err
		}
		// Compare before dividing, so a fraction of a chat isn't lost.
		if recent < 50 || recent*week <= 5*previous {
			return nil
		}
		if err := notifications.TellFlood(ctx, tx, recent); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE widget_flood SET reported_at = $1", now)
		return err
	})
}
