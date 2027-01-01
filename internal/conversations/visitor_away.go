package conversations

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/sla"
	"github.com/occupysaas/greetwell/internal/widget"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

func (s *Service) away(w http.ResponseWriter, r *http.Request) error {
	if err := widget.Allow(r.Context(), s.DB, w, r); err != nil {
		return err
	}
	if err := s.Auth.LimitRead(w, r, "away", "", 0, 6000); err != nil {
		return err
	}
	answer, err := s.availability(r.Context(), nil, nil)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

func (s *Service) availability(ctx context.Context, team, assignee *int64) (api.WidgetAway, error) {
	var a api.WidgetAway
	now := s.Now
	if now == nil {
		now = time.Now
	}
	back, err := sla.Opens(ctx, s.DB, team, now())
	if err != nil {
		return a, err
	}
	if back != nil {
		a.Back = new(back.Format(time.RFC3339))
	}
	// Outside office hours the schedule supplies the return time.
	err = s.DB.QueryRow(ctx, `SELECT $1 OR NOT EXISTS(
		SELECT FROM users u LEFT JOIN roles r ON r.id=u.role
		WHERE u.active AND NOT u.away
			AND (u.administrator OR (r.conversations <> 'none' AND 'write_conversations'=ANY(r.permissions)))
			AND ($2::bigint IS NULL OR u.number=$3 OR EXISTS(
				SELECT FROM team_members m WHERE m.team=$2 AND m.person=u.number))),
		$4 AND EXISTS(SELECT FROM mailboxes WHERE enabled AND is_default)`, back != nil, team, assignee, s.Email).Scan(&a.Away, &a.Email)
	return a, err
}

func (s *Service) address(ctx context.Context, v widgetauth.Visitor) (api.WidgetAddress, error) {
	var a api.WidgetAddress
	if v.User {
		return a, nil
	}
	// Only return an address that this visitor supplied.
	err := s.DB.QueryRow(ctx, `SELECT email IS NULL OR email_typed, CASE WHEN email_typed THEN email END
		FROM contacts WHERE id=$1 AND role='lead'`, v.Contact).Scan(&a.Ask, &a.Typed)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, widgetauth.ErrUnknown
	}
	return a, err
}

func (s *Service) setAddress(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if v.User {
		return httpapi.Fail(403, "Only visitors can set an address.")
	}
	if err := s.Auth.LimitFor(w, r, "visitor-email", v.Key(), 10); err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[api.SetWidgetEmailJSONBody](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := contacts.TypeAddress(ctx, tx, v.Contact, body.Email); err != nil {
			// Sign-in can remove the lead or turn it into a user after Require.
			// TypeAddress has already taken the conversation locks.
			var problem *httpapi.Error
			if errors.As(err, &problem) && (problem.Status == http.StatusNotFound || problem.Code == "address_set") {
				if _, check := lockVisitor(ctx, tx, v, 0); check != nil {
					return check
				}
			}
			return err
		}
		if s.OnAddress != nil {
			return s.OnAddress(ctx, tx, v.Contact)
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
