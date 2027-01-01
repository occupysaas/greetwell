package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Admin is an account as the compatible API shows it. Every account is an
// "admin" there, whatever it may do.
type Admin struct {
	Type             string  `json:"type"`
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Email            string  `json:"email"`
	AwayModeEnabled  bool    `json:"away_mode_enabled"`
	AwayModeReassign bool    `json:"away_mode_reassign"`
	HasInboxSeat     bool    `json:"has_inbox_seat"`
	TeamIDs          []int64 `json:"team_ids"`
	Avatar           *string `json:"avatar"`
}

// AdminSQL makes an *Admin of the table users, which is called u there.
const AdminSQL = `CASE WHEN u.number IS NOT NULL THEN jsonb_build_object('type', 'admin', 'id', u.number::text, 'name', u.name, 'email', u.email,
	'away_mode_enabled', u.away, 'away_mode_reassign', u.hands_over, 'has_inbox_seat', true,
	'team_ids', ARRAY(SELECT m.team FROM team_members m WHERE m.person = u.number ORDER BY m.team)) END`

// Acting returns the number of the account that something is done as: id from a request,
// or u without one. Only an administrator can act as someone else, such as a program that
// copies conversations from elsewhere.
func (s *Service) Acting(ctx context.Context, u User, id any) (int64, error) {
	var number int64 // 0 is nobody
	switch id := id.(type) {
	case nil:
		return u.Number, nil
	case string:
		number, _ = httpapi.ParseID(id)
	case float64:
		if number = int64(id); float64(number) != id {
			number = 0
		}
	default:
		return 0, httpapi.Invalid(map[string]string{"admin_id": "It must be the id of a teammate."})
	}
	if number == u.Number {
		return number, nil
	}
	if !u.Administrator {
		return 0, httpapi.Fail(http.StatusForbidden, "Only administrators can do this in someone else's name.")
	}
	var known bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE number = $1)", number).Scan(&known); err != nil {
		return 0, err
	}
	if !known {
		return 0, errPerson
	}
	return number, nil
}

// listAdmins leaves out accounts that can't sign in any more.
func (s *Service) listAdmins(w http.ResponseWriter, r *http.Request, _ User) error {
	q := httpapi.ReadQuery(r)
	q.Bool("display_avatar") // nobody has one yet
	if err := q.Err(); err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), "SELECT "+AdminSQL+" FROM users u WHERE active ORDER BY number")
	if err != nil {
		return err
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[*Admin])
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "admin.list", "admins": admins})
	return nil
}

// showAdmin also finds accounts that can't sign in any more, because their name is on
// what they wrote.
func (s *Service) showAdmin(w http.ResponseWriter, r *http.Request, _ User) error {
	number, _ := httpapi.ParseID(r.PathValue("admin_id"))
	admin, err := s.admin(r.Context(), number)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, admin)
	return nil
}

func (s *Service) admin(ctx context.Context, number int64) (admin *Admin, err error) {
	err = s.DB.QueryRow(ctx, "SELECT "+AdminSQL+" FROM users u WHERE number = $1", number).Scan(&admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errPerson
	}
	return
}

// setAway says whether someone is away. Then they get no new conversations by themselves.
// With away_mode_reassign, a conversation goes back to its team when the contact writes.
func (s *Service) setAway(w http.ResponseWriter, r *http.Request, u User) error {
	body, err := httpapi.ReadKnown[struct {
		Away      *bool `json:"away_mode_enabled"`
		HandsOver *bool `json:"away_mode_reassign"`
		Reason    any   `json:"away_status_reason_id"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	if body.Away == nil {
		wrong["away_mode_enabled"] = "It is missing."
	}
	if body.HandsOver == nil {
		wrong["away_mode_reassign"] = "It is missing."
	}
	if body.Reason != nil {
		wrong["away_status_reason_id"] = "Reasons aren't supported."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	number, _ := httpapi.ParseID(r.PathValue("admin_id"))
	if number != u.Number && !u.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can do this for someone else.")
	}
	if _, err := s.DB.Exec(r.Context(), "UPDATE users SET away = $2, hands_over = $3 WHERE number = $1", number, *body.Away, *body.HandsOver); err != nil {
		return err
	}
	admin, err := s.admin(r.Context(), number)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, admin)
	return nil
}

// me answers who the token or session belongs to.
func (s *Service) me(w http.ResponseWriter, r *http.Request, u User) error {
	var since time.Time
	var verification bool
	if err := s.DB.QueryRow(r.Context(), "SELECT min(created_at), EXISTS (SELECT FROM widget_secrets) FROM users").Scan(&since, &verification); err != nil {
		return err
	}
	admin, err := s.admin(r.Context(), u.Number)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, struct {
		*Admin
		Avatar map[string]*string `json:"avatar"`
		// EmailVerified is false, because nobody checked that the address is theirs. Programs
		// that let people sign in with this answer depend on it.
		EmailVerified bool           `json:"email_verified"`
		App           map[string]any `json:"app"`
	}{admin, map[string]*string{"type": new("avatar"), "image_url": nil}, false,
		map[string]any{"type": "app", "id_code": compat.Workspace, "name": "Greetwell", "created_at": since.Unix(), "identity_verification": verification, "timezone": "UTC"}})
	return nil
}
