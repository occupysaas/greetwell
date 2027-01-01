package tickets

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

func (s State) Shown() object {
	label := map[string]string{"submitted": "Submitted", "in_progress": "In progress", "waiting_on_customer": "Waiting on customer", "resolved": "Resolved"}[s.Category]
	customer := label
	if s.Category == "waiting_on_customer" {
		customer = "Waiting on you"
	}
	if s.Name != nil {
		label = *s.Name
	}
	if s.CustomerName != nil {
		customer = *s.CustomerName
	}
	return object{"type": "ticket_state", "id": key(s.ID), "category": s.Category, "internal_label": label, "external_label": customer}
}

func allStates(ctx context.Context, tx pgx.Tx) ([]State, error) {
	rows, err := tx.Query(ctx, "SELECT id,category,name,customer_name,archived FROM ticket_states ORDER BY position")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[State])
}

func saveState(w http.ResponseWriter, r *http.Request, tx pgx.Tx) (any, audit.Entry, error) {
	var e audit.Entry
	b, err := httpapi.ReadKnown[struct {
		Category     *string `json:"category"`
		Name         *string `json:"name"`
		CustomerName *string `json:"customerName"`
		Archived     *bool   `json:"archived"`
	}](w, r)
	if err != nil {
		return nil, e, err
	}
	ctx := r.Context()
	states, err := allStates(ctx, tx)
	if err != nil {
		return nil, e, err
	}
	var s State
	if r.Method == "POST" {
		if b.Category == nil || b.Name == nil || b.CustomerName == nil {
			return nil, e, invalid("state")
		}
		switch *b.Category {
		case "submitted", "in_progress", "waiting_on_customer", "resolved":
			s.Category = *b.Category
		default:
			return nil, e, invalid("category")
		}
		e.Action = audit.TicketStateAdded
	} else {
		if b.Category != nil {
			return nil, e, invalid("category")
		}
		for _, state := range states {
			if key(state.ID) == r.PathValue("id") {
				s = state
			}
		}
		if s.ID == 0 {
			return nil, e, httpapi.Fail(404, "There is no such state.")
		}
		e.Action = audit.TicketStateChanged
	}
	if b.Name != nil {
		s.Name = b.Name
	}
	if b.CustomerName != nil {
		s.CustomerName = b.CustomerName
	}
	for _, label := range []*string{s.Name, s.CustomerName} {
		if label != nil {
			*label = strings.TrimSpace(*label)
			if !validText(*label) {
				return nil, e, invalid("name")
			}
		}
	}
	if b.Archived != nil {
		s.Archived = *b.Archived
	}
	active, total := 0, len(states)
	if s.ID == 0 {
		total++
	}
	for _, other := range states {
		if other.ID != s.ID && !other.Archived {
			active++
		}
	}
	if !s.Archived {
		active++
	}
	if !withinLimit(active, total, maxStates) {
		return nil, e, invalid("state")
	}
	if s.ID == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO ticket_states(category,name,customer_name,position,archived)
 VALUES($1,$2,$3,$4,$5) RETURNING id`, s.Category, s.Name, s.CustomerName, len(states)+1, s.Archived).Scan(&s.ID)
	} else {
		if s.Archived {
			var needed bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ticket_type_states l WHERE l.state=$1
 AND $2::text<>'waiting_on_customer' AND NOT EXISTS (
 SELECT FROM ticket_type_states other JOIN ticket_states st ON st.id=other.state
 WHERE other.type=l.type AND st.category=$2 AND st.id<>$1 AND NOT st.archived))`, s.ID, s.Category).Scan(&needed)
			if err != nil {
				return nil, e, err
			}
			if needed {
				return nil, e, invalid("archived")
			}
			if _, err = tx.Exec(ctx, "DELETE FROM ticket_type_states WHERE state=$1", s.ID); err != nil {
				return nil, e, err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE ticket_states SET name=$2,customer_name=$3,archived=$4 WHERE id=$1", s.ID, s.Name, s.CustomerName, s.Archived)
	}
	e.Subject = key(s.ID)
	e.Label = s.Shown()["internal_label"].(string)
	return s, e, err
}

func setStates(ctx context.Context, tx pgx.Tx, id int64, ids []string) error {
	states, err := allStates(ctx, tx)
	if err != nil {
		return err
	}
	available := map[string]State{}
	for _, s := range states {
		if !s.Archived {
			available[key(s.ID)] = s
		}
	}
	if ids == nil {
		// Prefer the original four. A replacement can take over after archival.
		used := map[string]bool{}
		for _, s := range states {
			if !s.Archived && !used[s.Category] {
				ids = append(ids, key(s.ID))
				used[s.Category] = true
			}
		}
	}
	categories := map[string]bool{}
	ordered := []int64{}
	for _, raw := range ids {
		s, ok := available[raw]
		if !ok {
			return invalid("states")
		}
		delete(available, raw)
		categories[s.Category] = true
		ordered = append(ordered, s.ID)
	}
	if !categories["submitted"] || !categories["in_progress"] || !categories["resolved"] {
		return invalid("states")
	}
	if _, err := tx.Exec(ctx, "DELETE FROM ticket_type_states WHERE type=$1", id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ticket_type_states(type,state,position)
 SELECT $1,state,position FROM unnest($2::bigint[]) WITH ORDINALITY AS s(state,position)`, id, ordered)
	return err
}
