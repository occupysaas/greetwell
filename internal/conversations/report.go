package conversations

import (
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Answer answers with the conversations c for which condition is true, the newest message
// first, 50 at a time. The condition must have the access rule.
func (s *Service) Answer(w http.ResponseWriter, r *http.Request, q *httpapi.Query, u auth.User, condition string, args *compat.Query) error {
	if after := q.Cursor("report"); after != nil {
		if _, err := time.Parse(keyTime, after.Value); err != nil {
			q.Wrong("cursor", "Use the one from the answer before.")
		}
		condition += fmt.Sprintf(" AND (c.active_at, c.id) < (%s::text::timestamp AT TIME ZONE 'UTC', %s)", args.Arg(after.Value), args.Arg(after.ID))
	}
	if err := q.Err(); err != nil {
		return err
	}
	var found []row
	// What it adds to the conversations is from the same moment as the access rule.
	if err := pgx.BeginTxFunc(r.Context(), s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (err error) {
		found, err = s.rows(r.Context(), tx, u, condition, "c.active_at", "DESC", inboxPage+1, args.Args)
		return err
	}); err != nil {
		return err
	}
	var next *string
	if len(found) > inboxPage {
		found = found[:inboxPage]
		last := found[inboxPage-1]
		address := q.Next(w, r, httpapi.Cursor{Sort: "report", Value: last.key, ID: last.number})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"conversations": append([]row{}, found...), "next": next})
	return nil
}
