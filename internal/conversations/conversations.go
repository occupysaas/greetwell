// Package conversations keeps what customers and teammates write to each other.
//
// Whatever is sent or shown to customers must read the views customer_parts and
// customer_files, never the tables: those have the private notes.
package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/notifications"
	"github.com/occupysaas/greetwell/internal/teams"
)

// Service answers the operations about conversations.
type Service struct {
	DB            *pgxpool.Pool
	Email         bool
	Now           func() time.Time
	Auth          *auth.Service
	Pictures      *files.Fetcher
	OnTicketState func(ctx context.Context, tx pgx.Tx, conversation, part int64) error
	// OnPublicReply is called inside the write transaction after a teammate
	// posts a public reply (never for private notes).
	OnPublicReply func(ctx context.Context, tx pgx.Tx, conversationID, partID int64) error
	OnSeen        func(context.Context, pgx.Tx, int64, string, int64) error
	OnAddress     func(context.Context, pgx.Tx, string) error
	// Only non-widget conversations cancel handoffs on any activity.
	OnCustomerActivity func(ctx context.Context, tx pgx.Tx, conversationID int64) error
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
	mux.HandleFunc("POST /conversations/{conversation_id}/convert", s.may(edit, s.convertTicket))
	mux.HandleFunc("POST /tickets/search", s.may(see, s.searchTickets))
	mux.HandleFunc("POST /tickets/{ticket_id}/reply", s.may(edit, s.reply))
	mux.HandleFunc("DELETE /tickets/{ticket_id}", s.may(remove, s.delete))
	mux.HandleFunc("POST /tickets/{ticket_id}/tags", s.may(edit, s.attachTag))
	mux.HandleFunc("DELETE /tickets/{ticket_id}/tags/{tag_id}", s.may(edit, s.detachTag))
	mux.HandleFunc("POST "+auth.Path+"/tickets", s.may(edit, s.createTicket))
	mux.HandleFunc("POST "+auth.Path+"/inbox/{id}/ticket", s.may(edit, s.convertTicket))
	mux.HandleFunc("GET "+auth.Path+"/inbox/{id}/ticket", s.may(see, s.getTicket))
	mux.HandleFunc("PUT "+auth.Path+"/inbox/{id}/ticket", s.may(edit, s.updateTicket))
	mux.HandleFunc("PUT "+auth.Path+"/inbox/{id}/links/{other}", s.may(edit, s.link))
	mux.HandleFunc("DELETE "+auth.Path+"/inbox/{id}/links/{other}", s.may(edit, s.link))
	mux.HandleFunc("POST /tickets", s.may(edit, s.createTicket))
	mux.HandleFunc("GET /tickets/{ticket_id}", s.may(see, s.getTicket))
	mux.HandleFunc("PUT /tickets/{ticket_id}", s.may(edit, s.updateTicket))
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
	mux.HandleFunc("POST /conversations/{conversation_id}/tags", s.may(edit, s.attachTag))
	mux.HandleFunc("DELETE /conversations/{conversation_id}/tags/{tag_id}", s.may(edit, s.detachTag))
	mux.HandleFunc("POST /messages", s.may(edit, s.message))
	mux.HandleFunc("GET "+auth.Path+"/files/{id}", s.may(see, s.file))
	mux.HandleFunc("GET "+auth.Path+"/inbox", s.may(see, s.inbox))
	mux.HandleFunc("GET "+auth.Path+"/conversation-search", s.may(see, s.find))
	mux.HandleFunc("GET "+auth.Path+"/inbox/{id}", s.may(see, s.inboxOne))
	mux.HandleFunc("GET "+auth.Path+"/inbox-views", s.may(see, s.views))
	mux.HandleFunc("POST "+auth.Path+"/inbox-views", s.may(see, s.saveView))
	mux.HandleFunc("PUT "+auth.Path+"/inbox-views/{id}", s.may(see, s.saveView))
	mux.HandleFunc("DELETE "+auth.Path+"/inbox-views/{id}", s.may(see, s.deleteView))
	mux.HandleFunc("GET "+auth.Path+"/inbox/{id}/colleagues", s.may(edit, s.listColleagues))
	mux.HandleFunc("POST "+auth.Path+"/inbox/{id}/notes", s.may(edit, s.note))
	mux.HandleFunc("POST "+auth.Path+"/inbox/{id}/replies", s.may(edit, s.inboxReply))
	mux.HandleFunc("PUT "+auth.Path+"/inbox/{id}/seen", s.may(see, s.saw))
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
	types           ticketTypes
	ticket          *ticket
	internal, quiet bool
	onState         func(context.Context, pgx.Tx, int64, int64) error
	id              int64
	state           string
	snoozedUntil    *time.Time
	waitingSince    *time.Time
	read            bool
	// title, assignee, team and custom attributes.
	title       *string
	assignee    *int64
	team        *int64
	customAttrs map[string]any
	// queued waits until someone in the team is free.
	queued bool
	// from is the team before the change.
	from *int64
	// due is when the first response target is due.
	due *time.Time
	// wrote is when something was written last, if that is new.
	wrote *time.Time
	// changed is set by everything that has to be stored.
	changed bool
	// heard and given are the newest message from a contact and assignment to someone
	// else, and by the teammates who wrote. They are for tell.
	heard *int64
	given *assigned
	by    []int64
	// heardAt and answered are for the clocks: when the contact wrote, and that a teammate
	// wrote to them.
	heardAt  *time.Time
	answered bool
}

// assigned is a part that gave the conversation to someone.
type assigned struct{ part, person int64 }

// open reads and locks a conversation, if the condition sees allows it.
func open(ctx context.Context, tx pgx.Tx, id int64, sees string) (*talk, error) {
	return readTalk(ctx, tx, id, sees, true)
}

func readTalk(ctx context.Context, tx pgx.Tx, id int64, sees string, lock bool) (*talk, error) {
	t := &talk{id: id}
	var rawAttrs []byte
	query := "SELECT internal, state, snoozed_until, waiting_since, read, title, assignee, team, team, queued, due_at, custom_attributes FROM conversations c WHERE id = $1 AND " + sees
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, id).
		Scan(&t.internal, &t.state, &t.snoozedUntil, &t.waitingSince, &t.read, &t.title, &t.assignee, &t.team, &t.from, &t.queued, &t.due, &rawAttrs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errConversation
	}
	t.customAttrs = contacts.ParseStoredAttributes(rawAttrs)
	if err != nil {
		return nil, err
	}
	return t, t.loadTicket(ctx, tx, lock)
}

func (t *talk) store(ctx context.Context, tx pgx.Tx) error {
	if !t.changed {
		return nil
	}
	if !t.internal {
		if err := t.follow(ctx, tx); err != nil {
			return err
		}
	}
	attrs := t.customAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	rawAttrs, err := json.Marshal(attrs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE conversations SET state = $2, snoozed_until = $3, waiting_since = $4, read = $5, title = $6, assignee = $7, team = $8, queued = $9, active_at = greatest(active_at, $10), due_at = $11, custom_attributes = $12, updated_at = now() WHERE id = $1",
		t.id, t.state, t.snoozedUntil, t.waitingSince, t.read, t.title, t.assignee, t.team, t.queued && t.assignee == nil && t.team != nil && t.state == "open", t.wrote, t.due, rawAttrs)
	if err != nil {
		return err
	}
	if t.ticket != nil && t.ticket.changed {
		if _, err := tx.Exec(ctx, "UPDATE tickets SET changed_at=clock_timestamp() WHERE conversation_id=$1", t.id); err != nil {
			return err
		}
	}
	if t.quiet {
		return nil
	}
	return t.tell(ctx, tx)
}

// tell notifies those whom the new parts concern. The conversation must be saved.
func (t *talk) tell(ctx context.Context, tx pgx.Tx) error {
	for _, person := range t.by {
		if err := notifications.Looked(ctx, tx, person, t.id); err != nil {
			return err
		}
	}
	var news []notifications.News
	given := t.given != nil && t.assignee != nil && *t.assignee == t.given.person
	if given {
		news = append(news, notifications.News{Conversation: t.id, Part: t.given.part, Kind: notifications.Assignment, To: []int64{t.given.person}})
	}
	switch {
	case t.heard == nil || given: // whoever gets the conversation needn't hear about the message too
	case t.assignee != nil:
		news = append(news, notifications.News{Conversation: t.id, Part: *t.heard, Kind: notifications.Message, To: []int64{*t.assignee}})
	default:
		news = append(news, notifications.News{Conversation: t.id, Part: *t.heard, Kind: notifications.Unassigned})
	}
	t.heard, t.given, t.by = nil, nil, nil
	for _, n := range news {
		if err := notifications.Tell(ctx, tx, n); err != nil {
			return err
		}
	}
	return nil
}

// become changes the state. until is only for snoozed.
func (t *talk) become(state string, until *time.Time) {
	if t.ticket != nil {
		t.ticket.changed = true
	}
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
	stateID, previousState, fieldID *int64
	value, previousValue            json.RawMessage
	byEmail                         bool
	kind                            string
	public                          bool
	author
	body, text *string
	options    []option
	choice     *string
	assignedTo *int64
	// assignedTeam is instead of assignedTo, and unassigned if it is neither.
	assignedTeam *int64
	unassigned   bool
	files        []files.File
	at           *time.Time // now without one
}

// add writes a part, with the state that the conversation has now, and returns its id.
func (t *talk) add(ctx context.Context, tx pgx.Tx, p part) (int64, error) {
	if t.internal && (p.public || p.contact != nil) {
		return 0, httpapi.Fail(400, "Internal tickets only take private notes.")
	}
	if t.ticket != nil && (p.kind == "assignment" || p.kind == "assign_and_reopen") {
		t.ticket.changed = true
	}
	t.changed = true
	var options any
	if len(p.options) > 0 {
		options = p.options
	}
	var id int64
	var at time.Time
	err := tx.QueryRow(ctx, `INSERT INTO conversation_parts (conversation_id, kind, public, author_type, contact_id, admin, body, body_text, options, choice, assigned_to, assigned_team, unassigned, state, created_at, by_email,
            may_email, ticket_state, ticket_state_before, ticket_field, ticket_value, ticket_value_before)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, coalesce($15, now()), $16 OR ($3 AND $4 = 'admin' AND goes_by_email($1)), $17, $18, $19, $20, $21, $22) RETURNING id, created_at`,
		t.id, p.kind, p.public, p.author.kind, p.contact, p.admin, p.body, p.text, options, p.choice, p.assignedTo, p.assignedTeam, p.unassigned, t.state, p.at, p.byEmail, !t.quiet, p.stateID, p.previousState, p.fieldID, p.value, p.previousValue).Scan(&id, &at)
	if err != nil {
		return 0, err
	}
	written := p.body != nil || len(p.files) > 0 || len(p.options) > 0
	if written && (t.wrote == nil || at.After(*t.wrote)) {
		t.wrote = &at
	}
	if p.assignedTo != nil && (p.admin == nil || *p.admin != *p.assignedTo) {
		t.given = &assigned{id, *p.assignedTo}
	}
	if written && p.admin != nil {
		t.by = append(t.by, *p.admin)
	}
	// Old messages, which a program adds, are no news.
	if written && p.contact != nil && time.Since(at) < 24*time.Hour {
		t.heard, t.heardAt = &id, &at
	}
	if written && p.kind != "ticket_state" && p.public && p.author.kind == "admin" {
		t.answered = true
	}
	for i, f := range p.files {
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_files (id, part_id, position, name, content_type, width, height, data) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			newID(), id, i, f.Name, f.Type, f.Width, f.Height, f.Data); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Wake opens snoozed conversations when their time comes, warns of response targets, and gives those that wait in a
// team to whoever is free, until ctx ends. Every server does this: each happens once.
func Wake(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if err := WakeDue(ctx, db); err != nil && ctx.Err() == nil {
			slog.Warn("snoozed conversations can't be opened", "error", err)
		}
		if err := Warn(ctx, db, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("response targets can't be checked", "error", err)
		}
		if err := ShareOut(ctx, db); err != nil && ctx.Err() == nil {
			slog.Warn("waiting conversations can't be shared out", "error", err)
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
				t, err := open(ctx, tx, id, "true")
				if err != nil {
					return err
				}
				t.become("open", nil)
				if _, err := t.add(ctx, tx, part{kind: "open", author: author{kind: "bot"}}); err != nil {
					return err
				}
				if err := t.reopened(ctx, tx); err != nil {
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

// ShareOut gives the conversations that wait in a team to whoever is free, oldest first.
func ShareOut(ctx context.Context, db *pgxpool.Pool) error {
	rows, err := db.Query(ctx, "SELECT DISTINCT team FROM conversations WHERE queued AND team IS NOT NULL")
	if err != nil {
		return err
	}
	waiting, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, team := range waiting {
		for given := true; given; {
			given = false
			err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				var id int64
				err := tx.QueryRow(ctx, "SELECT id FROM conversations WHERE queued AND team = $1 ORDER BY coalesce(waiting_since, created_at), id LIMIT 1 FOR UPDATE SKIP LOCKED", team).Scan(&id)
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				if err != nil {
					return err
				}
				t, err := open(ctx, tx, id, "true")
				if err != nil {
					return err
				}
				if err := t.share(ctx, tx); err != nil {
					return err
				}
				given = !t.queued
				return t.store(ctx, tx)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// share gives the conversation to the next person in its team. If nobody is free it
// waits.
func (t *talk) share(ctx context.Context, tx pgx.Tx) error {
	person, wait, err := teams.Next(ctx, tx, *t.team)
	if err != nil {
		return err
	}
	if t.queued != wait {
		t.queued, t.changed = wait, true
	}
	if person == nil {
		return nil
	}
	t.assignee = person
	_, err = t.add(ctx, tx, part{kind: "assignment", author: author{kind: "bot"}, assignedTo: person})
	return err
}

// reopened shares out a conversation that opened again and that nobody in its team has.
func (t *talk) reopened(ctx context.Context, tx pgx.Tx) error {
	if t.assignee != nil || t.team == nil {
		return nil
	}
	return t.share(ctx, tx)
}

// handOver takes the conversation from someone who is gone, or away and wanted that, when
// the contact writes. Its team shares it out again.
func (t *talk) handOver(ctx context.Context, tx pgx.Tx) error {
	if t.assignee == nil {
		return nil
	}
	var gone bool
	if err := tx.QueryRow(ctx, "SELECT NOT active OR (away AND hands_over) FROM users WHERE number = $1", *t.assignee).Scan(&gone); err != nil || !gone {
		return err
	}
	t.assignee = nil
	if _, err := t.add(ctx, tx, part{kind: "assignment", author: author{kind: "bot"}, unassigned: true}); err != nil || t.team == nil {
		return err
	}
	return t.share(ctx, tx)
}
