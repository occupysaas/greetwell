package widgetauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/widget"
)

func (s *Service) VisitorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("OPTIONS /widget/visitor", httpapi.Handle(s.options))
	mux.HandleFunc("GET /widget/visitor", s.Require(show))
	mux.HandleFunc("POST /widget/visitor", s.authorize(true, s.begin))
	mux.HandleFunc("DELETE /widget/visitor", s.Require(s.forget))
}

func (s *Service) options(w http.ResponseWriter, r *http.Request) error {
	if err := widget.Allow(r.Context(), s.DB, w, r); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func show(w http.ResponseWriter, _ *http.Request, v Visitor) error {
	out := api.WidgetVisitor{Kind: api.WidgetVisitorKindAnonymous, Name: optional(v.Name)}
	if v.User {
		out.Kind = api.WidgetVisitorKindUser
		out.Contact = new(v.Contact != "")
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) begin(w http.ResponseWriter, r *http.Request, raw string) error {
	if raw == "" {
		return s.createVisitor(w, r)
	}
	ctx := r.Context()
	c, err := s.token(ctx, raw, time.Now())
	if err != nil {
		return err
	}
	var lead Visitor
	if r.ContentLength != 0 {
		body, err := httpapi.ReadUpTo[api.BeginVisitorJSONBody](w, r, 8192)
		if err != nil {
			return err
		}
		if body.Visitor != nil && *body.Visitor != "" {
			lead, err = s.lookup(ctx, *body.Visitor)
			if err != nil && err != errUnknown {
				return err
			}
		}
	}

	// Release the user's lock before the merge waits for conversations.
	var id, name string
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		id, err = contacts.SignedIn(ctx, tx, c.ExternalID, optional(c.Email), optional(c.Name))
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT coalesce(name, '') FROM contacts WHERE id=$1", id).Scan(&name)
	})
	if err != nil {
		return err
	}
	if !lead.Blocked && lead.Contact != "" && lead.Contact != id {
		err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			return contacts.Merge(ctx, tx, lead.Contact, id, false, audit.Server)
		})
		if err != nil {
			return err
		}
	}
	return show(w, r, Visitor{User: true, Contact: id, Name: name})
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Service) createVisitor(w http.ResponseWriter, r *http.Request) error {
	network, err := s.Auth.NetworkHash(r.Context(), r)
	if err != nil {
		return err
	}
	var key [32]byte
	rand.Read(key[:])
	secret := "gwv_" + base64.RawURLEncoding.EncodeToString(key[:])
	sum := sha256.Sum256([]byte(secret))
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		stopped, err := Stopped(ctx, tx, network, "")
		if err != nil {
			return err
		}
		if stopped {
			return httpapi.Fail(403, "blocked")
		}
		id, err := contacts.NewVisitor(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.Auth.LimitVisitor(ctx, w, tx, network); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM visitor_sessions WHERE hash IN (SELECT hash FROM visitor_sessions
			WHERE used_at <= now() - interval '90 days' ORDER BY used_at, hash LIMIT 1000 FOR UPDATE SKIP LOCKED)`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO visitor_sessions(hash,contact_id) VALUES ($1,$2)", sum[:], id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]string{"secret": secret})
	return nil
}

func (s *Service) forget(w http.ResponseWriter, r *http.Request, v Visitor) error {
	if !v.User {
		_, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		sum := sha256.Sum256([]byte(raw))
		if _, err := s.DB.Exec(r.Context(), "DELETE FROM visitor_sessions WHERE hash=$1", sum[:]); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Stopped exempts only participants of widget chats that predate the block.
func Stopped(ctx context.Context, tx pgx.Tx, network []byte, contact string) (bool, error) {
	if len(network) == 0 {
		return false, nil
	}
	var stopped bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM network_blocks b WHERE b.network=$1 AND b.until>now()
		AND NOT EXISTS(SELECT FROM conversations c WHERE `+Conversations("c", 2)+` AND c.created_at<b.since))`, network, contact).Scan(&stopped)
	return stopped, err
}
