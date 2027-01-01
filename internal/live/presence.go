package live

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// present is how long someone counts after a page said that they are there. Pages say
// it every 20 seconds.
const present = "interval '45 seconds'"

type subject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// person is someone else who has the same thing open.
type person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Doing string `json:"doing"`
}

// enter says that the user has something open, and answers with the others.
func (s *Service) enter(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		ToCustomer bool    `json:"toCustomer"`
		Subject    subject `json:"subject"`
		Doing      string  `json:"doing"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	allowed, known := s.Subjects[body.Subject.Kind]
	if !known {
		wrong["subject"] = "Nobody can be present at this kind."
	}
	if body.Doing != "reading" && body.Doing != "writing" {
		wrong["doing"] = "It must be one of: reading, writing."
	}
	id := r.PathValue("id")
	if len(id) > 64 {
		wrong["id"] = "It can have at most 64 characters."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	ctx := r.Context()
	if err := allowed(ctx, u, body.Subject.ID); err != nil {
		return err
	}
	people := []person{}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var kind, subjectID *string
		var same, wasTyping bool
		err := tx.QueryRow(ctx, `INSERT INTO presence (account, id, kind, subject, doing, to_customer) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (account, id) DO UPDATE SET kind = $3, subject = $4, doing = $5, to_customer = $6, seen_at = now()
			RETURNING old.kind, old.subject, coalesce(old.doing = 'writing' AND old.to_customer, false),
				coalesce(old.doing = new.doing AND old.to_customer = new.to_customer AND old.seen_at > now() - `+present+`, false)`,
			u.Number, id, body.Subject.Kind, body.Subject.ID, body.Doing, body.ToCustomer).Scan(&kind, &subjectID, &wasTyping, &same)
		if err != nil {
			return err
		}
		moved := kind != nil && subject{*kind, *subjectID} != body.Subject
		typing := body.Doing == "writing" && body.ToCustomer
		if wasTyping && (moved || !typing) {
			if err := tellVisitor(ctx, tx, u, subject{*kind, *subjectID}, false); err != nil {
				return err
			}
		}
		// Renew on each heartbeat, even if colleagues already know.
		if typing {
			if err := tellVisitor(ctx, tx, u, body.Subject, true); err != nil {
				return err
			}
		}
		if moved {
			if err := announce(ctx, tx, subject{*kind, *subjectID}); err != nil {
				return err
			}
		}
		if moved || !same {
			if err := announce(ctx, tx, body.Subject); err != nil {
				return err
			}
			// Pages that were closed without a word.
			if _, err := tx.Exec(ctx, "DELETE FROM presence WHERE seen_at < now() - interval '5 minutes'"); err != nil {
				return err
			}
		}
		// Someone with two pages counts once. "writing" comes after "reading".
		rows, err := tx.Query(ctx, `SELECT u.number, u.name, max(p.doing) FROM presence p JOIN users u ON u.number = p.account
			WHERE p.kind = $1 AND p.subject = $2 AND p.account <> $3 AND p.seen_at > now() - `+present+` AND u.active
			GROUP BY u.number, u.name ORDER BY u.name, u.number LIMIT 20`, body.Subject.Kind, body.Subject.ID, u.Number)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (person, error) {
			var p person
			var number int64
			err := row.Scan(&number, &p.Name, &p.Doing)
			p.ID = strconv.FormatInt(number, 10)
			return p, err
		})
		people = append(people, found...)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": people})
	return nil
}

// leave is also right for someone who has already left.
func (s *Service) leave(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var left subject
		var typing bool
		err := tx.QueryRow(ctx, `DELETE FROM presence WHERE account = $1 AND id = $2
			RETURNING kind, subject, doing = 'writing' AND to_customer`, u.Number, r.PathValue("id")).Scan(&left.Kind, &left.ID, &typing)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if typing {
			if err := tellVisitor(ctx, tx, u, left, false); err != nil {
				return err
			}
		}
		return announce(ctx, tx, left)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func announce(ctx context.Context, tx pgx.Tx, s subject) error {
	_, err := tx.Exec(ctx, "SELECT pg_notify($1, $2)", channel, "presence:"+s.Kind+":"+s.ID)
	return err
}

func tellVisitor(ctx context.Context, tx pgx.Tx, u auth.User, chat subject, typing bool) error {
	if chat.Kind != "conversation" || !u.Access.May(access.WriteConversations) {
		return nil
	}
	id, ok := httpapi.ParseID(chat.ID)
	if !ok {
		return nil
	}
	data, _ := json.Marshal(struct {
		Kind   string `json:"kind"`
		Chat   string `json:"chat"`
		Name   string `json:"name"`
		Typing bool   `json:"typing"`
	}{"typing", chat.ID, u.Name, typing})
	_, err := tx.Exec(ctx, `SELECT pg_notify($1, 'visitorTyping:' || cc.contact_id || ':' || $2)
		FROM conversations c JOIN conversation_contacts cc ON cc.conversation_id = c.id
		WHERE c.id = $3 AND c.from_widget AND NOT goes_by_email(c.id) AND `+u.Access.ConversationsSQL("c", u.Number), channel, string(data), id)
	return err
}
