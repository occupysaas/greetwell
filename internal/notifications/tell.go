// Package notifications tells teammates what needs them: in a list, in the browser and
// by email. It names who and what, and never shows what someone wrote.
package notifications

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
)

// The kinds of notifications.
const (
	Assignment = "assignment" // I got a conversation
	Mention    = "mention"    // a colleague named me in a note
	Message    = "message"    // a customer wrote in a conversation that I have
	Unassigned = "unassigned" // a customer wrote in a conversation that nobody has
	Flood      = "flood"      // unusually many new chats from the widget
	Due        = "due"        // a response target is due soon
)

func kindsFor(u auth.User) []string {
	kinds := []string{Assignment, Mention, Message, Unassigned, Due}
	if u.Administrator {
		kinds = append(kinds, Flood)
	}
	return kinds
}

// What someone wants for a kind.
const (
	all  = "all" // the list, the browser and email
	list = "list"
	off  = "off"
)

// usual is the choice of someone who didn't make one.
func usual(kind string) string {
	if kind == Unassigned {
		return off
	}
	return all
}

// choiceSQL is what the person wants for the kind. Both are SQL.
func choiceSQL(person, kind string) string {
	return fmt.Sprintf(`coalesce((SELECT s.choice FROM notification_settings s WHERE s.person = %[1]s AND s.kind = %[2]s),
		CASE WHEN %[2]s = '%[3]s' THEN '%[4]s' ELSE '%[5]s' END)`, person, kind, Unassigned, off, all)
}

// wait is how long someone has to look before the email goes out.
const wait = "interval '5 minutes'"

// News is one thing that happened in a conversation.
type News struct {
	Conversation, Part int64
	Kind               string
	// To is who should know. It isn't used for Unassigned: those who asked for it are found here.
	To []int64
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// sees is SQL for the people, as rows of a person's number and whether they see the
// conversation c. Only people for whom wanted is true count, and only active ones.
func sees(ctx context.Context, db querier, wanted func(auth.User) bool) (string, error) {
	everyone, err := auth.Active(ctx, db)
	if err != nil {
		return "", err
	}
	var each []string
	for _, one := range everyone {
		if wanted(one) && one.Access.NeedConversations() == nil {
			each = append(each, fmt.Sprintf("(%d::bigint, %s)", one.Number, one.Access.ConversationsSQL("c", one.Number)))
		}
	}
	if len(each) == 0 {
		return "", nil
	}
	return "(VALUES " + strings.Join(each, ", ") + ")", nil
}

// Tell writes notifications. The conversation must be locked and saved as it is now,
// because what it looks like decides who sees it.
func Tell(ctx context.Context, tx pgx.Tx, n News) error {
	to := n.To
	if n.Kind == Unassigned {
		rows, err := tx.Query(ctx, `SELECT s.person FROM notification_settings s, conversations c
			WHERE s.kind = 'unassigned' AND s.choice <> 'off' AND c.id = $1
				AND (c.team IS NULL OR EXISTS (SELECT FROM team_members m WHERE m.team = c.team AND m.person = s.person))`, n.Conversation)
		if err != nil {
			return err
		}
		if to, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return err
		}
	}
	if len(to) == 0 {
		return nil
	}
	wanted := map[int64]bool{}
	for _, person := range to {
		wanted[person] = true
	}
	people, err := sees(ctx, tx, func(u auth.User) bool { return wanted[u.Number] })
	if err != nil || people == "" {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO notifications AS n (person, conversation_id, kind, part_id, alert, email_at)
		SELECT u.number, c.id, $2, $3, w.alert, CASE WHEN w.alert AND u.emails THEN now() + `+wait+` END
		FROM conversations c CROSS JOIN LATERAL `+people+` v (person, sees) JOIN users u ON u.number = v.person
			CROSS JOIN LATERAL (SELECT `+choiceSQL("u.number", "$2::text")+` AS choice) s
			CROSS JOIN LATERAL (SELECT s.choice = 'all' AND NOT u.away AS alert) w
		WHERE c.id = $1 AND v.sees AND s.choice <> 'off'
		ORDER BY u.number
		ON CONFLICT (person, conversation_id, kind) WHERE read_at IS NULL DO UPDATE
			SET part_id = excluded.part_id, count = n.count + 1, created_at = excluded.created_at, alert = excluded.alert,
				email_at = CASE WHEN n.emailed OR n.email_at IS NOT NULL THEN n.email_at ELSE excluded.email_at END`,
		n.Conversation, n.Kind, n.Part)
	return err
}

// Looked marks everything about a conversation as read for someone who opened it or
// wrote in it.
func Looked(ctx context.Context, tx pgx.Tx, person, conversation int64) error {
	_, err := tx.Exec(ctx, "UPDATE notifications SET read_at = now(), email_at = NULL WHERE person = $1 AND conversation_id = $2 AND read_at IS NULL", person, conversation)
	return err
}

// Settled marks warnings about a conversation as read, because no target is due soon any
// more. This also stops their emails.
func Settled(ctx context.Context, tx pgx.Tx, conversation int64) error {
	_, err := tx.Exec(ctx, "UPDATE notifications SET read_at = now(), email_at = NULL WHERE conversation_id = $1 AND kind = 'due' AND read_at IS NULL", conversation)
	return err
}

// TellFlood keeps a separate notice for each flood, even if the last is unread.
func TellFlood(ctx context.Context, tx pgx.Tx, count int) error {
	_, err := tx.Exec(ctx, `INSERT INTO notifications (person, kind, count, alert, email_at)
		SELECT u.number, 'flood', $1, w.alert, CASE WHEN w.alert AND u.emails THEN now() + `+wait+` END
		FROM users u
			CROSS JOIN LATERAL (SELECT `+choiceSQL("u.number", "'flood'")+` AS choice) s
			CROSS JOIN LATERAL (SELECT s.choice = 'all' AND NOT u.away AS alert) w
		WHERE u.active AND u.administrator AND s.choice <> 'off'
		ORDER BY u.number`, count)
	return err
}
