package live

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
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
		Subject subject `json:"subject"`
		Doing   string  `json:"doing"`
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
		var same bool
		err := tx.QueryRow(ctx, `INSERT INTO presence (account, id, kind, subject, doing) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (account, id) DO UPDATE SET kind = $3, subject = $4, doing = $5, seen_at = now()
			RETURNING old.kind, old.subject, coalesce(old.doing = new.doing AND old.seen_at > now() - `+present+`, false)`,
			u.Number, id, body.Subject.Kind, body.Subject.ID, body.Doing).Scan(&kind, &subjectID, &same)
		if err != nil {
			return err
		}
		moved := kind != nil && subject{*kind, *subjectID} != body.Subject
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
		err := tx.QueryRow(ctx, "DELETE FROM presence WHERE account = $1 AND id = $2 RETURNING kind, subject", u.Number, r.PathValue("id")).Scan(&left.Kind, &left.ID)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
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
