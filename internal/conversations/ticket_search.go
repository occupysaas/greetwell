package conversations

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Compare seconds as returned by the ticket, including for ranges and IN.
var ticketSearch = map[string]compat.SearchField{
	"id":                {Column: "c.id::text"},
	"created_at":        {Column: "floor(extract(epoch FROM k.created_at))::bigint", Kind: compat.Number},
	"updated_at":        {Column: "floor(extract(epoch FROM greatest(k.changed_at,c.updated_at)))::bigint", Kind: compat.Number},
	"snoozed_until":     {Column: "floor(extract(epoch FROM c.snoozed_until))::bigint", Kind: compat.Number},
	"title":             {Column: ticketTitle},
	"description":       {Column: "(k.fields->>(SELECT id::text FROM ticket_fields WHERE type=k.type AND name='_default_description_' AND built_in))"},
	"category":          {Column: "CASE y.category WHEN 'Customer' THEN 'request' WHEN 'Back-office' THEN 'task' ELSE 'tracker' END"},
	"ticket_type_id":    {Column: "k.type::text"},
	"contact_ids":       searchable["contact_ids"],
	"teammate_ids":      searchable["teammate_ids"],
	"admin_assignee_id": {Column: "c.assignee::text"},
	"team_assignee_id":  {Column: "c.team::text"},
	"open":              searchable["open"],
	"state":             {Column: "s.category"},
}

func (s *Service) searchTickets(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	out := []ticketObject{}
	var result ticketObject
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := &compat.Query{Fields: ticketSearch}
		q.Ready = func(q *compat.Query, f compat.Filter) (string, bool, error) {
			key, ok := strings.CutPrefix(f.Field, "ticket_attribute.")
			id, valid := httpapi.ParseID(key)
			if !ok || !valid {
				return "", false, nil
			}
			var kind string
			err := tx.QueryRow(ctx, "SELECT kind FROM ticket_fields WHERE id=$1", id).Scan(&kind)
			if err == pgx.ErrNoRows {
				return "", false, nil
			}
			if err != nil {
				return "", true, err
			}
			// Compile the comparison first. Empty IN lists need no key parameter.
			field := compat.SearchField{Column: "(k.fields->>attribute_key::text)"}
			switch kind {
			case "integer", "datetime":
				field.Column += "::bigint"
				field.Kind = compat.Number
			case "decimal":
				field.Column += "::numeric"
				field.Kind = compat.Decimal
			case "boolean":
				field.Column += "::boolean"
				field.Kind = compat.Boolean
			}
			one := compat.Query{Args: q.Args, Fields: map[string]compat.SearchField{f.Field: field}}
			sql, err := one.Compile(f)
			q.Args = one.Args
			if strings.Contains(sql, "attribute_key") {
				sql = strings.ReplaceAll(sql, "attribute_key", q.Arg(key))
			}
			return sql, true, err
		}
		condition, p, err := compat.ReadSearch(w, r, q, 20)
		if err != nil {
			return err
		}
		sees := u.Access.ConversationsSQL("c", u.Number)
		from := ` FROM tickets k JOIN conversations c ON c.id=k.conversation_id JOIN ticket_types y ON y.id=k.type JOIN ticket_states s ON s.id=k.state WHERE ` + sees + " AND " + condition
		after := q.Arg(p.After)
		var total, before int
		if err = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE "+after+"::bigint>0 AND c.id>="+after+")"+from, q.Args...).Scan(&total, &before); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT c.id"+from+" AND ("+after+"::bigint=0 OR c.id<"+after+") ORDER BY c.id DESC LIMIT "+q.Arg(p.Size), q.Args...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		types := ticketTypes{}
		var last int64
		for _, id := range ids {
			t, err := readTalk(ctx, tx, id, sees, false)
			if err != nil {
				return err
			}
			t.types = types
			item, err := t.shownTicket(ctx, tx, s.Auth.Origin(r), u)
			if err != nil {
				return err
			}
			out = append(out, item)
			last = id
		}
		result = ticketObject{"tickets": out, "type": "ticket.list", "total_count": total, "pages": p.Pages(total, before, len(ids), last)}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, 200, result)
	return nil
}
