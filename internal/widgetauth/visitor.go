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
	"github.com/occupysaas/greetwell/internal/widget"
)

type Visitor struct {
	Contact, ExternalID, Name string
	User, Blocked             bool
}

func (v Visitor) Key() string {
	if v.User {
		return "user:" + v.ExternalID
	}
	return "contact:" + v.Contact
}

// ErrUnknown also applies when a merge ended the session during a write.
var ErrUnknown = httpapi.Fail(http.StatusUnauthorized, "visitor_unknown")

var errUnknown = ErrUnknown

func (s *Service) Require(h func(http.ResponseWriter, *http.Request, Visitor) error) http.HandlerFunc {
	return s.withVisitor(true, h)
}

// Peek is for background checks, which don't extend the visitor's session.
func (s *Service) Peek(h func(http.ResponseWriter, *http.Request, Visitor) error) http.HandlerFunc {
	return s.withVisitor(false, h)
}

func (s *Service) Preflight() http.HandlerFunc { return httpapi.Handle(s.options) }

func (s *Service) withVisitor(renew bool, h func(http.ResponseWriter, *http.Request, Visitor) error) http.HandlerFunc {
	return s.authorize(false, func(w http.ResponseWriter, r *http.Request, raw string) error {
		v, err := s.identify(r.Context(), raw, renew)
		if err != nil {
			return err
		}
		return h(w, r, v)
	})
}

// Check rechecks a running request without counting it as another attempt.
func (s *Service) Check(r *http.Request) (Visitor, error) {
	raw, ok := bearer(r)
	if !ok {
		return Visitor{}, ErrUnknown
	}
	return s.identify(r.Context(), raw, false)
}

func bearer(r *http.Request) (string, bool) {
	scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return raw, len(r.Header.Values("Authorization")) == 1 && strings.EqualFold(scheme, "Bearer") && raw != ""
}

func (s *Service) identify(ctx context.Context, raw string, renew bool) (Visitor, error) {
	var v Visitor
	var err error
	switch {
	case !strings.HasPrefix(raw, "gwv_"):
		v, err = s.signedIn(ctx, raw)
	case renew:
		v, err = s.anonymous(ctx, raw)
	default:
		v, err = s.lookup(ctx, raw)
	}
	if err == nil && v.Blocked {
		return Visitor{}, httpapi.Fail(http.StatusForbidden, "blocked")
	}
	return v, err
}

func (s *Service) authorize(optional bool, h func(http.ResponseWriter, *http.Request, string) error) http.HandlerFunc {
	return httpapi.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := widget.Allow(r.Context(), s.DB, w, r); err != nil {
			return err
		}
		headers := r.Header.Values("Authorization")
		if len(headers) == 0 {
			if optional {
				return h(w, r, "")
			}
			return errUnknown
		}
		raw, ok := bearer(r)
		var err error = errUnknown
		if ok {
			err = h(w, r, raw)
		}
		if err == errUnknown || err == errInvalid || err == errExpired {
			if limit := s.Auth.Limit(w, r, "widget-guess", 100); limit != nil {
				return limit
			}
		}
		return err
	})
}

func (s *Service) lookup(ctx context.Context, secret string) (Visitor, error) {
	sum := sha256.Sum256([]byte(secret))
	var v Visitor
	err := s.DB.QueryRow(ctx, `SELECT c.id, coalesce(c.name, ''), c.blocked
		FROM visitor_sessions s JOIN contacts c ON c.id = s.contact_id
		WHERE s.hash = $1 AND s.used_at > now() - interval '90 days' AND c.role = 'lead'`, sum[:]).Scan(&v.Contact, &v.Name, &v.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Visitor{}, errUnknown
	}
	return v, err
}

func (s *Service) anonymous(ctx context.Context, secret string) (Visitor, error) {
	v, err := s.lookup(ctx, secret)
	if err != nil || v.Blocked {
		return v, err
	}
	sum := sha256.Sum256([]byte(secret))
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
	err = s.DB.QueryRow(ctx, `SELECT id, coalesce(name, ''), blocked
		FROM contacts WHERE external_id = $1`, c.ExternalID).Scan(&v.Contact, &v.Name, &v.Blocked)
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
