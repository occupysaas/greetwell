// Package teams keeps groups of teammates, and shares out conversations in them.
package teams

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	longestName = 100
	mostMembers = 500
	highestMost = 1000
)

// Service answers the operations about teams.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /teams", s.Auth.Require(s.list))
	mux.HandleFunc("GET /teams/{team_id}", s.Auth.Require(s.show))
	mux.HandleFunc("POST "+auth.Path+"/teams", s.Auth.RequireAdministrator(s.save))
	mux.HandleFunc("PUT "+auth.Path+"/teams/{id}", s.Auth.RequireAdministrator(s.save))
	mux.HandleFunc("DELETE "+auth.Path+"/teams/{id}", s.Auth.RequireAdministrator(s.delete))
}

type team struct {
	Type         string  `json:"type"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Members      []int64 `json:"admin_ids"`
	Distribution string  `json:"distribution_method"`
	Most         *int    `json:"assignment_limit,omitempty"`
}

var errTeam = &httpapi.Error{Status: http.StatusNotFound, Code: "team_not_found", Message: "There is no such team."}

// find returns all teams, or the one with this id.
func (s *Service) find(ctx context.Context, id int64) ([]team, error) {
	rows, err := s.DB.Query(ctx, `SELECT t.id, t.name, t.distribution, t.most,
			ARRAY(SELECT m.person FROM team_members m JOIN users u ON u.number = m.person WHERE m.team = t.id AND u.active ORDER BY m.person)
		FROM teams t WHERE $1 = 0 OR t.id = $1 ORDER BY lower(t.name)`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (team, error) {
		t := team{Type: "team"}
		var id int64
		err := row.Scan(&id, &t.Name, &t.Distribution, &t.Most, &t.Members)
		t.ID = strconv.FormatInt(id, 10)
		return t, err
	})
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	if err := httpapi.ReadQuery(r).Err(); err != nil {
		return err
	}
	found, err := s.find(r.Context(), 0)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "team.list", "teams": append([]team{}, found...)})
	return nil
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := httpapi.ParseID(r.PathValue("team_id"))
	if !ok {
		return errTeam
	}
	return s.one(w, r, http.StatusOK, id)
}

func (s *Service) one(w http.ResponseWriter, r *http.Request, status int, id int64) error {
	found, err := s.find(r.Context(), id)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errTeam
	}
	httpapi.JSON(w, status, found[0])
	return nil
}

// save creates a team, or changes the one in the path.
func (s *Service) save(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name         string   `json:"name"`
		Distribution string   `json:"distribution"`
		Most         *int     `json:"most"`
		Members      []string `json:"members"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestName {
		wrong["name"] = fmt.Sprintf("It can have at most %d characters.", longestName)
	}
	if !slices.Contains([]string{"manual", "round_robin", "load_balanced"}, body.Distribution) {
		wrong["distribution"] = "It must be one of: manual, round_robin, load_balanced."
	}
	if body.Most != nil && (body.Distribution != "load_balanced" || *body.Most < 1 || *body.Most > highestMost) {
		wrong["most"] = fmt.Sprintf("It must be a number from 1 to %d, and only for load_balanced.", highestMost)
	}
	members := []int64{}
	for _, text := range body.Members {
		id, ok := httpapi.ParseID(text)
		if !ok {
			wrong["members"] = "They must be ids of teammates."
		}
		members = append(members, id)
	}
	slices.Sort(members)
	members = slices.Compact(members)
	if len(members) > mostMembers {
		wrong["members"] = fmt.Sprintf("There can be at most %d.", mostMembers)
	}
	ctx, status := r.Context(), http.StatusOK
	var id int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var known int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM users WHERE number = ANY ($1) AND active", members).Scan(&known); err != nil {
			return err
		}
		if known != len(members) && wrong["members"] == "" {
			wrong["members"] = "One of them isn't an active teammate."
		}
		if len(wrong) > 0 {
			return httpapi.Invalid(wrong)
		}
		e := audit.Entry{Action: audit.TeamAdded, Label: name}
		var before string
		var were []string
		if r.PathValue("id") == "" {
			status = http.StatusCreated
			err = tx.QueryRow(ctx, "INSERT INTO teams (name, distribution, most) VALUES ($1, $2, $3) RETURNING id", name, body.Distribution, body.Most).Scan(&id)
		} else {
			number, _ := httpapi.ParseID(r.PathValue("id"))
			e.Action = audit.TeamChanged
			// The lock comes first, so that the members are those that the change before left.
			if err := tx.QueryRow(ctx, "SELECT name FROM teams WHERE id = $1 FOR UPDATE", number).Scan(&before); errors.Is(err, pgx.ErrNoRows) {
				return errTeam
			} else if err != nil {
				return err
			}
			if were, err = memberNames(ctx, tx, number); err != nil {
				return err
			}
			err = tx.QueryRow(ctx, "UPDATE teams SET name = $2, distribution = $3, most = $4 WHERE id = $1 RETURNING id", number, name, body.Distribution, body.Most).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errTeam
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM team_members WHERE team = $1 AND person <> ALL ($2)", id, members); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO team_members (team, person) SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING", id, members)
		if err != nil {
			return err
		}
		are, err := memberNames(ctx, tx, id)
		if err != nil {
			return err
		}
		e.Subject = strconv.FormatInt(id, 10)
		if before != "" {
			e.Changes.Text("name", before, name)
		}
		e.Changes.Members("members", were, are)
		if before != "" && len(e.Changes) == 0 {
			return nil // how it shares conversations out is no access
		}
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "teams_name" {
		return httpapi.Fail(http.StatusConflict, "Another team has this name.")
	}
	if err != nil {
		return err
	}
	return s.one(w, r, status, id)
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, _ := httpapi.ParseID(r.PathValue("id"))
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		// Whoever changes a conversation also locks it before the team.
		if _, err := tx.Exec(r.Context(), "SELECT FROM conversations WHERE team = $1 ORDER BY id FOR UPDATE", id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE conversations SET queued = false WHERE team = $1 AND queued", id); err != nil {
			return err
		}
		var name string
		err := tx.QueryRow(r.Context(), "DELETE FROM teams WHERE id = $1 RETURNING name", id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return errTeam
		}
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, u.Actor(), audit.Entry{Action: audit.TeamDeleted, Subject: strconv.FormatInt(id, 10), Label: name})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Known says whether there is such a team, and keeps it until the end of tx.
func Known(ctx context.Context, tx pgx.Tx, id int64) (bool, error) {
	err := tx.QueryRow(ctx, "SELECT id FROM teams WHERE id = $1 FOR KEY SHARE", id).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// HasMember says whether a person is in a team.
func HasMember(ctx context.Context, tx pgx.Tx, team, person int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM team_members WHERE team = $1 AND person = $2)", team, person).Scan(&yes)
	return
}

// Next picks who gets the next conversation of a team, or nobody. With wait, nobody is
// free now but someone may be later: a team that shares out by hand never waits.
func Next(ctx context.Context, tx pgx.Tx, id int64) (person *int64, wait bool, err error) {
	var distribution string
	var most *int
	// One at a time in each team, so that two conversations don't go to the same person.
	err = tx.QueryRow(ctx, "SELECT distribution, most FROM teams WHERE id = $1 FOR NO KEY UPDATE", id).Scan(&distribution, &most)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && distribution == "manual") {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var next int64
	err = tx.QueryRow(ctx, `SELECT m.person FROM team_members m JOIN users u ON u.number = m.person LEFT JOIN roles r ON r.id = u.role,
			LATERAL (SELECT CASE WHEN $2 THEN (SELECT count(*) FROM conversations c WHERE c.assignee = m.person AND c.state = 'open') ELSE 0 END AS open) load
		WHERE m.team = $1 AND u.active AND NOT u.away AND (u.administrator OR (r.conversations <> 'none' AND 'write_conversations' = ANY (r.permissions)))
			AND ($3::integer IS NULL OR load.open < $3)
		ORDER BY load.open, m.given NULLS FIRST, m.person LIMIT 1`, id, distribution == "load_balanced", most).Scan(&next)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	// Not now(): that is when the transaction began, which can be before the last one's.
	_, err = tx.Exec(ctx, "UPDATE team_members SET given = clock_timestamp() WHERE team = $1 AND person = $2", id, next)
	return &next, false, err
}

// memberNames are for the log. The address tells people with one name apart.
func memberNames(ctx context.Context, tx pgx.Tx, team int64) ([]string, error) {
	rows, err := tx.Query(ctx, "SELECT u.name || ' <' || u.email || '>' FROM team_members m JOIN users u ON u.number = m.person WHERE m.team = $1 ORDER BY u.number", team)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
