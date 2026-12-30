// Package replies keeps texts that teammates use again, and fills in the names in them.
package replies

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	longestName = 100
	longestText = 10_000
	mostShared  = 1000
	mostPrivate = 200 // for each person
	onePage     = 50
)

// Service answers the operations about saved replies.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// Routes adds the operations. Someone who can't answer has no use for them.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/saved-replies", s.writers(s.list))
	mux.HandleFunc("POST "+auth.Path+"/saved-replies", s.writers(s.save))
	mux.HandleFunc("PUT "+auth.Path+"/saved-replies/{id}", s.writers(s.save))
	mux.HandleFunc("DELETE "+auth.Path+"/saved-replies/{id}", s.writers(s.delete))
	mux.HandleFunc("GET "+auth.Path+"/inbox/{id}/saved-replies/{reply}", s.writers(s.filled))
}

func (s *Service) writers(h func(http.ResponseWriter, *http.Request, auth.User) error) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := u.Access.Need(access.WriteConversations); err != nil {
			return err
		}
		return h(w, r, u)
	})
}

type reply struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	Shared    bool   `json:"shared"`
	UpdatedAt int64  `json:"updatedAt"`

	number int64
	key    string
}

const columns = "id, name, body, owner IS NULL, updated_at, lower(name)"

func scan(row pgx.CollectableRow) (reply, error) {
	var o reply
	var at time.Time
	err := row.Scan(&o.number, &o.Name, &o.Text, &o.Shared, &at, &o.key)
	o.ID, o.UpdatedAt = strconv.FormatInt(o.number, 10), at.Unix()
	return o, err
}

var errReply = httpapi.Fail(http.StatusNotFound, "There is no such saved reply.")

// list has the shared ones and one's own. Nobody else's: not even an administrator sees those.
func (s *Service) list(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	kind := q.OneOf("kind", "shared", "private")
	words := strings.Fields(q.Text("q"))
	after := q.Cursor("name")
	if err := q.Err(); err != nil {
		return err
	}
	args := &compat.Query{}
	own := fmt.Sprintf("owner = %d", u.Number)
	condition := map[string]string{"": "(owner IS NULL OR " + own + ")", "shared": "owner IS NULL", "private": own}[kind]
	for _, word := range words {
		condition += " AND name || ' ' || body ILIKE '%' || " + args.Arg(compat.Like(word)) + " || '%'"
	}
	if after != nil {
		condition += fmt.Sprintf(" AND (lower(name), id) > (%s, %s)", args.Arg(after.Value), args.Arg(after.ID))
	}
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf("SELECT %s FROM saved_replies WHERE %s ORDER BY lower(name), id LIMIT %d", columns, condition, onePage+1), args.Args...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return err
	}
	var next *string
	if len(found) > onePage {
		found = found[:onePage]
		last := found[onePage-1]
		address := q.Next(w, r, httpapi.Cursor{Sort: "name", Value: last.key, ID: last.number})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"replies": append([]reply{}, found...), "next": next})
	return nil
}

// mayChange returns an error if u can't change a reply. An owner of nil is everyone.
func mayChange(u auth.User, owner *int64) error {
	if owner == nil {
		return u.Access.Need(access.WriteSharedReplies)
	}
	if *owner != u.Number {
		return errReply
	}
	return nil
}

// lock returns the owner of the reply in the path, if u can change it.
func lock(ctx context.Context, tx pgx.Tx, u auth.User, r *http.Request) (id int64, owner *int64, err error) {
	id, _ = httpapi.ParseID(r.PathValue("id"))
	err = tx.QueryRow(ctx, "SELECT owner FROM saved_replies WHERE id = $1 FOR UPDATE", id).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, errReply
	}
	if err != nil {
		return 0, nil, err
	}
	return id, owner, mayChange(u, owner)
}

// save adds a reply, or changes the one in the path.
func (s *Service) save(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name   string `json:"name"`
		Text   string `json:"text"`
		Shared bool   `json:"shared"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	name := oneLine(body.Name)
	text := strings.TrimSpace(strings.ReplaceAll(body.Text, "\r\n", "\n"))
	for field, value := range map[string]struct {
		text string
		most int
	}{"name": {name, longestName}, "text": {text, longestText}} {
		switch {
		case value.text == "":
			wrong[field] = "It is missing."
		case utf8.RuneCountInString(value.text) > value.most:
			wrong[field] = fmt.Sprintf("It can have at most %d characters.", value.most)
		}
	}
	if message := unknown(text); message != "" && wrong["text"] == "" {
		wrong["text"] = message
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	var owner *int64
	if !body.Shared {
		owner = &u.Number
	}
	ctx, status := r.Context(), http.StatusOK
	var saved reply
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// One at a time, so that the limits hold. Nobody saves often.
		if _, err := tx.Exec(ctx, "LOCK TABLE saved_replies IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var id int64
		was := owner
		isNew := r.PathValue("id") == ""
		if !isNew {
			var err error
			if id, was, err = lock(ctx, tx, u, r); err != nil {
				return err
			}
			if was == nil && owner != nil {
				return httpapi.Invalid(map[string]string{"shared": "A shared reply can't become private."})
			}
		}
		if err := mayChange(u, owner); err != nil {
			return err
		}
		if isNew || (was == nil) != (owner == nil) {
			most := mostShared
			if owner != nil {
				most = mostPrivate
			}
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM saved_replies WHERE owner IS NOT DISTINCT FROM $1", owner).Scan(&n); err != nil {
				return err
			}
			if n >= most {
				return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d.", most))
			}
		}
		var rows pgx.Rows
		var err error
		if isNew {
			status = http.StatusCreated
			rows, err = tx.Query(ctx, "INSERT INTO saved_replies (owner, name, body) VALUES ($1, $2, $3) RETURNING "+columns, owner, name, text)
		} else {
			rows, err = tx.Query(ctx, "UPDATE saved_replies SET owner = $2, name = $3, body = $4, updated_at = now() WHERE id = $1 RETURNING "+columns, id, owner, name, text)
		}
		if err != nil {
			return err
		}
		saved, err = pgx.CollectExactlyOneRow(rows, scan)
		return err
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "saved_replies_name" {
		return httpapi.Fail(http.StatusConflict, "Another saved reply has this name.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, status, saved)
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		id, _, err := lock(ctx, tx, u, r)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM saved_replies WHERE id = $1", id)
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// filled answers with the text for one conversation. Nothing is sent.
func (s *Service) filled(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	id, _ := httpapi.ParseID(r.PathValue("reply"))
	var text string
	err := s.DB.QueryRow(ctx, "SELECT body FROM saved_replies WHERE id = $1 AND (owner IS NULL OR owner = $2)", id, u.Number).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return errReply
	}
	if err != nil {
		return err
	}
	conversation, _ := httpapi.ParseID(r.PathValue("id"))
	values, err := s.values(ctx, u, conversation)
	if err != nil {
		return err
	}
	text, missing := fill(text, values)
	httpapi.JSON(w, http.StatusOK, map[string]any{"text": text, "missing": missing})
	return nil
}

// values are what the fields stand for in a conversation that u sees: the contact who
// wrote last, or else the first one in it.
func (s *Service) values(ctx context.Context, u auth.User, conversation int64) (map[string]string, error) {
	var name, email, phone, company string
	err := s.DB.QueryRow(ctx, `SELECT coalesce(p.name, ''), coalesce(p.email, ''), coalesce(p.phone, ''),
			coalesce((SELECT CASE WHEN count(*) = 1 THEN min(o.name) END FROM contact_companies l JOIN companies o ON o.id = l.company_id WHERE l.contact_id = p.id), '')
		FROM conversations c LEFT JOIN LATERAL (SELECT p.* FROM conversation_contacts l JOIN contacts p ON p.id = l.contact_id WHERE l.conversation_id = c.id
			ORDER BY (SELECT max(m.id) FROM customer_parts m WHERE m.conversation_id = c.id AND m.contact_id = p.id) DESC NULLS LAST, l.added_at, p.seq LIMIT 1) p ON true
		WHERE c.id = $1 AND `+u.Access.ConversationsSQL("c", u.Number), conversation).Scan(&name, &email, &phone, &company)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpapi.Fail(http.StatusNotFound, "There is no such conversation.")
	}
	if err != nil {
		return nil, err
	}
	values := map[string]string{"user.name": oneLine(name), "user.first_name": firstWord(name), "user.email": email,
		"teammate.name": oneLine(u.Name), "teammate.first_name": firstWord(u.Name)}
	// The inbox shows names and addresses. The rest is only for those who see contacts.
	if u.Access.Need(access.SeeContacts) == nil {
		values["user.phone"], values["company.name"] = phone, oneLine(company)
	}
	return values, nil
}
