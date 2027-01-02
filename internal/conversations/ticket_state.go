package conversations

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/tickets"
)

type ticket struct {
	kind       int64
	state      tickets.State
	fields     tickets.Values
	company    *string
	changed    bool
	keepClosed bool // The same request assigned and closed or snoozed it.
}

// Read the current state independently of the type. A type can stop using it.
func (t *talk) loadTicket(ctx context.Context, tx pgx.Tx, lock bool) error {
	var k ticket
	s := &k.state
	query := `SELECT k.type,k.fields,k.company_id,s.id,s.category,s.name,s.customer_name,s.archived
 FROM tickets k JOIN ticket_states s ON s.id=k.state WHERE k.conversation_id=$1`
	if lock {
		query += " FOR UPDATE OF k"
	}
	err := tx.QueryRow(ctx, query, t.id).
		Scan(&k.kind, &k.fields, &k.company, &s.ID, &s.Category, &s.Name, &s.CustomerName, &s.Archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil {
		t.ticket = &k
	}
	return err
}

func (t *talk) resolved() bool { return t.ticket != nil && t.ticket.state.Category == "resolved" }

// The message itself already opens the conversation and starts its clocks.
func (t *talk) heardFrom(ctx context.Context, tx pgx.Tx) error {
	if t.ticket != nil && (t.resolved() || t.ticket.state.Category == "waiting_on_customer") {
		return t.progress(ctx, tx, author{kind: "bot"})
	}
	return nil
}

func (t *talk) progress(ctx context.Context, tx pgx.Tx, by author) error {
	typ, err := t.ticketType(ctx, tx, t.ticket.kind)
	if err != nil {
		return err
	}
	to, ok := typ.First("in_progress")
	if !ok {
		return httpapi.Fail(400, "This type needs an in-progress state.")
	}
	return t.setState(ctx, tx, to, by)
}

func (t *talk) setState(ctx context.Context, tx pgx.Tx, to tickets.State, by author) error {
	k := t.ticket
	if k.state.ID == to.ID {
		return nil
	}
	var before *int64
	if k.state.ID != 0 {
		before = new(k.state.ID)
		if _, err := tx.Exec(ctx, "UPDATE tickets SET state=$2 WHERE conversation_id=$1", t.id, to.ID); err != nil {
			return err
		}
		k.changed = true
	}
	k.state = to
	id, err := t.add(ctx, tx, part{kind: "ticket_state", public: !t.internal, author: by, stateID: &to.ID, previousState: before})
	if err != nil {
		return err
	}
	if !t.internal && !t.quiet && by.kind == "admin" && t.onState != nil && (t.resolved() || to.Category == "waiting_on_customer") {
		return t.onState(ctx, tx, t.id, id)
	}
	return nil
}

// Apply the two choices together so an explicit close or snooze wins over reopening.
func (t *talk) transition(ctx context.Context, tx pgx.Tx, p *part, to *tickets.State, open *bool, until *time.Time) error {
	if until != nil && (open != nil && !*open || !until.After(time.Now())) || to != nil && to.Category == "resolved" && (until != nil || open != nil && *open) {
		return httpapi.Fail(400, "Choose compatible ticket and conversation states.")
	}
	by := p.author
	wasResolved := t.resolved()
	if to != nil {
		if err := t.setState(ctx, tx, *to, by); err != nil {
			return err
		}
		if t.resolved() {
			open = new(false)
		} else if wasResolved && open == nil && until == nil {
			open = new(true)
		}
	} else if wasResolved && (until != nil || open != nil && *open) {
		if err := t.progress(ctx, tx, by); err != nil {
			return err
		}
	}
	if t.ticket != nil {
		t.ticket.keepClosed = until != nil || open != nil && !*open
	}
	switch {
	case until != nil:
		if t.snoozedUntil != nil && t.snoozedUntil.Equal(*until) {
			return nil
		}
		t.become("snoozed", until)
		p.kind = "snoozed"
	case open != nil && !*open && (t.state != "closed" || p.body != nil):
		t.become("closed", nil)
		t.waitingSince = nil
		p.kind, p.public = "close", p.body != nil
	case open != nil && *open && t.state != "open":
		t.become("open", nil)
		p.kind = "open"
	}
	return nil
}

// Assignment normally reopens a conversation, except when the ticket must stay shut.
func (t *talk) assignmentReopens() bool {
	return t.state != "open" && !t.resolved() && (t.ticket == nil || !t.ticket.keepClosed)
}

func (t *talk) assignmentKind() string {
	if !t.assignmentReopens() {
		return "assignment"
	}
	t.become("open", nil)
	return "assign_and_reopen"
}
