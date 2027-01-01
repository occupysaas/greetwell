package conversations

import (
	"cmp"
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/files"
)

// StartEmail creates a new customer-initiated conversation from an inbound
// email through start, so response-target clocks (V7), live updates (F5), and
// teammate notifications (N1) fire identically to every other channel.
func StartEmail(
	ctx context.Context,
	tx pgx.Tx,
	contactID, subject, bodyHTML, bodyText string,
	attached []files.File,
	mailboxID int64,
	at *time.Time,
) (convID, partID int64, err error) {
	with, err := identity{ID: contactID}.find(ctx, tx, 0)
	if err != nil {
		return 0, 0, err
	}
	if err := with.mayWrite(); err != nil {
		return 0, 0, err
	}
	p := part{byEmail: true, author: with.author(), files: attached, at: at}
	if bodyHTML != "" {
		p.body, p.text = &bodyHTML, &bodyText
	}
	convID, partID, err = start(ctx, tx, with, p, "open", subject)
	if err != nil {
		return 0, 0, err
	}
	if mailboxID > 0 {
		if _, err = tx.Exec(ctx, "UPDATE conversations SET mailbox_id = $2 WHERE id = $1", convID, mailboxID); err != nil {
			return 0, 0, err
		}
	}
	return convID, partID, nil
}

// AppendEmail adds a customer's email reply to an existing conversation through
// open, talk.add, and talk.store so V7 response-target clocks, reopening,
// handover, and N1 notifications all run atomically. The contact must already
// belong to conversation_contacts for convID.
func AppendEmail(
	ctx context.Context,
	tx pgx.Tx,
	convID int64,
	contactID, bodyHTML, bodyText string,
	attached []files.File,
	at *time.Time,
) (partID int64, err error) {
	t, err := open(ctx, tx, convID, "true")
	if err != nil {
		return 0, err
	}
	from, err := identity{ID: contactID}.find(ctx, tx, t.id)
	if err != nil {
		return 0, err
	}
	if err := from.mayWrite(); err != nil {
		return 0, err
	}
	p := part{
		byEmail: true,
		author:  from.author(),
		public:  true,
		kind:    "comment",
		files:   attached,
		at:      at,
	}
	if bodyHTML != "" {
		p.body, p.text = &bodyHTML, &bodyText
	}
	if t.state != "open" {
		t.become("open", nil)
		p.kind = "open"
	}
	t.read = false
	if t.waitingSince == nil {
		now := time.Now()
		t.waitingSince = cmp.Or(p.at, &now)
	}
	partID, err = t.add(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	if err := t.heardFrom(ctx, tx); err != nil {
		return 0, err
	}
	if p.kind == "open" {
		if err := t.reopened(ctx, tx); err != nil {
			return 0, err
		}
	}
	if err := t.handOver(ctx, tx); err != nil {
		return 0, err
	}
	if err := t.store(ctx, tx); err != nil {
		return 0, err
	}
	return partID, nil
}
