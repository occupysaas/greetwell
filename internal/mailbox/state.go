package mailbox

import (
	"context"
	"errors"
	"html"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/richtext"
)

// EnqueueState schedules a separate notice so an answer can be removed independently.
func EnqueueState(ctx context.Context, tx pgx.Tx, conversation, part int64) error {
	return enqueue(ctx, tx, conversation, part, true)
}

type stateNotice struct {
	id, part                     int64
	sendAt                       time.Time
	language, typeName, category string
	name                         *string
}

func (j outboxJob) statePart() *int64 {
	if j.notice == nil || j.notice.id == j.id {
		return nil
	}
	return &j.notice.part
}

// A second worker must see both leases or neither. A later state, even a
// silent one, supersedes this notice without affecting an answer.
func (j *outboxJob) pair(ctx context.Context, tx pgx.Tx, due int64) (int64, error) {
	var n stateNotice
	var answer *int64
	var answerAt *time.Time
	err := tx.QueryRow(ctx, `SELECT e.id,e.part_id,e.send_at,w.languages[1],y.name,p.state_category,p.customer_name,a.id,a.send_at
		FROM email_outbox e
		JOIN emailable_parts p ON p.id=e.part_id AND p.conversation_id=e.conversation_id
		JOIN tickets k ON k.conversation_id=e.conversation_id
		JOIN ticket_types y ON y.id=k.type
		JOIN conversation_contacts cc ON cc.conversation_id=e.conversation_id AND cc.contact_id=e.contact_id
		JOIN contacts c ON c.id=cc.contact_id
		JOIN mailboxes m ON m.id=e.mailbox_id
		CROSS JOIN widget_settings w
		LEFT JOIN LATERAL (
			SELECT r.id,r.send_at FROM email_outbox r
			JOIN emailable_parts b ON b.id=r.part_id AND b.conversation_id=r.conversation_id
			WHERE r.conversation_id=e.conversation_id AND r.kind<>'state'
				AND b.kind<>'ticket_state' AND b.author_type='admin' AND NOT b.redacted
				AND r.contact_id=e.contact_id AND r.to_address=e.to_address
				AND r.mailbox_id=e.mailbox_id AND b.by_email=p.by_email
				AND r.cancelled_at IS NULL AND r.sent_at IS NULL AND (r.attempts=0 OR r.send_at<=$3)
				AND (e.id=$2 OR r.id=$2) AND r.created_at>=$4
			ORDER BY r.send_at,r.id LIMIT 1 FOR UPDATE OF r
		) a ON true
		WHERE e.conversation_id=$1 AND e.kind='state' AND (e.id=$2 OR a.id=$2)
			AND e.sent_at IS NULL AND e.cancelled_at IS NULL AND (e.attempts=0 OR e.send_at<=$3)
			AND e.created_at>=$4 AND m.enabled AND c.email=e.to_address AND NOT c.blocked AND NOT c.has_hard_bounced
			AND p.kind='ticket_state' AND p.author_type='admin' AND p.state_category IN ('waiting_on_customer','resolved')
			AND NOT p.redacted AND p.id>coalesce(cc.seen_part,0)
			AND NOT EXISTS(SELECT FROM customer_parts later WHERE later.conversation_id=e.conversation_id
				AND later.kind='ticket_state' AND later.id>p.id)
		FOR UPDATE OF e`, j.conversationID, due, j.now, j.now.Add(-maxOutboxAge)).
		Scan(&n.id, &n.part, &n.sendAt, &n.language, &n.typeName, &n.category, &n.name, &answer, &answerAt)
	if errors.Is(err, pgx.ErrNoRows) {
		result, err := tx.Exec(ctx, "UPDATE email_outbox SET cancelled_at=now() WHERE id=$1 AND kind='state'", due)
		if result.RowsAffected() != 0 {
			return 0, err
		}
		return due, err
	}
	if err != nil {
		return 0, err
	}
	j.notice = &n
	if answer == nil {
		return due, nil
	}
	if answerAt.After(j.now) {
		// An answer is never sent early. The notice waits to go with it.
		_, err = tx.Exec(ctx, "UPDATE email_outbox SET send_at=$2 WHERE id=$1", n.id, answerAt)
		return 0, err
	}
	_, err = tx.Exec(ctx, "UPDATE email_outbox SET send_at=$2,attempts=attempts+1 WHERE id=$1", n.id, j.lease)
	return *answer, err
}

func (j outboxJob) release(ctx context.Context, tx pgx.Tx, retryAt time.Time) error {
	if j.statePart() == nil {
		return nil
	}
	// Keep the notice with a retry, but never before its own deadline: the answer can
	// still be removed, and takes the notice along whenever it goes.
	if retryAt.Before(j.notice.sendAt) {
		retryAt = j.notice.sendAt
	}
	_, err := tx.Exec(ctx, `UPDATE email_outbox SET send_at=$2,attempts=attempts-1
		WHERE id=$1 AND sent_at IS NULL AND cancelled_at IS NULL AND send_at=$3`, j.notice.id, retryAt, j.lease)
	return err
}

func (n stateNotice) appendTo(text, page string) (string, string) {
	line := n.typeName + " — " + mail.TicketState(n.language, n.category, n.name)
	if page == "" {
		page = richtext.FromText(text)
	}
	if text != "" {
		text += "\n\n"
	}
	return text + line, page + `<p dir="` + mail.Direction(n.language) + `">` + html.EscapeString(line) + "</p>"
}
