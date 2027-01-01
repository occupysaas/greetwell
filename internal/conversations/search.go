package conversations

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/search"
)

// result is a conversation that was found. Found is nil if the words are only in its title
// or in names.
type result struct {
	row
	Found *search.Found `json:"found"`
}

var errBroad = httpapi.Fail(http.StatusUnprocessableEntity, "This takes too long. Use more words, or rarer ones.")

// find answers with the conversations that have all words, the newest message first.
func (s *Service) find(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	text := q.Text("q")
	f := filter{Ticket: q.OneOf("ticket", "any", "internal", "customer"), TicketType: q.Text("ticketType"), TicketState: q.Text("ticketState"), State: cmp.Or(q.OneOf("state", append([]string{"any"}, states...)...), "any"), Assignee: cmp.Or(q.Text("assignee"), "any"), Team: cmp.Or(q.Text("team"), "any"), Sort: "newest"}
	wrong := map[string]string{}
	f.check(wrong)
	for _, name := range []string{"assignee", "team", "ticketType", "ticketState"} {
		if wrong[name] != "" {
			q.Wrong(name, wrong[name])
		}
	}
	if utf8.RuneCountInString(text) > search.Longest {
		q.Wrong("q", fmt.Sprintf("It can have at most %d characters.", search.Longest))
	}
	args := &compat.Query{}
	condition := u.Access.ConversationsSQL("c", u.Number) + " AND " + f.sql(u, args)
	for name, sign := range map[string]string{"from": ">=", "to": "<"} {
		if !q.Has(name) {
			continue
		}
		seconds, err := strconv.ParseInt(q.Text(name), 10, 64)
		if err != nil || seconds < 0 || seconds > compat.LastSecond {
			q.Wrong(name, "It must be a time in seconds since 1970.")
			continue
		}
		condition += " AND c.active_at " + sign + " " + args.Arg(time.Unix(seconds, 0))
	}
	after := q.Cursor("found")
	if after != nil {
		if _, err := time.Parse(keyTime, after.Value); err != nil {
			q.Wrong("cursor", "Use the one from the answer before.")
		}
		condition += fmt.Sprintf(" AND (c.active_at, c.id) < (%s::text::timestamp AT TIME ZONE 'UTC', %s)", args.Arg(after.Value), args.Arg(after.ID))
	}
	if err := q.Err(); err != nil {
		return err
	}
	ctx := r.Context()
	results := []result{}
	var next *string
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		words, err := search.Words(ctx, tx, text)
		if err != nil {
			return err
		}
		if len(words) == 0 || len(words) > search.MostWords {
			return httpapi.Invalid(map[string]string{"q": fmt.Sprintf("It needs 1 to %d words.", search.MostWords)})
		}
		has, arg, err := search.Condition(ctx, tx, words, len(args.Args)+1)
		if err != nil {
			return err
		}
		args.Arg(arg)
		found, err := s.rows(ctx, tx, u, condition+" AND "+has, "c.active_at", "DESC", inboxPage+1, args.Args)
		if err != nil {
			return err
		}
		if len(found) > inboxPage {
			found = found[:inboxPage]
			last := found[inboxPage-1]
			address := q.Next(w, r, httpapi.Cursor{Sort: "found", Value: last.key, ID: last.number})
			next = &address
		}
		ids := make([]int64, len(found))
		for i := range found {
			ids[i] = found[i].number
		}
		shown, err := search.Show(ctx, tx, ids, words)
		if err != nil {
			return err
		}
		for _, one := range found {
			results = append(results, result{one, shown[one.number]})
		}
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "57014" {
		return errBroad
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"conversations": results, "next": next})
	return nil
}
