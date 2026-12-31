// Package widgetauth checks who is using the widget.
package widgetauth

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/widget/secrets", s.Auth.RequireAdministrator(s.listSecrets))
	mux.HandleFunc("POST "+auth.Path+"/widget/secrets", s.Auth.RequireAdministrator(s.createSecret))
	mux.HandleFunc("DELETE "+auth.Path+"/widget/secrets/{id}", s.Auth.RequireAdministrator(s.deleteSecret))
}

func (s *Service) listSecrets(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	rows, err := s.DB.Query(r.Context(), `SELECT id::text, created_at, created_by::text, used_at
		FROM widget_secrets ORDER BY widget_secrets.id`)
	if err != nil {
		return err
	}
	secrets, err := pgx.CollectRows(rows, pgx.RowToStructByName[api.WidgetSecret])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, api.WidgetSecrets{Secrets: secrets})
	return nil
}

func (s *Service) createSecret(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	var out api.CreatedWidgetSecret
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Two administrators may try to create the second secret at once.
		if _, err := tx.Exec(ctx, "LOCK TABLE widget_secrets IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM widget_secrets").Scan(&count); err != nil {
			return err
		}
		if count >= 2 {
			return httpapi.Fail(http.StatusConflict, "There are already two signing secrets.")
		}
		var key [32]byte
		rand.Read(key[:])
		// The key is the text as shown, including when we check a signature.
		out.Secret = base64.RawURLEncoding.EncodeToString(key[:])
		if err := tx.QueryRow(ctx, `INSERT INTO widget_secrets (secret, created_by)
			VALUES ($1, $2) RETURNING id::text`, []byte(out.Secret), u.Number).Scan(&out.Id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{Action: audit.WidgetSecretCreated, Subject: out.Id})
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, out)
	return nil
}

func (s *Service) deleteSecret(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	missing := httpapi.Fail(http.StatusNotFound, "No such signing secret.")
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return missing
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "DELETE FROM widget_secrets WHERE id = $1", id)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return missing
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{Action: audit.WidgetSecretDeleted, Subject: r.PathValue("id")})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
