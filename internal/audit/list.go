package audit

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	pageSize   = 50
	lastSecond = 253402300799 // the end of the year 9999
)

// Service shows the log.
type Service struct {
	DB *pgxpool.Pool
	// Administrators lets only them through. The package auth has it, and it uses this one.
	Administrators func(func(http.ResponseWriter, *http.Request) error) http.HandlerFunc
}

// Routes adds the operation below Path.
func (s *Service) Routes(mux *http.ServeMux, Path string) {
	mux.HandleFunc("GET "+Path+"/log", s.Administrators(s.list))
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type shown struct {
	ID      string  `json:"id"`
	At      int64   `json:"at"`
	Person  *person `json:"person"` // null for the command line and the server
	Source  string  `json:"source"`
	Token   *string `json:"token"`
	Action  string  `json:"action"`
	Subject *string `json:"subject"`
	// Label is a name. For a contact it is there only while the contact exists.
	Label   *string `json:"label"`
	Count   *int    `json:"count"`
	Changes Changes `json:"changes"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	q := httpapi.ReadQuery(r)
	var by *int64
	if text := q.Text("person"); text != "" {
		id, ok := httpapi.ParseID(text)
		if !ok {
			q.Wrong("person", "It must be the id of a teammate.")
		}
		by = &id
	}
	var actions []string
	for _, a := range kinds[q.OneOf("kind", "data", "access", "settings")] {
		actions = append(actions, string(a))
	}
	moment := func(name string) *time.Time {
		if !q.Has(name) {
			return nil
		}
		seconds, err := strconv.ParseInt(q.Text(name), 10, 64)
		if err != nil || seconds < 0 || seconds > lastSecond {
			q.Wrong(name, "It must be a time in seconds since 1970.")
		}
		at := time.Unix(seconds, 0)
		return &at
	}
	from, to, after := moment("from"), moment("to"), q.Cursor("log")
	if err := q.Err(); err != nil {
		return err
	}
	var before *int64
	if after != nil {
		before = &after.ID
	}
	rows, err := s.DB.Query(r.Context(), `SELECT l.id, l.at, l.person, coalesce(u.name, ''), l.source, l.token, l.action, l.subject, coalesce(l.label, c.name, c.email, c.phone, f.name), l.count, l.changes
		FROM log l LEFT JOIN users u ON u.number = l.person LEFT JOIN contacts c ON l.action LIKE 'contact\_%' AND c.id = l.subject
			LEFT JOIN companies f ON l.action LIKE 'company\_%' AND f.id = l.subject
		WHERE ($1::bigint IS NULL OR l.person = $1) AND ($2::text[] IS NULL OR l.action = ANY ($2)) AND ($3::timestamptz IS NULL OR l.at >= $3)
			AND ($4::timestamptz IS NULL OR l.at < $4) AND ($5::bigint IS NULL OR l.id < $5)
		ORDER BY l.id DESC LIMIT $6`, by, actions, from, to, before, pageSize+1)
	if err != nil {
		return err
	}
	var last int64
	entries, err := pgx.AppendRows([]shown{}, rows, func(row pgx.CollectableRow) (e shown, err error) {
		var id int64
		var at time.Time
		var number *int64
		var name string
		err = row.Scan(&id, &at, &number, &name, &e.Source, &e.Token, &e.Action, &e.Subject, &e.Label, &e.Count, &e.Changes)
		e.ID, e.At = strconv.FormatInt(id, 10), at.Unix()
		if number != nil {
			e.Person = &person{strconv.FormatInt(*number, 10), name}
		}
		return e, err
	})
	if err != nil {
		return err
	}
	var next *string
	if len(entries) > pageSize {
		entries = entries[:pageSize]
		last, _ = strconv.ParseInt(entries[pageSize-1].ID, 10, 64)
		address := q.Next(w, r, httpapi.Cursor{Sort: "log", ID: last})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
	return nil
}
