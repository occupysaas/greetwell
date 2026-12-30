package auth

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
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
		return 0, &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such teammate."}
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
