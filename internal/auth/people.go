package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	longestName = 100
	mostPeople  = 50 // in one part of the list
)

// RequireAdministrator is for managing people and roles. It refuses API tokens, so a
// leaked one can't make accounts.
func (s *Service) RequireAdministrator(h func(http.ResponseWriter, *http.Request, User) error) http.HandlerFunc {
	return s.RequireSession(func(w http.ResponseWriter, r *http.Request, u User) error {
		if !u.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can do this.")
		}
		return h(w, r, u)
	})
}

type teammate struct {
	ID            string  `json:"id"` // as in the compatible API
	Name          string  `json:"name"`
	Email         string  `json:"email"`
	Administrator bool    `json:"administrator"`
	Role          *string `json:"role"` // null for an administrator
	RoleName      *string `json:"roleName"`
	Active        bool    `json:"active"`
}

const teammates = "SELECT u.number::text, u.name, u.email, u.administrator, u.role::text, r.name, u.active FROM users u LEFT JOIN roles r ON r.id = u.role "

func (s *Service) listPeople(w http.ResponseWriter, r *http.Request, _ User) error {
	q := httpapi.ReadQuery(r)
	words := strings.Fields(q.Text("q"))
	after := q.Int("cursor", 0, 0, 1<<53)
	if err := q.Err(); err != nil {
		return err
	}
	for i, word := range words {
		words[i] = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(word)
	}
	rows, err := s.DB.Query(r.Context(), teammates+`WHERE u.number > $1 AND NOT EXISTS (SELECT FROM unnest($2::text[]) word WHERE u.name || ' ' || u.email NOT ILIKE '%' || word || '%')
		ORDER BY u.number LIMIT $3`, after, append([]string{}, words...), mostPeople+1)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[teammate])
	if err != nil {
		return err
	}
	var next *string
	if len(people) > mostPeople {
		people = people[:mostPeople]
		next = &people[mostPeople-1].ID
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"people": append([]teammate{}, people...), "next": next})
	return nil
}

func (s *Service) onePerson(w http.ResponseWriter, r *http.Request, status int, number int64) error {
	rows, err := s.DB.Query(r.Context(), teammates+"WHERE u.number = $1", number)
	if err != nil {
		return err
	}
	person, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[teammate])
	if err != nil {
		return err
	}
	httpapi.JSON(w, status, person)
	return nil
}

// rank is what someone is: an administrator, or a person with a role.
type rank struct {
	Administrator bool    `json:"administrator"`
	Role          *string `json:"role"`
}

// role returns the role to store, or adds to wrong.
func (k rank) role(ctx context.Context, tx pgx.Tx, wrong map[string]string) (*int64, error) {
	if k.Administrator {
		if k.Role != nil {
			wrong["role"] = "An administrator has no role."
		}
		return nil, nil
	}
	if k.Role == nil {
		wrong["role"] = "It is missing."
		return nil, nil
	}
	id, _ := httpapi.ParseID(*k.Role)
	// The lock keeps the role until this is done.
	err := tx.QueryRow(ctx, "SELECT id FROM roles WHERE id = $1 FOR KEY SHARE", id).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		wrong["role"] = "There is no such role."
		return nil, nil
	}
	return &id, err
}

func personName(name string, wrong map[string]string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestName {
		wrong["name"] = fmt.Sprintf("It can have at most %d characters.", longestName)
	}
	return name
}

func (s *Service) addPerson(w http.ResponseWriter, r *http.Request, u User) error {
	body, err := httpapi.ReadKnown[struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		// Password is empty for someone who only uses single sign-on.
		Password string `json:"password"`
		rank
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	name, email := personName(body.Name, wrong), strings.TrimSpace(body.Email)
	if !validEmail(email) {
		wrong["email"] = "It must be a complete email address."
	}
	hash := ""
	if body.Password != "" {
		if err := checkPassword(body.Password); err != nil {
			wrong["password"] = "It must have at least 12 and at most 128 characters."
		} else {
			hash = hashPassword(body.Password)
		}
	}
	var number int64
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		role, err := body.role(r.Context(), tx, wrong)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		if err := tx.QueryRow(r.Context(), "INSERT INTO users (email, name, password_hash, administrator, role) VALUES (lower($1), $2, $3, $4, $5) RETURNING number",
			email, name, hash, body.Administrator, role).Scan(&number); err != nil {
			return err
		}
		return recordPerson(r.Context(), tx, u.Actor(), number, standing{}, false)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "users_email_key" {
		return httpapi.Fail(http.StatusConflict, "Another account uses this email address.")
	}
	if err != nil {
		return err
	}
	return s.onePerson(w, r, http.StatusCreated, number)
}

var errPerson = &httpapi.Error{Status: http.StatusNotFound, Code: "admin_not_found", Message: "There is no such teammate."}

func (s *Service) changePerson(w http.ResponseWriter, r *http.Request, u User) error {
	body, err := httpapi.ReadKnown[struct {
		Name string `json:"name"`
		rank
		Active bool `json:"active"`
		// Password stays without a new one.
		Password string `json:"password"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	name := personName(body.Name, wrong)
	hash := ""
	if body.Password != "" {
		if err := checkPassword(body.Password); err != nil {
			wrong["password"] = "It must have at least 12 and at most 128 characters."
		} else {
			hash = hashPassword(body.Password)
		}
	}
	number, _ := httpapi.ParseID(r.PathValue("id")) // 0 is nobody
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockPeople(ctx, tx); err != nil {
			return err
		}
		role, err := body.role(ctx, tx, wrong)
		if err != nil {
			return err
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		before, err := standingOf(ctx, tx, number)
		if errors.Is(err, pgx.ErrNoRows) {
			return errPerson
		}
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, "UPDATE users SET name = $2, administrator = $3, role = $4, active = $5, password_hash = CASE WHEN $6 = '' THEN password_hash ELSE $6 END WHERE number = $1 RETURNING id::text",
			number, name, body.Administrator, role, body.Active, hash).Scan(&id)
		if err != nil {
			return err
		}
		if err := recordPerson(ctx, tx, u.Actor(), number, before, hash != ""); err != nil {
			return err
		}
		if err := administrated(ctx, tx); errors.Is(err, errLast) {
			return httpapi.Fail(http.StatusConflict, "This is the last active administrator. Add another one first.")
		} else if err != nil {
			return err
		}
		// A change of administrator can hide or reveal floods in an open tab.
		if before.administrator != body.Administrator {
			if _, err := tx.Exec(ctx, "SELECT pg_notify('greetwell', 'notification:' || $1::bigint)", number); err != nil {
				return err
			}
		}
		if !body.Active {
			return signOutEverywhere(ctx, tx, u.Actor(), id, true)
		}
		if hash != "" {
			return signOutEverywhere(ctx, tx, u.Actor(), id, false)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.onePerson(w, r, http.StatusOK, number)
}

// lockPeople lets one change happen at a time, so that two can't take away the last
// administrators.
func lockPeople(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE")
	return err
}

var errLast = errors.New("this is the last active administrator. Add another one first")

// administrated returns errLast if nobody is left who may do everything.
func administrated(ctx context.Context, tx pgx.Tx) error {
	var yes bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE administrator AND active)").Scan(&yes)
	if err == nil && !yes {
		return errLast
	}
	return err
}

// standing is what the log compares of a person.
type standing struct {
	name, email, role     string
	administrator, active bool
}

func standingOf(ctx context.Context, tx pgx.Tx, number int64) (p standing, err error) {
	err = tx.QueryRow(ctx, "SELECT u.name, u.email, coalesce(r.name, ''), u.administrator, u.active FROM users u LEFT JOIN roles r ON r.id = u.role WHERE u.number = $1", number).
		Scan(&p.name, &p.email, &p.role, &p.administrator, &p.active)
	return p, err
}

// recordPerson writes what is different from before. Without anything before, the person is new.
func recordPerson(ctx context.Context, tx pgx.Tx, by audit.Actor, number int64, before standing, password bool) error {
	now, err := standingOf(ctx, tx, number)
	if err != nil {
		return err
	}
	e := audit.Entry{Action: audit.PersonChanged, Subject: strconv.FormatInt(number, 10), Label: now.name}
	e.Changes.Text("name", before.name, now.name)
	e.Changes.Text("email", before.email, now.email)
	e.Changes.Text("role", before.role, now.role)
	if before == (standing{}) {
		e.Action = audit.PersonAdded
		if now.administrator {
			e.Changes.Flag("administrator", false, true)
		}
	} else {
		e.Changes.Flag("administrator", before.administrator, now.administrator)
		e.Changes.Flag("active", before.active, now.active)
	}
	if password {
		// Only that it changed.
		e.Changes = append(e.Changes, audit.Change{Field: "password"})
	}
	if len(e.Changes) == 0 {
		return nil
	}
	return audit.Record(ctx, tx, by, e)
}

func signOutEverywhere(ctx context.Context, tx pgx.Tx, by audit.Actor, id string, tokens bool) error {
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", id); err != nil || !tokens {
		return err
	}
	if err := deleteTokens(ctx, tx, by, "t.user_id = $1", id); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return nil // there were none
}

type role struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Standard bool   `json:"standard"` // for new people. It can't be deleted
	access.Rights
	People int `json:"people"` // how many have it
}

func (s *Service) roles(ctx context.Context, id int64) ([]role, error) {
	rows, err := s.DB.Query(ctx, `SELECT r.id, r.name, r.standard, r.conversations, r.permissions, (SELECT count(*) FROM users u WHERE u.role = r.id)
		FROM roles r WHERE $1 = 0 OR r.id = $1 ORDER BY r.standard DESC, lower(r.name)`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (role, error) {
		var o role
		var id int64
		err := row.Scan(&id, &o.Name, &o.Standard, &o.Conversations, &o.Permissions, &o.People)
		o.ID = strconv.FormatInt(id, 10)
		return o, err
	})
}

func (s *Service) listRoles(w http.ResponseWriter, r *http.Request, _ User) error {
	roles, err := s.roles(r.Context(), 0)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"roles": roles})
	return nil
}

// saveRole creates a role, or changes the one in the path.
func (s *Service) saveRole(w http.ResponseWriter, r *http.Request, u User) error {
	body, err := httpapi.ReadKnown[struct {
		Name string `json:"name"`
		access.Rights
	}](w, r)
	if err != nil {
		return err
	}
	wrong := body.Check()
	name := personName(body.Name, wrong)
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	id, status := int64(0), http.StatusCreated
	permissions := append([]access.Permission{}, body.Permissions...)
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		e := audit.Entry{Action: audit.RoleAdded, Label: name}
		var before role
		if r.PathValue("id") == "" {
			err = tx.QueryRow(ctx, "INSERT INTO roles (name, conversations, permissions) VALUES ($1, $2, $3) RETURNING id", name, body.Conversations, permissions).Scan(&id)
		} else {
			status = http.StatusOK
			number, _ := httpapi.ParseID(r.PathValue("id"))
			e.Action = audit.RoleChanged
			if err = tx.QueryRow(ctx, "SELECT name, conversations, permissions FROM roles WHERE id = $1 FOR UPDATE", number).Scan(&before.Name, &before.Conversations, &before.Permissions); err != nil {
				return err
			}
			err = tx.QueryRow(ctx, "UPDATE roles SET name = $2, conversations = $3, permissions = $4 WHERE id = $1 RETURNING id", number, name, body.Conversations, permissions).Scan(&id)
		}
		if err != nil {
			return err
		}
		e.Subject = strconv.FormatInt(id, 10)
		if before.Name != "" {
			e.Changes.Text("name", before.Name, name)
		}
		e.Changes.Text("conversations", before.Conversations, body.Conversations)
		e.Changes.Members("permissions", words(before.Permissions), words(permissions))
		if len(e.Changes) == 0 {
			return nil
		}
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "roles_name" {
		return httpapi.Fail(http.StatusConflict, "Another role has this name.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errRole
	}
	if err != nil {
		return err
	}
	saved, err := s.roles(r.Context(), id)
	if err != nil {
		return err
	}
	if len(saved) == 0 {
		return errRole // deleted meanwhile
	}
	httpapi.JSON(w, status, saved[0])
	return nil
}

var errRole = httpapi.Fail(http.StatusNotFound, "There is no such role.")

func (s *Service) deleteRole(w http.ResponseWriter, r *http.Request, u User) error {
	id, _ := httpapi.ParseID(r.PathValue("id"))
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(r.Context(), "DELETE FROM roles WHERE id = $1 AND NOT standard RETURNING name", id).Scan(&name); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, u.Actor(), audit.Entry{Action: audit.RoleDeleted, Subject: strconv.FormatInt(id, 10), Label: name})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "users_role_fkey" {
		return httpapi.Fail(http.StatusConflict, "Someone still has this role.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		found, err := s.roles(r.Context(), id)
		if err != nil {
			return err
		}
		if id > 0 && len(found) > 0 {
			return httpapi.Fail(http.StatusConflict, "This role is for new people and can't be deleted.")
		}
		return errRole
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func words(permissions []access.Permission) []string {
	list := make([]string, len(permissions))
	for i, p := range permissions {
		list[i] = string(p)
	}
	return list
}

// deleteTokens ends API tokens, with an entry in the log for each.
func deleteTokens(ctx context.Context, tx pgx.Tx, by audit.Actor, which string, args ...any) error {
	rows, err := tx.Query(ctx, "DELETE FROM api_tokens t USING users u WHERE u.id = t.user_id AND "+which+" RETURNING t.id::text, t.name, u.name", args...)
	if err != nil {
		return err
	}
	type ended struct{ ID, Name, Owner string }
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ended])
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return pgx.ErrNoRows
	}
	for _, t := range all {
		e := audit.Entry{Action: audit.TokenDeleted, Subject: t.ID, Label: t.Name}
		e.Changes.Text("owner", t.Owner, "")
		if err := audit.Record(ctx, tx, by, e); err != nil {
			return err
		}
	}
	return nil
}
