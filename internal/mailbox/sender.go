package mailbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/richtext"
)

const (
	maxOutboxAttempts = 8
	outboxLease       = 2 * time.Minute
	// A notice can wait its own handoff delay and then that of an answer. Retries get a day more.
	maxOutboxAge  = (2*maxHandoffSec + 24*60*60) * time.Second
	maxReferences = 20
)

// EnqueueReply schedules an outbound customer email for a teammate's public
// reply inside the caller's write transaction. It reads the reply from emailable_parts
// so private notes can never be queued.
func EnqueueReply(ctx context.Context, tx pgx.Tx, convID, partID int64) error {
	return enqueue(ctx, tx, convID, partID, false)
}

// The caller holds the conversation lock for both kinds of delivery.
func enqueue(ctx context.Context, tx pgx.Tx, convID, partID int64, notice bool) error {
	var byEmail, widget, emailTicket bool
	var convMailboxID *int64
	var subject string
	err := tx.QueryRow(ctx, `SELECT p.by_email,c.from_widget,
		coalesce(k.channel='email',false),c.mailbox_id,c.subject
		FROM emailable_parts p JOIN conversations c ON c.id=p.conversation_id
		LEFT JOIN tickets k ON k.conversation_id=c.id
		WHERE p.id=$1 AND c.id=$2 AND p.author_type='admin' AND NOT p.redacted
			AND (p.kind='ticket_state')=$3 AND (NOT $3 OR p.state_category IN ('waiting_on_customer','resolved'))`, partID, convID, notice).
		Scan(&byEmail, &widget, &emailTicket, &convMailboxID, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if emailTicket && convMailboxID == nil {
		return nil
	}

	// Support answers are transactional, even for unsubscribed contacts.
	var toAddress, contact string
	if widget {
		err = tx.QueryRow(ctx, `SELECT id, email FROM contacts WHERE id = answered_contact($1)
			AND email IS NOT NULL AND NOT blocked AND NOT has_hard_bounced`, partID).Scan(&contact, &toAddress)
	} else {
		// A quiet message still determines who gets the next answer.
		err = tx.QueryRow(ctx, `SELECT c.id, c.email
			FROM customer_parts p
			JOIN conversation_contacts cc ON cc.conversation_id = p.conversation_id AND cc.contact_id = p.contact_id
			JOIN contacts c ON c.id = p.contact_id
			WHERE p.conversation_id = $1
				AND p.author_type IN ('user', 'lead')
				AND p.contact_id IS NOT NULL
				AND c.email IS NOT NULL
				AND NOT c.blocked
				AND NOT c.has_hard_bounced
			ORDER BY p.created_at DESC, p.id DESC
			LIMIT 1`, convID).Scan(&contact, &toAddress)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT c.id, c.email
				FROM conversation_contacts cc
				JOIN contacts c ON c.id = cc.contact_id
				WHERE cc.conversation_id = $1
					AND c.email IS NOT NULL
					AND NOT c.blocked
					AND NOT c.has_hard_bounced
				ORDER BY cc.added_at ASC, c.seq ASC
				LIMIT 1`, convID).Scan(&contact, &toAddress)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var mailboxID int64
	outKind := "reply"
	delaySeconds := 0

	if convMailboxID != nil && (!widget || byEmail) {
		err = tx.QueryRow(ctx, `SELECT id FROM mailboxes WHERE id = $1 AND enabled`, *convMailboxID).Scan(&mailboxID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	} else {
		// Widget / in-app conversation: queue delayed widget-to-email handoff
		// using the default enabled mailbox, if one is configured.
		err = tx.QueryRow(ctx, `SELECT id, handoff_delay_seconds FROM mailboxes WHERE is_default AND enabled LIMIT 1`).
			Scan(&mailboxID, &delaySeconds)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if widget && byEmail {
			delaySeconds = 0
		} else {
			outKind = "handoff"
		}
	}

	if notice {
		if outKind == "reply" {
			delaySeconds = 60
		}
		outKind = "state"
	}
	_, err = tx.Exec(ctx, `INSERT INTO email_outbox
		(mailbox_id, conversation_id, part_id, to_address, subject, kind, send_at, contact_id)
		VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(secs => $7), $8)
		ON CONFLICT (part_id) DO NOTHING`,
		mailboxID, convID, partID, toAddress, subject, outKind, delaySeconds, contact)
	return err
}

// SawAnswers cancels only the handoffs and notices this visitor has seen.
func SawAnswers(ctx context.Context, tx pgx.Tx, conversation int64, contact string, part int64) error {
	_, err := tx.Exec(ctx, `UPDATE email_outbox SET cancelled_at = now()
		WHERE conversation_id = $1 AND contact_id = $2 AND part_id <= $3 AND kind IN ('handoff','state')
			AND sent_at IS NULL AND cancelled_at IS NULL`, conversation, contact, part)
	return err
}

// AddressTyped also catches answers written before the visitor gave an address.
func AddressTyped(ctx context.Context, tx pgx.Tx, contact string) error {
	if _, err := tx.Exec(ctx, `UPDATE email_outbox e SET to_address = c.email
		FROM contacts c JOIN conversation_contacts cc ON cc.contact_id = c.id
		JOIN conversations v ON v.id = cc.conversation_id
		WHERE c.id = $1 AND e.contact_id = c.id AND c.email IS NOT NULL
			AND v.id = e.conversation_id AND v.from_widget AND e.kind <> 'state'
			AND e.sent_at IS NULL AND e.cancelled_at IS NULL`, contact); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT p.conversation_id, p.id FROM conversation_contacts cc
		JOIN conversations v ON v.id = cc.conversation_id
		JOIN emailable_parts p ON p.conversation_id = v.id
		WHERE cc.contact_id = $1 AND v.from_widget AND p.author_type = 'admin' AND p.kind <> 'ticket_state' AND NOT p.redacted
			AND p.id > coalesce(cc.seen_part, 0) AND answered_contact(p.id) = $1
			AND NOT EXISTS (SELECT FROM email_outbox WHERE part_id = p.id)
		ORDER BY p.id`, contact)
	if err != nil {
		return err
	}
	parts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Conversation, Part int64 }])
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := EnqueueReply(ctx, tx, p.Conversation, p.Part); err != nil {
			return err
		}
	}
	return nil
}

// CancelHandoff preserves activity-based cancellation outside widget chats.
func CancelHandoff(ctx context.Context, tx pgx.Tx, convID int64) error {
	_, err := tx.Exec(ctx, `UPDATE email_outbox
		SET cancelled_at = now()
		WHERE conversation_id = $1 AND kind = 'handoff' AND sent_at IS NULL AND cancelled_at IS NULL
			AND NOT (SELECT from_widget FROM conversations WHERE id = $1)`,
		convID)
	return err
}

// DropOutbox cancels all unsent outbound emails after a backup restore so old
// replies are not sent again.
func DropOutbox(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `UPDATE email_outbox
		SET cancelled_at = now(), last_error = 'dropped after backup restore'
		WHERE sent_at IS NULL AND cancelled_at IS NULL`)
	return err
}

// Worker delivers due outbound customer emails from email_outbox over SMTP.
type Worker struct {
	DB   *pgxpool.Pool
	Mail *mail.Sender
	Now  func() time.Time
	// Test hooks run outside the claim transaction.
	BeforeClaim, AfterClaim func()
}

// Run polls email_outbox until ctx is cancelled.
func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := w.SendDue(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("outbound customer emails could not be sent", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type outboxJob struct {
	delivery       *delivery
	notice         *stateNotice
	id             int64
	mailboxID      int64
	conversationID int64
	partID         int64
	toAddress      string
	subject        string
	kind           string
	attempts       int
	createdAt      time.Time
	now            time.Time
	// While the row has this send_at, no other worker has taken it over.
	lease time.Time
}

// SendDue sends every due row currently in email_outbox.
func (w Worker) SendDue(ctx context.Context) error {
	if w.Mail == nil {
		return nil
	}
	for ctx.Err() == nil {
		if w.BeforeClaim != nil {
			w.BeforeClaim()
		}
		job, err := w.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if job.id == 0 {
			continue
		}
		if w.AfterClaim != nil {
			w.AfterClaim()
		}
		whole := context.WithoutCancel(ctx)
		if err := w.deliverOne(whole, job); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (w Worker) claim(ctx context.Context) (outboxJob, error) {
	var job outboxJob
	err := pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		var err error
		if job.now, err = w.clock(ctx, tx); err != nil {
			return err
		}
		job.lease = job.now.Add(outboxLease)
		// Only the conversation is locked here. A writer may have changed the
		// outbox while we were finding it, so read the due row again below.
		var ticket bool
		err = tx.QueryRow(ctx, `SELECT c.id
		FROM email_outbox e JOIN conversations c ON c.id=e.conversation_id
		WHERE e.sent_at IS NULL AND e.cancelled_at IS NULL AND e.send_at<=$1
		ORDER BY e.send_at,e.id LIMIT 1 FOR UPDATE OF c SKIP LOCKED`, job.now).Scan(&job.conversationID)
		if err != nil {
			return err
		}
		var due int64
		err = tx.QueryRow(ctx, `SELECT id, EXISTS(SELECT FROM tickets WHERE conversation_id=$1)
		FROM email_outbox WHERE conversation_id=$1
		AND sent_at IS NULL AND cancelled_at IS NULL AND send_at<=$2
		ORDER BY send_at,id LIMIT 1 FOR UPDATE`, job.conversationID, job.now).Scan(&due, &ticket)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if ticket {
			due, err = job.pair(ctx, tx, due)
			if err != nil || due == 0 {
				return err
			}
		}
		job.id = due
		err = tx.QueryRow(ctx, `UPDATE email_outbox SET attempts=attempts+1,send_at=$2,state_part=$3
		WHERE id=$1 RETURNING mailbox_id, part_id, to_address, subject, kind, attempts, created_at`,
			job.id, job.lease, job.statePart()).Scan(&job.mailboxID, &job.partID,
			&job.toAddress, &job.subject, &job.kind, &job.attempts, &job.createdAt)
		if err != nil || !ticket {
			return err
		}
		// Freeze a ticket delivery while the state, answer and files still agree.
		reason, err := job.load(ctx, tx)
		if err != nil || reason == "" {
			return err
		}
		err = job.cancel(ctx, tx, reason)
		job.id = 0
		return err
	})
	return job, err
}

func (w Worker) clock(ctx context.Context, tx pgx.Tx) (now time.Time, err error) {
	if w.Now != nil {
		return w.Now(), nil
	}
	// Not now(), which is from before any wait for a lock.
	err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now, err
}

var errLeaseLost = errors.New("the lease has ended")

// renew reports whether this worker may still send. After the lease the row is claimed
// again, because an answer may have been removed and its notice sent alone.
func (w Worker) renew(ctx context.Context, job *outboxJob) (held bool, err error) {
	err = w.finish(ctx, *job, func(tx pgx.Tx) error {
		now, err := w.clock(ctx, tx)
		if err != nil {
			return err
		}
		if now.After(job.lease) {
			return errLeaseLost
		}
		rows := int64(1)
		if job.statePart() != nil {
			rows = 2
		}
		lease := now.Add(outboxLease)
		result, err := tx.Exec(ctx, `UPDATE email_outbox SET send_at=$3
			WHERE (id=$1 OR part_id=$2) AND send_at=$4 AND sent_at IS NULL`, job.id, job.statePart(), lease, job.lease)
		if err != nil {
			return err
		}
		if result.RowsAffected() != rows {
			return errLeaseLost
		}
		job.lease = lease
		return nil
	})
	if errors.Is(err, errLeaseLost) {
		return false, nil
	}
	return err == nil, err
}

type outboundAttachment struct {
	name        string
	contentType string
	data        []byte
}

type delivery struct {
	mb                            mailboxRow
	bodyHTML, bodyText, adminName *string
	attachments                   []outboundAttachment
}

type deliveryReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (job *outboxJob) load(ctx context.Context, db deliveryReader) (string, error) {
	// Never deliver ancient queued replies (e.g. if SMTP was turned on months later).
	if job.now.Sub(job.createdAt) > maxOutboxAge {
		return "expired before delivery", nil
	}

	// Strictly read from emailable_parts and customer_files views so private
	// notes and private files can never be sent.
	var bodyHTML, bodyText, adminName *string
	var redacted bool
	err := db.QueryRow(ctx,
		`SELECT body, body_text, admin_name, redacted FROM emailable_parts WHERE id = $1 AND conversation_id = $2
		 AND (kind='ticket_state')=$3`,
		job.partID, job.conversationID, job.kind == "state" && job.notice != nil).Scan(&bodyHTML, &bodyText, &adminName, &redacted)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && redacted) {
		return "part is no longer public or was redacted", nil
	}
	if err != nil {
		return "", err
	}

	var mb mailboxRow
	err = db.QueryRow(ctx,
		`SELECT id, name, address, reply_domain, reply_secret, enabled FROM mailboxes WHERE id = $1`,
		job.mailboxID).Scan(&mb.id, &mb.name, &mb.address, &mb.replyDomain, &mb.replySecret, &mb.enabled)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !mb.enabled) {
		return "mailbox is disabled or deleted", nil
	}
	if err != nil {
		return "", err
	}

	// Verify recipient contact is still deliverable (not blocked or hard-bounced).
	var deliverable bool
	err = db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM conversation_contacts cc
		JOIN contacts c ON c.id = cc.contact_id
		JOIN email_outbox e ON e.id = $3 AND (e.contact_id IS NULL OR e.contact_id = c.id)
		WHERE cc.conversation_id = $1 AND c.email = lower($2) AND e.cancelled_at IS NULL
			AND NOT c.blocked AND NOT c.has_hard_bounced
	)`, job.conversationID, job.toAddress, job.id).Scan(&deliverable)
	if err != nil {
		return "", err
	}
	if !deliverable {
		return "contact is no longer deliverable", nil
	}

	fileRows, err := db.Query(ctx,
		`SELECT name, content_type, data FROM customer_files WHERE part_id = $1 ORDER BY position ASC`,
		job.partID)
	if err != nil {
		return "", err
	}
	attachments, err := pgx.CollectRows(fileRows, func(r pgx.CollectableRow) (outboundAttachment, error) {
		var a outboundAttachment
		err := r.Scan(&a.name, &a.contentType, &a.data)
		return a, err
	})
	if err != nil {
		return "", err
	}

	job.delivery = &delivery{mb, bodyHTML, bodyText, adminName, attachments}
	return "", nil
}

func (w Worker) deliverOne(ctx context.Context, job outboxJob) error {
	if job.delivery == nil {
		reason, err := job.load(ctx, w.DB)
		if err != nil {
			return w.retryJob(ctx, job, err)
		}
		if reason != "" {
			return w.cancelJob(ctx, job, reason)
		}
	}
	d := job.delivery
	mb := d.mb
	// Load prior thread Message-IDs for In-Reply-To and References headers.
	refRows, err := w.DB.Query(ctx,
		`SELECT message_id FROM email_messages WHERE conversation_id = $1 ORDER BY created_at ASC, id ASC`,
		job.conversationID)
	if err != nil {
		return w.retryJob(ctx, job, err)
	}
	priorIDs, err := pgx.CollectRows(refRows, pgx.RowTo[string])
	if err != nil {
		return w.retryJob(ctx, job, err)
	}
	if len(priorIDs) > maxReferences {
		priorIDs = priorIDs[len(priorIDs)-maxReferences:]
	}

	replyDomain := ReplyDomain(mb.address, mb.replyDomain)
	replyTo := FormatReplyAddress(job.conversationID, mb.id, mb.replySecret, replyDomain)
	messageID := fmt.Sprintf("reply-%d-%d-%s@%s", job.conversationID, job.partID, randomHex(6), replyDomain)
	inReplyTo := ""
	if len(priorIDs) > 0 {
		inReplyTo = priorIDs[len(priorIDs)-1]
	}
	subject := replySubject(job.subject, job.conversationID)

	htmlStr := ""
	if d.bodyHTML != nil {
		htmlStr = *d.bodyHTML
	}
	textStr := ""
	if d.bodyText != nil {
		textStr = *d.bodyText
	} else if htmlStr != "" {
		textStr = richtext.Text(htmlStr)
	}
	if textStr == "" && len(d.attachments) > 0 {
		textStr = "(attachment)"
	}

	if job.notice != nil {
		textStr, htmlStr = job.notice.appendTo(textStr, htmlStr)
	}
	senderName := mb.name
	if d.adminName != nil && strings.TrimSpace(*d.adminName) != "" {
		senderName = strings.TrimSpace(*d.adminName) + " (" + mb.name + ")"
	}

	rawBytes, err := buildOutboundRFC5322(outboundEmail{
		fromName:    senderName,
		fromAddress: mb.address,
		replyTo:     replyTo,
		toAddress:   job.toAddress,
		subject:     subject,
		messageID:   messageID,
		inReplyTo:   inReplyTo,
		references:  priorIDs,
		date:        job.now,
		bodyText:    textStr,
		bodyHTML:    htmlStr,
		attachments: d.attachments,
	})
	if err != nil {
		return w.cancelJob(ctx, job, err.Error())
	}

	if held, err := w.renew(ctx, &job); err != nil || !held {
		return err
	}
	sendErr := w.Mail.SendRaw(ctx, mb.address, job.toAddress, rawBytes)
	switch {
	case sendErr == nil:
		return w.markSent(ctx, job, mb.id, mb.address, subject, messageID, inReplyTo, priorIDs)
	case errors.Is(sendErr, mail.ErrUnsure) && job.statePart() != nil:
		// SMTP might have accepted both. Retrying just the notice could duplicate it.
		return w.finish(ctx, job, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE email_outbox SET cancelled_at=now(),last_error=$3
				WHERE (id=$1 OR part_id=$2) AND sent_at IS NULL AND cancelled_at IS NULL AND send_at=$4`, job.id, job.statePart(), cleanHeaderLine(sendErr.Error(), 500), job.lease)
			return err
		})
	case errors.Is(sendErr, mail.ErrRefused), errors.Is(sendErr, mail.ErrUnsure):
		slog.Warn("outbound customer email refused", "outbox_id", job.id, "conversation_id", job.conversationID, "error", sendErr)
		return w.cancelJob(ctx, job, sendErr.Error())
	default:
		slog.Warn("outbound customer email will retry", "outbox_id", job.id, "conversation_id", job.conversationID, "error", sendErr)
		return w.retryJob(ctx, job, sendErr)
	}
}

func (w Worker) markSent(ctx context.Context, job outboxJob, mailboxID int64, fromAddr, subject, messageID, inReplyTo string, refs []string) error {
	if refs == nil {
		refs = []string{}
	}
	return w.finish(ctx, job, func(tx pgx.Tx) error {
		// Whoever holds it by now, the letter is out.
		if _, err := tx.Exec(ctx,
			`UPDATE email_outbox SET sent_at = now(), cancelled_at = NULL, last_error = '' WHERE id = $1 OR part_id=$2`,
			job.id, job.statePart()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO email_messages
			(mailbox_id, conversation_id, part_id, direction, message_id, in_reply_to, references_ids, from_address, to_addresses, subject)
			VALUES ($1, $2, $3, 'outbound', $4, $5, $6, $7, $8, $9)
			ON CONFLICT (mailbox_id, message_id) DO NOTHING`,
			mailboxID, job.conversationID, job.partID, messageID, inReplyTo, refs, fromAddr, []string{job.toAddress}, subject); err != nil {
			return err
		}
		// Do NOT set conversations.mailbox_id on widget handoff: later widget
		// replies must keep using the handoff delay unless the customer replies
		// by email (which sets mailbox_id in Ingest).
		return nil
	})
}

// Match the lock order used by new replies, receipts and redactions.
func (w Worker) finish(ctx context.Context, job outboxJob, save func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM conversations WHERE id=$1 FOR UPDATE", job.conversationID); err != nil {
			return err
		}
		return save(tx)
	})
}

func (w Worker) cancelJob(ctx context.Context, job outboxJob, reason string) error {
	return w.finish(ctx, job, func(tx pgx.Tx) error { return job.cancel(ctx, tx, reason) })
}

func (job outboxJob) cancel(ctx context.Context, tx pgx.Tx, reason string) error {
	if _, err := tx.Exec(ctx, `UPDATE email_outbox SET cancelled_at=now(),last_error=$2,state_part=NULL
		WHERE id=$1 AND cancelled_at IS NULL AND sent_at IS NULL AND send_at=$3`, job.id, cleanHeaderLine(reason, 500), job.lease); err != nil {
		return err
	}
	return job.release(ctx, tx, time.Time{})
}

func (w Worker) retryJob(ctx context.Context, job outboxJob, cause error) error {
	msg := cleanHeaderLine(cause.Error(), 500)
	if job.attempts >= maxOutboxAttempts {
		return w.cancelJob(ctx, job, "gave up after retries: "+msg)
	}
	pause := min(time.Minute<<min(2*(job.attempts-1), 8), 4*time.Hour)
	return w.finish(ctx, job, func(tx pgx.Tx) error {
		retryAt := job.now.Add(pause)
		result, err := tx.Exec(ctx, `UPDATE email_outbox SET send_at=$2,last_error=$3,state_part=NULL
			WHERE id=$1 AND cancelled_at IS NULL AND sent_at IS NULL AND send_at=$4`, job.id, retryAt, msg, job.lease)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			// The answer was cancelled during delivery.
			retryAt = time.Time{}
		}
		return job.release(ctx, tx, retryAt)
	})
}

func replySubject(subject string, convID int64) string {
	s := cleanHeaderLine(subject, maxSubject)
	if s == "" {
		return "Support conversation #" + strconv.FormatInt(convID, 10)
	}
	if strings.HasPrefix(strings.ToLower(s), "re:") {
		return s
	}
	return "Re: " + s
}

type outboundEmail struct {
	fromName    string
	fromAddress string
	replyTo     string
	toAddress   string
	subject     string
	messageID   string
	inReplyTo   string
	references  []string
	date        time.Time
	bodyText    string
	bodyHTML    string
	attachments []outboundAttachment
}

var outboundHTMLPage = template.Must(template.New("reply").Parse(`<!DOCTYPE html>
<html>
<head><meta charset="utf-8"><meta name="color-scheme" content="light dark"></head>
<body style="margin:20px;max-width:600px;font-family:sans-serif;font-size:15px;line-height:1.5">
{{.Body}}
</body>
</html>
`))

func buildOutboundRFC5322(m outboundEmail) ([]byte, error) {
	altBody, altBoundary, err := buildAlternativePart(m.bodyText, m.bodyHTML)
	if err != nil {
		return nil, err
	}

	var body bytes.Buffer
	contentType := `multipart/alternative; boundary="` + altBoundary + `"`
	if len(m.attachments) > 0 {
		mixed := multipart.NewWriter(&body)
		altPart, err := mixed.CreatePart(textproto.MIMEHeader{
			"Content-Type": {contentType},
		})
		if err != nil {
			return nil, err
		}
		if _, err := altPart.Write(altBody); err != nil {
			return nil, err
		}
		for _, att := range m.attachments {
			ct := att.contentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			disp := mime.FormatMediaType("attachment", map[string]string{"filename": att.name})
			// It can't be folded. The end stays, because it says what kind of file it is.
			for name := []rune(att.name); len(disp) > 900 && len(name) > 1; {
				name = name[len(name)/4+1:]
				disp = mime.FormatMediaType("attachment", map[string]string{"filename": string(name)})
			}
			if disp == "" {
				disp = `attachment; filename="file"`
			}
			p, err := mixed.CreatePart(textproto.MIMEHeader{
				"Content-Type":              {ct},
				"Content-Disposition":       {disp},
				"Content-Transfer-Encoding": {"base64"},
			})
			if err != nil {
				return nil, err
			}
			if err := writeWrappedBase64(p, att.data); err != nil {
				return nil, err
			}
		}
		if err := mixed.Close(); err != nil {
			return nil, err
		}
		contentType = `multipart/mixed; boundary="` + mixed.Boundary() + `"`
	} else {
		body.Write(altBody)
	}

	var out bytes.Buffer
	header := func(name, value string) {
		out.WriteString(name + ": " + value + "\r\n")
	}
	header("From", fold((&netmail.Address{Name: cleanHeaderLine(m.fromName, 120), Address: m.fromAddress}).String()))
	header("To", (&netmail.Address{Address: m.toAddress}).String())
	header("Reply-To", (&netmail.Address{Address: m.replyTo}).String())
	header("Subject", encodeRFC2047Subject(m.subject))
	header("Date", m.date.UTC().Format(time.RFC1123Z))
	header("Message-ID", "<"+m.messageID+">")
	if m.inReplyTo != "" {
		header("In-Reply-To", "<"+m.inReplyTo+">")
	}
	if len(m.references) > 0 {
		wrapped := make([]string, len(m.references))
		for i, id := range m.references {
			wrapped[i] = "<" + id + ">"
		}
		header("References", fold(strings.Join(wrapped, " ")))
	}
	header("MIME-Version", "1.0")
	header("Content-Type", contentType)
	out.WriteString("\r\n")
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// fold breaks a long header at its spaces. SMTP allows 998 characters in a line, and
// RFC 5322 recommends 78.
func fold(value string) string {
	var out strings.Builder
	length := 0
	for i, word := range strings.Split(value, " ") {
		switch {
		case i == 0:
			length = len("References: ")
		case length+1+len(word) > 78 && word != "":
			out.WriteString("\r\n ")
			length = 1
		default:
			out.WriteString(" ")
			length++
		}
		out.WriteString(word)
		length += len(word)
	}
	return out.String()
}

func buildAlternativePart(bodyText, bodyHTML string) ([]byte, string, error) {
	var buf bytes.Buffer
	parts := multipart.NewWriter(&buf)

	writeQP := func(mediaType, content string) error {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {mediaType + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(content)); err != nil {
			return err
		}
		return qp.Close()
	}

	if err := writeQP("text/plain", bodyText+"\n"); err != nil {
		return nil, "", err
	}
	if bodyHTML == "" {
		bodyHTML = richtext.FromText(bodyText)
	}
	var rendered bytes.Buffer
	// The reply was sanitized by richtext.Clean. State names were HTML-escaped.
	if err := outboundHTMLPage.Execute(&rendered, map[string]any{
		"Body": template.HTML(bodyHTML),
	}); err != nil {
		return nil, "", err
	}
	if err := writeQP("text/html", rendered.String()); err != nil {
		return nil, "", err
	}
	if err := parts.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), parts.Boundary(), nil
}

func encodeRFC2047Subject(subject string) string {
	encoded := mime.BEncoding.Encode("utf-8", subject)
	return strings.ReplaceAll(encoded, "?= =?", "?=\r\n =?")
}

func writeWrappedBase64(w interface{ Write([]byte) (int, error) }, data []byte) error {
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 76 {
		if _, err := w.Write([]byte(encoded[:76] + "\r\n")); err != nil {
			return err
		}
		encoded = encoded[76:]
	}
	if len(encoded) > 0 {
		if _, err := w.Write([]byte(encoded + "\r\n")); err != nil {
			return err
		}
	}
	return nil
}
