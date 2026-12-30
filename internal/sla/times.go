package sla

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Standard is for conversations without a team, and for teams without their own times.
const Standard = "standard"

// longest is the longest target, in minutes: a thousand hours.
const longest = 1000 * 60

// Times are office hours and targets, in minutes. A target can be missing.
type Times struct {
	Schedule
	FirstReply *int `json:"firstReply"`
	NextReply  *int `json:"nextReply"`
	Closing    *int `json:"closing"`

	source, name string
}

func (t *Times) target(kind string) *int {
	return map[string]*int{FirstReply: t.FirstReply, NextReply: t.NextReply, Closing: t.Closing}[kind]
}

func (t *Times) terms(kind string) Terms {
	if t == nil {
		return Terms{}
	}
	terms := Terms{Source: t.source, Name: t.name, Schedule: t.Schedule}
	if minutes := t.target(kind); minutes != nil {
		length := time.Duration(*minutes) * time.Minute
		terms.Target = &length
	}
	return terms
}

// check fills in what is missing, and says what is wrong.
func (t *Times) check(now time.Time) (*CompiledSchedule, map[string]string) {
	if t.Hours == nil {
		t.Hours = []Window{}
	}
	if t.Holidays == nil {
		t.Holidays = []Holiday{}
	}
	hours, wrong := ValidateSchedule(&t.Schedule)
	if wrong == nil {
		wrong = map[string]string{}
	}
	for field, minutes := range map[string]*int{"firstReply": t.FirstReply, "nextReply": t.NextReply, "closing": t.Closing} {
		if minutes == nil {
			continue
		}
		if *minutes < 1 || *minutes > longest {
			wrong[field] = fmt.Sprintf("It must be from 1 to %d minutes.", longest)
		} else if hours != nil && !hours.Reaches(now, time.Duration(*minutes)*time.Minute) {
			wrong[field] = "With these office hours it would take more than 20 years."
		}
	}
	return hours, wrong
}

const timesColumns = "zone, hours, holidays, first_reply, next_reply, closing"

func (t *Times) into() []any {
	return []any{&t.Zone, &t.Hours, &t.Holidays, &t.FirstReply, &t.NextReply, &t.Closing}
}

// timesFor returns what counts for a team, or nil if nothing was set.
func timesFor(ctx context.Context, tx pgx.Tx, team *int64) (*Times, error) {
	t := &Times{}
	err := tx.QueryRow(ctx, `SELECT coalesce(r.team::text, 'standard'), coalesce(t.name, 'Standard'), `+timesColumns+`
		FROM response_times r LEFT JOIN teams t ON t.id = r.team WHERE r.team IS NULL OR r.team = $1 ORDER BY r.team NULLS LAST LIMIT 1`, team).
		Scan(append([]any{&t.source, &t.name}, t.into()...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

// Service answers the operations about office hours and targets.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/response-times", s.Auth.Require(s.list))
	mux.HandleFunc("PUT "+auth.Path+"/response-times/{team}", s.Auth.RequireAdministrator(s.save))
	mux.HandleFunc("DELETE "+auth.Path+"/response-times/{team}", s.Auth.RequireAdministrator(s.remove))
	mux.HandleFunc("POST "+auth.Path+"/response-times/example", s.Auth.RequireAdministrator(s.example))
}

type teamTimes struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Times *Times `json:"times"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	if err := httpapi.ReadQuery(r).Err(); err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), `SELECT NULL::bigint, '', `+timesColumns+` FROM response_times WHERE team IS NULL
		UNION ALL (SELECT t.id, t.name, `+timesColumns+` FROM teams t LEFT JOIN response_times r ON r.team = t.id ORDER BY lower(t.name))`)
	if err != nil {
		return err
	}
	var standard *Times
	teams := []teamTimes{}
	var id *int64
	var name string
	var zone *string
	var t Times
	into := t.into()
	into[0] = &zone
	_, err = pgx.ForEachRow(rows, append([]any{&id, &name}, into...), func() error {
		var found *Times
		if zone != nil {
			one := t
			one.Zone, found = *zone, &one
		}
		t.Hours, t.Holidays = nil, nil
		if id == nil {
			standard = found
		} else {
			teams = append(teams, teamTimes{strconv.FormatInt(*id, 10), name, found})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"standard": standard, "teams": teams})
	return nil
}

var errTeam = &httpapi.Error{Status: http.StatusNotFound, Code: "team_not_found", Message: "There is no such team."}

// team reads the one in the path. It is nil for the standard.
func team(r *http.Request) (*int64, error) {
	if r.PathValue("team") == Standard {
		return nil, nil
	}
	id, ok := httpapi.ParseID(r.PathValue("team"))
	if !ok {
		return nil, errTeam
	}
	return &id, nil
}

// save changes the times of a team or the standard. Clocks that run keep theirs.
func (s *Service) save(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, err := team(r)
	if err != nil {
		return err
	}
	t, err := httpapi.ReadKnown[Times](w, r)
	if err != nil {
		return err
	}
	if _, wrong := t.check(time.Now()); len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO response_times (team, `+timesColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (team) DO UPDATE SET (`+timesColumns+`) = (excluded.zone, excluded.hours, excluded.holidays, excluded.first_reply, excluded.next_reply, excluded.closing)`,
		id, t.Zone, t.Hours, t.Holidays, t.FirstReply, t.NextReply, t.Closing)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errTeam
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, t)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, err := team(r)
	if err != nil {
		return err
	}
	tag, err := s.DB.Exec(r.Context(), "DELETE FROM response_times WHERE team IS NOT DISTINCT FROM $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpapi.Fail(http.StatusNotFound, "There are no such response times.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// example says when a message would be due, before anything is saved.
func (s *Service) example(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Times
		At string `json:"at"`
	}](w, r)
	if err != nil {
		return err
	}
	hours, wrong := body.check(time.Now())
	var at time.Time
	if hours != nil {
		if at, err = time.ParseInLocation("2006-01-02T15:04", body.At, hours.loc); err != nil || at.Year() < 2000 || at.Year() > 2200 {
			wrong["at"] = "It must be a local time such as 2026-12-30T16:00."
		}
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	due := func(minutes *int) *int64 {
		if minutes == nil {
			return nil
		}
		t := hours.Add(at, time.Duration(*minutes)*time.Minute)
		return seconds(&t)
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"firstReply": due(body.FirstReply), "nextReply": due(body.NextReply), "closing": due(body.Closing)})
	return nil
}
