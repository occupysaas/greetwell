// Package tickets keeps the definitions shared by the inbox and the compatible API.
package tickets

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

type Type struct {
	ID               int64   `json:"id,string"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	Icon             string  `json:"icon"`
	Category         string  `json:"category"`
	Archived         bool    `json:"archived"`
	Fields           []Field `json:"fields"`
	States           []State `json:"-"`
	IsInternal       bool    `json:"-"`
	created, updated time.Time
}

type Field struct {
	ID                  int64  `json:"id,string"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Kind                string `json:"kind"`
	Multiline           bool   `json:"multiline"`
	Items               []Item `json:"items"`
	Required            bool   `json:"required"`
	Archived            bool   `json:"archived"`
	BuiltIn             bool   `json:"builtIn"`
	RequiredForContacts bool   `json:"-"`
	VisibleOnCreate     bool   `json:"-"`
	VisibleToContacts   bool   `json:"-"`
	created, updated    time.Time
}

type Item struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Archived bool   `json:"archived"`
}

type State struct {
	ID           int64   `json:"id,string"`
	Category     string  `json:"category"`
	Name         *string `json:"name"`
	CustomerName *string `json:"customerName"`
	Archived     bool    `json:"archived"`
}

func (t Type) First(category string) (State, bool) {
	for _, s := range t.States {
		if !s.Archived && s.Category == category {
			return s, true
		}
	}
	return State{}, false
}

var notFound = &httpapi.Error{Status: 404, Code: "ticket_type_not_found", Message: "There is no such ticket type."}

func Load(ctx context.Context, tx pgx.Tx, id int64) (Type, error) {
	if id <= 0 {
		return Type{}, notFound
	}
	types, err := loadTypes(ctx, tx, id)
	if err != nil {
		return Type{}, err
	}
	if len(types) == 0 {
		return Type{}, notFound
	}
	return types[0], nil
}

// Read all definitions in three queries for the settings page.
func loadTypes(ctx context.Context, tx pgx.Tx, id int64) ([]Type, error) {
	rows, err := tx.Query(ctx, `SELECT id,name,description,icon,category,is_internal,archived,created_at,updated_at
 FROM ticket_types WHERE $1=0::bigint OR id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	types, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Type, error) {
		t := Type{Fields: []Field{}}
		err := row.Scan(&t.ID, &t.Name, &t.Description, &t.Icon, &t.Category, &t.IsInternal, &t.Archived, &t.created, &t.updated)
		return t, err
	})
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Type{}
	for i := range types {
		byID[types[i].ID] = &types[i]
	}
	rows, err = tx.Query(ctx, `SELECT type,id,name,description,kind,multiline,items,required,required_for_contacts,visible_on_create,
 visible_to_contacts,built_in,archived,created_at,updated_at FROM ticket_fields WHERE $1=0::bigint OR type=$1 ORDER BY type,position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner int64
		var f Field
		if err := rows.Scan(&owner, &f.ID, &f.Name, &f.Description, &f.Kind, &f.Multiline, &f.Items, &f.Required, &f.RequiredForContacts,
			&f.VisibleOnCreate, &f.VisibleToContacts, &f.BuiltIn, &f.Archived, &f.created, &f.updated); err != nil {
			return nil, err
		}
		if t := byID[owner]; t != nil {
			t.Fields = append(t.Fields, f)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT l.type,s.id,s.category,s.name,s.customer_name,s.archived FROM ticket_type_states l
 JOIN ticket_states s ON s.id=l.state WHERE $1=0::bigint OR l.type=$1 ORDER BY l.type,l.position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner int64
		var s State
		if err := rows.Scan(&owner, &s.ID, &s.Category, &s.Name, &s.CustomerName, &s.Archived); err != nil {
			return nil, err
		}
		if t := byID[owner]; t != nil {
			t.States = append(t.States, s)
		}
	}
	return types, rows.Err()
}

type object = map[string]any

func (t Type) app() any {
	ids := []string{}
	for _, s := range t.States {
		ids = append(ids, key(s.ID))
	}
	return struct {
		Type
		IDs []string `json:"states"`
	}{t, ids}
}

func (f Field) shown(owner int64, position int) object {
	options := object{"multiline": f.Multiline}
	if f.Kind == "list" {
		items := []Item{}
		for _, item := range f.Items {
			if !item.Archived {
				items = append(items, item)
			}
		}
		options["list_items"] = items
	}
	return object{"type": "ticket_type_attribute", "id": key(f.ID), "workspace_id": compat.Workspace, "ticket_type_id": owner,
		"name": f.Name, "description": f.Description, "data_type": f.Kind, "order": position, "input_options": options,
		"required_to_create": f.Required, "required_to_create_for_contacts": f.RequiredForContacts, "visible_on_create": f.VisibleOnCreate,
		"visible_to_contacts": f.VisibleToContacts, "default": f.BuiltIn, "archived": f.Archived, "created_at": f.created.Unix(), "updated_at": f.updated.Unix()}
}

func (t Type) ShownType() object {
	fields, states := []object{}, []object{}
	for i, f := range t.Fields {
		fields = append(fields, f.shown(t.ID, i+1))
	}
	for _, s := range t.States {
		states = append(states, s.Shown())
	}
	return object{"type": "ticket_type", "id": key(t.ID), "workspace_id": compat.Workspace, "name": t.Name,
		"category": t.Category, "description": t.Description, "icon": t.Icon, "archived": t.Archived,
		"created_at": t.created.Unix(), "updated_at": t.updated.Unix(),
		"ticket_type_attributes": object{"type": "ticket_type_attribute.list", "ticket_type_attributes": fields},
		"ticket_states":          object{"type": "ticket_state.list", "data": states}}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ticket_types", s.Auth.Require(s.list))
	mux.HandleFunc("GET /ticket_types/{ticket_type_id}", s.Auth.Require(s.list))
	mux.HandleFunc("GET /ticket_states", s.Auth.Require(s.list))
	mux.HandleFunc("GET "+auth.Path+"/ticket-types", s.Auth.Require(s.list))
	mux.HandleFunc("POST /ticket_types", s.Auth.Require(s.save))
	mux.HandleFunc("PUT /ticket_types/{ticket_type_id}", s.Auth.Require(s.save))
	mux.HandleFunc("POST /ticket_types/{ticket_type_id}/attributes", s.Auth.Require(s.save))
	mux.HandleFunc("PUT /ticket_types/{ticket_type_id}/attributes/{attribute_id}", s.Auth.Require(s.save))
	mux.HandleFunc("POST "+auth.Path+"/ticket-types", s.Auth.Require(s.save))
	mux.HandleFunc("PUT "+auth.Path+"/ticket-types/{id}", s.Auth.Require(s.save))
	mux.HandleFunc("POST "+auth.Path+"/ticket-states", s.Auth.Require(s.save))
	mux.HandleFunc("PUT "+auth.Path+"/ticket-states/{id}", s.Auth.Require(s.save))
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := u.Access.NeedConversations(); err != nil {
		return err
	}
	if err := httpapi.ReadQuery(r).Err(); err != nil {
		return err
	}
	ctx := r.Context()
	var result any
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if raw := r.PathValue("ticket_type_id"); raw != "" {
			id, ok := httpapi.ParseID(raw)
			if !ok {
				return notFound
			}
			t, err := Load(ctx, tx, id)
			if err != nil {
				return err
			}
			result = t.ShownType()
			return nil
		}
		types, err := loadTypes(ctx, tx, 0)
		if err != nil {
			return err
		}
		data := []any{}
		switch r.URL.Path {
		case "/ticket_types":
			for _, t := range types {
				data = append(data, t.ShownType())
			}
			result = object{"type": "ticket_type.list", "data": data}
		case "/ticket_states":
			states, err := allStates(ctx, tx)
			if err != nil {
				return err
			}
			for _, state := range states {
				row := state.Shown()
				row["archived"] = state.Archived
				used := []object{}
				for _, t := range types {
					for _, st := range t.States {
						if st.ID == state.ID {
							used = append(used, t.ShownType())
						}
					}
				}
				row["ticket_types"] = object{"type": "ticket_type.list", "data": used}
				data = append(data, row)
			}
			result = object{"type": "ticket_state.list", "data": data}
		default:
			states, err := allStates(ctx, tx)
			if err != nil {
				return err
			}
			for _, t := range types {
				data = append(data, t.app())
			}
			var available bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM mailboxes WHERE enabled AND is_default)").Scan(&available); err != nil {
				return err
			}
			result = object{"types": data, "states": states, "hasMailbox": available}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, 200, result)
	return nil
}

func (s *Service) save(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if !u.Administrator {
		return httpapi.Fail(403, "Only administrators can do this.")
	}
	ctx := r.Context()
	var result any
	var entry audit.Entry
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Serialize settings edits so the limits and the last state checks hold together.
		if _, err := tx.Exec(ctx, "LOCK TABLE ticket_types IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var err error
		switch {
		case strings.Contains(r.Pattern, "/ticket-states"):
			result, entry, err = saveState(w, r, tx)
		case strings.Contains(r.Pattern, "/attributes"):
			result, entry, err = saveAttribute(w, r, tx)
		default:
			result, entry, err = saveType(w, r, tx)
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), entry)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return invalid("name")
	}
	if err != nil {
		return err
	}
	status := 200
	if r.Method == "POST" && strings.HasPrefix(r.URL.Path, auth.Path+"/") {
		status = 201
	}
	httpapi.JSON(w, status, result)
	return nil
}

func invalid(name string) error {
	return httpapi.Invalid(map[string]string{name: "Choose another value."})
}
