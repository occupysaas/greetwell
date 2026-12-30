package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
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

// NewAdmin describes an account. V2 adds teams and being away.
func NewAdmin(number int64, name, email string) *Admin {
	return &Admin{Type: "admin", ID: strconv.FormatInt(number, 10), Name: name, Email: email, HasInboxSeat: true, TeamIDs: []int64{}}
}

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
	rows, err := s.DB.Query(r.Context(), "SELECT number, name, email FROM users WHERE active ORDER BY number")
	if err != nil {
		return err
	}
	admins, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Admin, error) {
		var number int64
		var name, email string
		err := row.Scan(&number, &name, &email)
		return NewAdmin(number, name, email), err
	})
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
	var name, email string
	err := s.DB.QueryRow(r.Context(), "SELECT name, email FROM users WHERE number = $1", number).Scan(&name, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return errPerson
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, NewAdmin(number, name, email))
	return nil
}

// me answers who the token or session belongs to.
func (s *Service) me(w http.ResponseWriter, r *http.Request, u User) error {
	var since time.Time
	if err := s.DB.QueryRow(r.Context(), "SELECT min(created_at) FROM users").Scan(&since); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, struct {
		*Admin
		Avatar map[string]*string `json:"avatar"`
		// EmailVerified is false, because nobody checked that the address is theirs. Programs
		// that let people sign in with this answer depend on it.
		EmailVerified bool           `json:"email_verified"`
		App           map[string]any `json:"app"`
	}{NewAdmin(u.Number, u.Name, u.Email), map[string]*string{"type": new("avatar"), "image_url": nil}, false,
		map[string]any{"type": "app", "id_code": compat.Workspace, "name": "Greetwell", "created_at": since.Unix(), "identity_verification": false, "timezone": "UTC"}})
	return nil
}
