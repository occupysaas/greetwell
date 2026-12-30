// Package conversations keeps what customers and teammates write to each other.
//
// Whatever is sent or shown to customers must read the views customer_parts and
// customer_files, never the tables: those have the private notes.
package conversations

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Service answers the operations about conversations.
type Service struct {
	DB       *pgxpool.Pool
	Auth     *auth.Service
	Pictures *files.Fetcher
}

// What an operation needs besides seeing conversations. Which ones someone sees is
// checked for each.
const (
	see    access.Permission = ""
	edit                     = access.WriteConversations
	remove                   = access.DeleteConversations
)

type handler func(http.ResponseWriter, *http.Request, auth.User) error

func (s *Service) may(p access.Permission, h handler) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := u.Access.NeedConversations(); err != nil {
			return err
		}
		if p != see {
			if err := u.Access.Need(p); err != nil {
				return err
			}
		}
		return h(w, r, u)
	})
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /conversations", s.may(see, s.list))
	mux.HandleFunc("POST /conversations", s.may(edit, s.create))
	mux.HandleFunc("POST /conversations/search", s.may(see, s.search))
	// What was redacted is gone, as after deleting.
	mux.HandleFunc("POST /conversations/redact", s.may(remove, s.redact))
	mux.HandleFunc("GET /conversations/{conversation_id}", s.may(see, s.show))
	mux.HandleFunc("PUT /conversations/{conversation_id}", s.may(edit, s.update))
	mux.HandleFunc("DELETE /conversations/{conversation_id}", s.may(remove, s.delete))
	mux.HandleFunc("POST /conversations/{conversation_id}/reply", s.may(edit, s.reply))
	mux.HandleFunc("POST /conversations/{conversation_id}/parts", s.may(edit, s.manage))
	mux.HandleFunc("POST /conversations/{conversation_id}/customers", s.may(edit, s.addContact))
	mux.HandleFunc("DELETE /conversations/{conversation_id}/customers/{contact_id}", s.may(edit, s.removeContact))
	mux.HandleFunc("POST /messages", s.may(edit, s.message))
	mux.HandleFunc("GET "+auth.Path+"/files/{id}", s.may(see, s.file))
}

var (
	errConversation = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such conversation."}
	errContact      = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such contact."}
)

// CanSee returns an error if u may not see the conversation, or there is none.
func (s *Service) CanSee(ctx context.Context, u auth.User, id string) error {
	if err := u.Access.NeedConversations(); err != nil {
		return err
	}
	number, _ := httpapi.ParseID(id)
	var known bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM conversations c WHERE id = $1 AND "+u.Access.ConversationsSQL("c", u.Number)+")", number).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errConversation
	}
	return nil
}

// talk is a conversation while it is being changed. Its row is locked.
type talk struct {
	id           int64
	state        string
	snoozedUntil *time.Time
	waitingSince *time.Time
	read         bool
	title        *string
	assignee     *int64
	// changed is set by everything that has to be stored.
	changed bool
}

// open reads and locks a conversation.
func open(ctx context.Context, tx pgx.Tx, id int64) (*talk, error) {
	t := &talk{id: id}
	err := tx.QueryRow(ctx, "SELECT state, snoozed_until, waiting_since, read, title, assignee FROM conversations WHERE id = $1 FOR UPDATE", id).
		Scan(&t.state, &t.snoozedUntil, &t.waitingSince, &t.read, &t.title, &t.assignee)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errConversation
	}
	return t, err
}

func (t *talk) store(ctx context.Context, tx pgx.Tx) error {
	if !t.changed {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE conversations SET state = $2, snoozed_until = $3, waiting_since = $4, read = $5, title = $6, assignee = $7, updated_at = now() WHERE id = $1",
		t.id, t.state, t.snoozedUntil, t.waitingSince, t.read, t.title, t.assignee)
	return err
}

// become changes the state. until is only for snoozed.
func (t *talk) become(state string, until *time.Time) {
	t.state, t.snoozedUntil, t.changed = state, until, true
}

// author is who a part is from.
type author struct {
	kind    string // user, lead, admin or bot
	contact *string
	admin   *int64
}

func teammate(number int64) author { return author{kind: "admin", admin: &number} }

// part is something new in a conversation.
type part struct {
	kind   string
	public bool
	author
	body, text *string
	options    []option
	choice     *string
	assignedTo *int64
	files      []files.File
	at         *time.Time // now without one
}

// add writes a part, with the state that the conversation has now, and returns its id.
func (t *talk) add(ctx context.Context, tx pgx.Tx, p part) (int64, error) {
	t.changed = true
	var options any
	if len(p.options) > 0 {
		options = p.options
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO conversation_parts (conversation_id, kind, public, author_type, contact_id, admin, body, body_text, options, choice, assigned_to, state, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, coalesce($13, now())) RETURNING id`,
		t.id, p.kind, p.public, p.author.kind, p.contact, p.admin, p.body, p.text, options, p.choice, p.assignedTo, t.state, p.at).Scan(&id)
	if err != nil {
		return 0, err
	}
	for i, f := range p.files {
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_files (id, part_id, position, name, content_type, width, height, data) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			newID(), id, i, f.Name, f.Type, f.Width, f.Height, f.Data); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Wake opens snoozed conversations when their time comes, until ctx ends. Every server
// does this: each conversation still opens once.
func Wake(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if err := WakeDue(ctx, db); err != nil && ctx.Err() == nil {
			slog.Warn("snoozed conversations can't be opened", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// WakeDue opens the snoozed conversations whose time has come.
func WakeDue(ctx context.Context, db *pgxpool.Pool) error {
	for {
		n := 0
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "SELECT id FROM conversations WHERE state = 'snoozed' AND snoozed_until <= now() ORDER BY snoozed_until LIMIT 100 FOR UPDATE SKIP LOCKED")
			if err != nil {
				return err
			}
			due, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			n = len(due)
			for _, id := range due {
				t, err := open(ctx, tx, id)
				if err != nil {
					return err
				}
				t.become("open", nil)
				if _, err := t.add(ctx, tx, part{kind: "open", author: author{kind: "bot"}}); err != nil {
					return err
				}
				if err := t.store(ctx, tx); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil || n < 100 {
			return err
		}
	}
}
