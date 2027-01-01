package notifications

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/mail"
)

const (
	// shown is how many conversations an email names. It counts the others.
	shown = 20
	// life is how long after the news an email still makes sense.
	life = 24 * time.Hour
	// kept is how long notifications stay in the list.
	kept = "interval '90 days'"
)

// Emails sends the emails that are due.
type Emails struct {
	DB *pgxpool.Pool
	// Mail is nil if email isn't set up. Then nothing waits to be sent.
	Mail *mail.Sender
	// Site is the public address without a final slash.
	Site string
	// Now is the clock, or nil for that of the database.
	Now func() time.Time
}

// Run sends emails until ctx ends, and finishes the one that it is sending. It deletes
// old notifications too. Every server may do this: each email goes out once.
func (e Emails) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := e.SendDue(ctx); err != nil && ctx.Err() == nil {
			slog.Error("emails to teammates were not sent", "error", err)
		}
		if _, err := e.DB.Exec(ctx, "DELETE FROM notifications WHERE id IN (SELECT id FROM notifications WHERE created_at < now() - "+kept+" LIMIT 1000 FOR UPDATE SKIP LOCKED)"); err != nil && ctx.Err() == nil {
			slog.Warn("old notifications can't be deleted", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SendDue sends until nothing is due. It stops early if the mail server doesn't work, so
// that one failure doesn't become one for each person.
func (e Emails) SendDue(ctx context.Context) error {
	for ctx.Err() == nil {
		b, err := e.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// From here on stopping would leave it unclear what was sent.
		whole := context.WithoutCancel(ctx)
		message, send, err := e.message(whole, &b)
		if err != nil {
			return errors.Join(err, e.again(whole, b))
		}
		if !send {
			continue
		}
		switch err := e.Mail.Send(whole, message); {
		case err == nil:
		case errors.Is(err, mail.ErrRefused), errors.Is(err, mail.ErrUnsure):
			slog.Warn("an email to a teammate won't be tried again", "person", b.person, "error", err)
		case errors.Is(err, mail.ErrLater):
			slog.Warn("an email to a teammate will be tried again", "person", b.person, "error", err)
			if err := e.again(whole, b); err != nil {
				return err
			}
		default:
			return errors.Join(err, e.again(whole, b))
		}
	}
	return ctx.Err()
}

// batch is what one email is about.
type batch struct {
	person   int64
	ids      []int64
	attempts int
	now      time.Time
}

// claim takes everything that is due for one person. Clearing the times first means that
// nothing is sent twice, even if this server stops or another one runs.
func (e Emails) claim(ctx context.Context) (b batch, err error) {
	// Stopping between the update and its answer would lose the email.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err = pgx.BeginFunc(ctx, e.DB, func(tx pgx.Tx) error {
		if e.Now != nil {
			b.now = e.Now()
		} else if err := tx.QueryRow(ctx, "SELECT now()").Scan(&b.now); err != nil {
			return err
		}
		// It never waits for someone who writes a notification now, so they can't block each other.
		rows, err := tx.Query(ctx, `UPDATE notifications SET email_at = NULL, emailed = true, email_attempts = email_attempts + 1
			WHERE id IN (SELECT id FROM notifications WHERE email_at <= $1 AND read_at IS NULL
				AND person = (SELECT person FROM notifications WHERE email_at <= $1 AND read_at IS NULL ORDER BY email_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				FOR UPDATE SKIP LOCKED)
			RETURNING id, person, email_attempts`, b.now)
		if err != nil {
			return err
		}
		var id int64
		var attempts int
		if _, err := pgx.ForEachRow(rows, []any{&id, &b.person, &attempts}, func() error {
			b.ids, b.attempts = append(b.ids, id), max(b.attempts, attempts)
			return nil
		}); err != nil {
			return err
		}
		if len(b.ids) == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
	return b, err
}

// again plans another try after a failure, with a pause that grows. After a day it gives up.
func (e Emails) again(ctx context.Context, b batch) error {
	pause := min(time.Minute<<min(2*(b.attempts-1), 8), 4*time.Hour)
	_, err := e.DB.Exec(ctx, `UPDATE notifications SET email_at = $2 WHERE id = ANY($1) AND read_at IS NULL AND created_at > $3`,
		b.ids, b.now.Add(pause), b.now.Add(-life))
	return err
}

// message writes the email about what is still news. It reads everything again: what was
// true five minutes ago may be private, done or someone else's now. b keeps only what the
// email is about.
func (e Emails) message(ctx context.Context, b *batch) (m mail.Message, send bool, err error) {
	people, err := sees(ctx, e.DB, func(u auth.User) bool { return u.Number == b.person })
	if err != nil {
		return m, false, err
	}
	type news struct {
		id           int64
		conversation *int64
		kind         string
		count        int
		customer, by *string
	}
	var found []news
	if e.Mail != nil && people != "" {
		rows, err := e.DB.Query(ctx, `SELECT u.email, coalesce(u.language, ''), n.id, n.conversation_id, n.kind, n.count, `+customerSQL+`, a.name
			FROM notifications n LEFT JOIN conversations c ON c.id = n.conversation_id CROSS JOIN LATERAL `+people+` v (person, sees)
			JOIN users u ON u.number = v.person LEFT JOIN conversation_parts p ON p.id = n.part_id LEFT JOIN users a ON a.number = p.admin
			WHERE n.id = ANY($1) AND n.read_at IS NULL AND n.person = v.person AND u.active
				AND CASE WHEN n.kind = 'flood' THEN u.administrator ELSE v.sees END
				AND u.emails AND NOT u.away AND n.created_at > $2
				AND CASE WHEN n.kind IN ('assignment', 'message') THEN c.assignee = n.person WHEN n.kind = 'unassigned' THEN c.assignee IS NULL
					WHEN n.kind = 'due' THEN c.assignee = n.person OR (c.assignee IS NULL AND EXISTS (SELECT FROM team_members m WHERE m.team = c.team AND m.person = n.person)) ELSE true END
				AND `+choiceSQL("n.person", "n.kind")+` = 'all'
			ORDER BY n.created_at DESC, n.id DESC`, b.ids, b.now.Add(-life))
		if err != nil {
			return m, false, err
		}
		if found, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (n news, err error) {
			err = r.Scan(&m.To, &m.Language, &n.id, &n.conversation, &n.kind, &n.count, &n.customer, &n.by)
			return
		}); err != nil {
			return m, false, err
		}
	}
	still := map[int64]bool{}
	for _, n := range found {
		still[n.id] = true
	}
	var dropped []int64
	for _, id := range b.ids {
		if !still[id] {
			dropped = append(dropped, id)
		}
	}
	if len(dropped) > 0 {
		// If more happens there later, that is worth an email of its own.
		if _, err := e.DB.Exec(ctx, "UPDATE notifications SET emailed = false, email_attempts = 0 WHERE id = ANY($1) AND email_at IS NULL", dropped); err != nil {
			return m, false, err
		}
	}
	if len(found) == 0 {
		return m, false, nil
	}
	b.ids = b.ids[:0]
	for i, n := range found {
		b.ids = append(b.ids, n.id)
		if i < shown {
			link := e.Site + auth.AppPath + "/team?tab=widget"
			if n.conversation != nil {
				link = fmt.Sprintf("%s%s/inbox?assignee=any&conversation=%d", e.Site, auth.AppPath, *n.conversation)
			}
			m.Items = append(m.Items, mail.Item{Text: phrase(m.Language, n.kind, n.count, n.customer, n.by), Link: link})
		}
	}
	m.ID = "notification-" + strconv.FormatInt(found[0].id, 10)
	m.Note = mail.Phrase{Key: "email.notice", Values: map[string]string{"address": e.Site + auth.AppPath + "/account"}}
	if len(found) == 1 {
		m.Text, m.Link, m.Button, m.Items = m.Items[0].Text, m.Items[0].Link, mail.Phrase{Key: "email.open"}, nil
		return m, true, nil
	}
	m.Text = mail.Phrase{Key: "email.several", Values: map[string]string{"count": strconv.Itoa(len(found))}}
	if more := len(found) - shown; more > 0 {
		m.Items = append(m.Items, mail.Item{Text: mail.Phrase{Key: "email.more", Values: map[string]string{"count": strconv.Itoa(more)}}, Link: e.Site + auth.AppPath + "/notifications"})
	}
	return m, true, nil
}

// phrase says who and what, never what was written.
func phrase(language, kind string, count int, customer, by *string) mail.Phrase {
	if !mail.Known(language) {
		language = "en"
	}
	who := mail.Translate(language, "contacts.unnamed")
	if customer != nil {
		who = *customer
	}
	values := map[string]string{"customer": who, "count": strconv.Itoa(count)}
	key := "notice." + kind
	if by != nil && (kind == Assignment || kind == Mention) {
		values["name"] = *by
	} else if kind == Assignment {
		key = "notice.given"
	}
	return mail.Phrase{Key: key, Values: values}
}

// Drop forgets the emails that wait. After a backup was restored, most of them were sent
// long ago. What they were about is still in everyone's list.
func Drop(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, "UPDATE notifications SET email_at = NULL WHERE email_at IS NOT NULL")
	return err
}
