package widgetauth

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type Visitor struct {
	Contact, ExternalID, Name string
	User, Blocked             bool
}

var errUnknown = httpapi.Fail(http.StatusUnauthorized, "visitor_unknown")

func (s *Service) Require(h func(http.ResponseWriter, *http.Request, Visitor) error) http.HandlerFunc {
	return httpapi.Handle(func(w http.ResponseWriter, r *http.Request) error {
		header := r.Header.Get("Authorization")
		if header == "" {
			return errUnknown
		}
		scheme, raw, _ := strings.Cut(header, " ")
		var v Visitor
		var err error
		switch {
		case !strings.EqualFold(scheme, "Bearer") || raw == "" || len(r.Header.Values("Authorization")) != 1:
			err = errUnknown
		case strings.HasPrefix(raw, "gwv_"):
			v, err = s.anonymous(r.Context(), raw)
		default:
			v, err = s.signedIn(r.Context(), raw)
		}
		if err == errUnknown || err == errInvalid || err == errExpired {
			if limit := s.Auth.Limit(w, r, "widget-guess", 100); limit != nil {
				return limit
			}
		}
		if err != nil {
			return err
		}
		if v.Blocked {
			return httpapi.Fail(http.StatusForbidden, "blocked")
		}
		return h(w, r, v)
	})
}

func (s *Service) anonymous(ctx context.Context, secret string) (Visitor, error) {
	sum := sha256.Sum256([]byte(secret))
	var v Visitor
	err := s.DB.QueryRow(ctx, `SELECT c.id, coalesce(c.name, ''), c.blocked
		FROM visitor_sessions s JOIN contacts c ON c.id = s.contact_id
		WHERE s.hash = $1 AND s.used_at > now() - interval '90 days' AND c.role = 'lead'`, sum[:]).Scan(&v.Contact, &v.Name, &v.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Visitor{}, errUnknown
	}
	if err != nil || v.Blocked {
		return v, err
	}
	_, err = s.DB.Exec(ctx, `UPDATE visitor_sessions SET used_at = now()
		WHERE hash = $1 AND used_at <= now() - interval '1 hour'`, sum[:])
	return v, err
}

func (s *Service) signedIn(ctx context.Context, raw string) (Visitor, error) {
	c, err := s.token(ctx, raw, time.Now())
	if err != nil {
		return Visitor{}, err
	}
	v := Visitor{ExternalID: c.ExternalID, Name: c.Name, User: true}
	err = s.DB.QueryRow(ctx, `SELECT id, coalesce(name, $2), blocked
		FROM contacts WHERE external_id = $1`, c.ExternalID, c.Name).Scan(&v.Contact, &v.Name, &v.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	return v, err
}

var aliasName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// Conversations keeps only conversations that began in the widget and
// include the contact given by parameter contact.
func Conversations(alias string, contact int) string {
	if !aliasName.MatchString(alias) || contact < 1 {
		return "false"
	}
	return "(" + alias + ".from_widget AND " + alias + ".id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = $" + strconv.Itoa(contact) + "))"
}

// PublicParts leaves out private notes and other parts customers cannot see.
func PublicParts(alias string) string {
	if !aliasName.MatchString(alias) {
		return "false"
	}
	return alias + ".public"
}
