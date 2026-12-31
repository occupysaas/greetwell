package reports

import (
	"cmp"
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/conversations"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// atOnce is how many reports one server counts at the same time. Each keeps a connection to the
// database and holds the times of the conversations in it.
const atOnce = 4

// Service answers the operations.
type Service struct {
	DB            *pgxpool.Pool
	Auth          *auth.Service
	Conversations *conversations.Service
	running       chan struct{}
}

// Routes adds them.
func (s *Service) Routes(mux *http.ServeMux) {
	s.running = make(chan struct{}, atOnce)
	mux.HandleFunc("GET "+auth.Path+"/reports", s.Auth.Require(s.show))
	mux.HandleFunc("GET "+auth.Path+"/reports/conversations", s.Auth.Require(s.list))
	mux.HandleFunc("GET "+auth.Path+"/reports/export", s.Auth.Require(s.export))
}

// ask reads what every operation has.
func ask(q *httpapi.Query) *asked {
	a := &asked{period: readPeriod(q, time.Now()), team: cmp.Or(q.Text("team"), "any")}
	if _, ok := httpapi.ParseID(a.team); !ok && a.team != "any" && a.team != "none" {
		q.Wrong("team", "It must be any, none or the id of a team.")
	}
	return a
}

// within runs a report on data that doesn't change meanwhile, once there is a place for it.
func (s *Service) within(ctx context.Context, do func(tx pgx.Tx) error) error {
	select {
	case s.running <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.running }()
	return pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		// Compiling these queries takes longer than it saves.
		if _, err := tx.Exec(ctx, "SET LOCAL jit = off"); err != nil {
			return err
		}
		return do(tx)
	})
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := u.Access.NeedConversations(); err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	a := ask(q)
	if err := q.Err(); err != nil {
		return err
	}
	var found *report
	if err := s.within(r.Context(), func(tx pgx.Tx) (err error) {
		found, err = count(r.Context(), tx, u, a)
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, found)
	return nil
}

// behind says which conversations c are in a number. p is a part of them.
var behind = map[string]func(a *asked, args *compat.Query) string{
	"new":           func(a *asked, args *compat.Query) string { return within("c.created_at", a.now, args) },
	"fromCustomers": func(a *asked, args *compat.Query) string { return began(a, args) },
	"fromTeam": func(a *asked, args *compat.Query) string {
		return within("c.created_at", a.now, args) + " AND NOT " + customers
	},
	"closed":   func(a *asked, args *compat.Query) string { return happened(a, args, closes) },
	"reopened": func(a *asked, args *compat.Query) string { return happened(a, args, reopens) },
	"noReply": func(a *asked, args *compat.Query) string {
		return began(a, args) + unanswered + " AND c.state <> 'closed'"
	},
	"closedNoReply": func(a *asked, args *compat.Query) string {
		return began(a, args) + unanswered + " AND c.state = 'closed'"
	},
	"open":    func(*asked, *compat.Query) string { return "c.state = 'open'" },
	"snoozed": func(*asked, *compat.Query) string { return "c.state = 'snoozed'" },
	"waiting": func(*asked, *compat.Query) string { return waits },
}

const unanswered = " AND NOT EXISTS (SELECT FROM conversation_parts p WHERE p.conversation_id = c.id AND " + replies + ")"

func began(a *asked, args *compat.Query) string {
	return within("c.created_at", a.now, args) + " AND " + customers
}

func happened(a *asked, args *compat.Query, what string) string {
	return "c.id IN (SELECT p.conversation_id FROM conversation_parts p WHERE " + within("p.created_at", a.now, args) + " AND " + what + ")"
}

// numbers are the keys of behind.
var numbers = []string{"new", "fromCustomers", "fromTeam", "closed", "reopened", "noReply", "closedNoReply", "open", "snoozed", "waiting"}

func (s *Service) list(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := u.Access.NeedConversations(); err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	a := ask(q)
	number := q.OneOf("number", numbers...)
	if !q.Has("number") {
		q.Wrong("number", "It is missing.")
	}
	q.Text("cursor") // Answer reads it
	if err := q.Err(); err != nil {
		return err
	}
	args := &compat.Query{}
	return s.Conversations.Answer(w, r, q, u, behind[number](a, args)+" AND "+a.sees(u, args), args)
}
