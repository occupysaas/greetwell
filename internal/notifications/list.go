package notifications

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
)

// Service answers the operations about one's own notifications.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
	// Email says whether this server sends emails.
	Email bool
}

const (
	// page is how many a part of the list has.
	page = 50
	// most is where the number of unread ones ends.
	most = 100
	// keyTime is how PostgreSQL writes the time that the list is sorted by.
	keyTime = "2006-01-02 15:04:05.999999"
)

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/notifications", s.may(s.list))
	mux.HandleFunc("GET "+auth.Path+"/notifications/count", s.may(s.count))
	mux.HandleFunc("PUT "+auth.Path+"/notifications/{id}", s.may(s.setRead))
	mux.HandleFunc("POST "+auth.Path+"/notifications/read", s.may(s.readUpTo))
	mux.HandleFunc("GET "+auth.Path+"/notification-settings", s.may(s.settings))
	mux.HandleFunc("PUT "+auth.Path+"/notification-settings", s.may(s.change))
}

// may lets in those who see conversations. Nobody else gets notifications.
func (s *Service) may(h func(http.ResponseWriter, *http.Request, auth.User) error) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := u.Access.NeedConversations(); err != nil {
			return err
		}
		return h(w, r, u)
	})
}

// visible is SQL for the notifications n that u sees now. $1 must be their number.
func visible(u auth.User) string {
	condition := "EXISTS (SELECT FROM conversations c WHERE c.id = n.conversation_id AND " + u.Access.ConversationsSQL("c", u.Number) + ")"
	if u.Administrator {
		condition += " OR n.kind = 'flood'"
	}
	return "n.person = $1 AND (" + condition + ")"
}

type item struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Conversation *string `json:"conversation"`
	// Customer is who the conversation is with.
	Customer *string `json:"customer"`
	// By is the colleague who did it. A customer or Greetwell itself isn't one.
	By    *string `json:"by"`
	Count int     `json:"count"`
	At    int64   `json:"at"`
	Read  bool    `json:"read"`
	Alert bool    `json:"alert"`

	number int64
	key    string
}

// customerSQL is the name of the contact who wrote the part p, or else of the first one
// in the conversation n.
const customerSQL = `CASE WHEN p.contact_id IS NOT NULL THEN (SELECT coalesce(k.name, k.email) FROM contacts k WHERE k.id = p.contact_id)
	ELSE (SELECT coalesce(k.name, k.email) FROM conversation_contacts l JOIN contacts k ON k.id = l.contact_id
		WHERE l.conversation_id = n.conversation_id ORDER BY l.added_at, k.seq LIMIT 1) END`

func (s *Service) list(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	unread := q.Bool("unread")
	after := q.Cursor("newest")
	if after != nil {
		if _, err := time.Parse(keyTime, after.Value); err != nil {
			q.Wrong("cursor", "Use the one from the answer before.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	condition, args := visible(u), []any{u.Number}
	if unread {
		condition += " AND n.read_at IS NULL"
	}
	if after != nil {
		condition += " AND (n.created_at, n.id) < ($2::text::timestamp AT TIME ZONE 'UTC', $3)"
		args = append(args, after.Value, after.ID)
	}
	rows, err := s.DB.Query(r.Context(), `SELECT n.id, (n.created_at AT TIME ZONE 'UTC')::text, n.kind, n.conversation_id::text, `+customerSQL+`, a.name, n.count, n.created_at, n.read_at IS NOT NULL, n.alert
		FROM (SELECT n.* FROM notifications n WHERE `+condition+` ORDER BY n.created_at DESC, n.id DESC LIMIT `+strconv.Itoa(page+1)+`) n
		LEFT JOIN conversation_parts p ON p.id = n.part_id LEFT JOIN users a ON a.number = p.admin
		ORDER BY n.created_at DESC, n.id DESC`, args...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var i item
		var at time.Time
		err := row.Scan(&i.number, &i.key, &i.Kind, &i.Conversation, &i.Customer, &i.By, &i.Count, &at, &i.Read, &i.Alert)
		i.ID, i.At = strconv.FormatInt(i.number, 10), at.Unix()
		return i, err
	})
	if err != nil {
		return err
	}
	var next *string
	if len(found) > page {
		found = found[:page]
		last := found[page-1]
		address := q.Next(w, r, httpapi.Cursor{Sort: "newest", Value: last.key, ID: last.number})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"notifications": append([]item{}, found...), "next": next})
	return nil
}

func (s *Service) count(w http.ResponseWriter, r *http.Request, u auth.User) error {
	var n int
	if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM (SELECT FROM notifications n WHERE "+visible(u)+" AND n.read_at IS NULL LIMIT "+strconv.Itoa(most)+") x", u.Number).Scan(&n); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]int{"unread": n})
	return nil
}

var missing = httpapi.Fail(http.StatusNotFound, "There is no such notification.")

func (s *Service) setRead(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Read *bool `json:"read"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Read == nil {
		return httpapi.Invalid(map[string]string{"read": "It is missing."})
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	var known, other bool
	// Something newer of the same kind can be unread already. Then this one stays read.
	err = s.DB.QueryRow(r.Context(), "SELECT true, EXISTS (SELECT FROM notifications o WHERE o.person = n.person AND o.conversation_id = n.conversation_id AND o.kind = n.kind AND o.read_at IS NULL AND o.id <> n.id) FROM notifications n WHERE "+visible(u)+" AND n.id = $2", u.Number, id).Scan(&known, &other)
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	switch {
	case *body.Read:
		_, err = s.DB.Exec(r.Context(), "UPDATE notifications SET read_at = now(), email_at = NULL WHERE id = $1 AND read_at IS NULL", id)
	case !other:
		// Whoever marks it knows about it, so there is neither a pop-up nor an email.
		_, err = s.DB.Exec(r.Context(), "UPDATE notifications SET read_at = NULL, alert = false, emailed = true WHERE id = $1 AND read_at IS NOT NULL", id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readUpTo marks everything as read that isn't newer than the one named.
func (s *Service) readUpTo(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		UpTo string `json:"upTo"`
	}](w, r)
	if err != nil {
		return err
	}
	id, _ := httpapi.ParseID(body.UpTo)
	var known bool
	if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM notifications n WHERE "+visible(u)+" AND n.id = $2)", u.Number, id).Scan(&known); err != nil {
		return err
	}
	if !known {
		return httpapi.Invalid(map[string]string{"upTo": "There is no such notification."})
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE notifications n SET read_at = now(), email_at = NULL FROM notifications last
		WHERE last.id = $2 AND n.person = $1 AND n.read_at IS NULL AND (n.created_at, n.id) <= (last.created_at, last.id)
			AND (n.kind <> 'flood' OR $3)`, u.Number, id, u.Administrator); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) settings(w http.ResponseWriter, r *http.Request, u auth.User) error {
	choices := map[string]string{}
	var made map[string]string
	var emails bool
	var language *string
	if err := s.DB.QueryRow(r.Context(), `SELECT emails, language, (SELECT coalesce(jsonb_object_agg(kind, choice), '{}') FROM notification_settings WHERE person = number)
		FROM users WHERE number = $1`, u.Number).Scan(&emails, &language, &made); err != nil {
		return err
	}
	for _, kind := range kindsFor(u) {
		choices[kind] = usual(kind)
		if choice, ok := made[kind]; ok {
			choices[kind] = choice
		}
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"choices": choices, "emails": emails, "language": language, "canEmail": s.Email})
	return nil
}

// change saves only what was sent.
func (s *Service) change(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Choices  map[string]string `json:"choices"`
		Emails   *bool             `json:"emails"`
		Language *string           `json:"language"`
	}](w, r)
	if err != nil {
		return err
	}
	kinds := kindsFor(u)
	wrong := map[string]string{}
	for kind, choice := range body.Choices {
		if !slices.Contains(kinds, kind) {
			wrong["choices"] = "The kinds are: " + strings.Join(kinds, ", ") + "."
		} else if choice != all && choice != list && choice != off {
			wrong["choices"] = "Each must be one of: all, list, off."
		}
	}
	if body.Language != nil && !mail.Known(*body.Language) {
		wrong["language"] = "We have no texts in this language."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	ctx := r.Context()
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE users SET emails = coalesce($2, emails), language = coalesce($3, language) WHERE number = $1", u.Number, body.Emails, body.Language); err != nil {
			return err
		}
		for _, kind := range kinds {
			choice, sent := body.Choices[kind]
			if !sent {
				continue
			}
			if _, err := tx.Exec(ctx, "INSERT INTO notification_settings (person, kind, choice) VALUES ($1, $2, $3) ON CONFLICT (person, kind) DO UPDATE SET choice = excluded.choice", u.Number, kind, choice); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return s.settings(w, r, u)
}
