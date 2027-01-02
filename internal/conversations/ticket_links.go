package conversations

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// The new conversation is private to this transaction. Lock its existing target first.
func lockTarget(ctx context.Context, tx pgx.Tx, u auth.User, id int64) error {
	var internal bool
	err := tx.QueryRow(ctx, "SELECT internal FROM conversations c WHERE id=$1 AND "+u.Access.ConversationsSQL("c", u.Number)+" FOR UPDATE", id).Scan(&internal)
	if errors.Is(err, pgx.ErrNoRows) {
		return errConversation
	}
	if internal {
		return httpapi.Fail(400, "Choose a customer conversation.")
	}
	return err
}

func (s *Service) link(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	id := pathID(r)
	other, _ := httpapi.ParseID(r.PathValue("other"))
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id, internal FROM conversations c WHERE id IN ($1,$2) AND "+u.Access.ConversationsSQL("c", u.Number)+" ORDER BY id FOR UPDATE", id, other)
		if err != nil {
			return err
		}
		var n, ticket, chat int64
		var internal bool
		tag, err := pgx.ForEachRow(rows, []any{&n, &internal}, func() error {
			if internal {
				ticket = n
			} else {
				chat = n
			}
			return nil
		})
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 || id != other && tag.RowsAffected() != 2 {
			return errConversation
		}
		if ticket == 0 || chat == 0 {
			return httpapi.Fail(400, "Link an internal ticket to a customer conversation.")
		}
		return changeLink(ctx, tx, ticket, chat, r.Method == "PUT")
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func changeLink(ctx context.Context, tx pgx.Tx, ticket, chat int64, add bool) error {
	sql := "DELETE FROM ticket_links WHERE ticket=$1 AND conversation=$2"
	if add {
		var full bool
		if err := tx.QueryRow(ctx, "SELECT count(*)>=1000 FROM ticket_links WHERE ticket=$1 AND conversation<>$2", ticket, chat).Scan(&full); err != nil {
			return err
		}
		if full {
			return httpapi.Fail(400, "A ticket can have at most 1000 links.")
		}
		sql = "INSERT INTO ticket_links(ticket,conversation) VALUES($1,$2) ON CONFLICT DO NOTHING"
	}
	tag, err := tx.Exec(ctx, sql, ticket, chat)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE tickets SET changed_at=clock_timestamp() WHERE conversation_id IN ($1,$2)", ticket, chat)
	return err
}

const ticketTitle = "(k.fields->>(SELECT id::text FROM ticket_fields WHERE type=k.type AND name='_default_title_' AND built_in))"
const summarySQL = `(SELECT jsonb_build_object('number',k.number::text,'title',coalesce(` + ticketTitle + `,''),'type',k.type::text,'state',k.state::text,'category',y.category) FROM tickets k JOIN ticket_types y ON y.id=k.type WHERE k.conversation_id=c.id)`

func visibleLinks(ctx context.Context, tx querier, u auth.User, id int64, app bool) ([]ticketObject, error) {
	item := `jsonb_build_object('id',c.id::text,'type',CASE WHEN k.type IS NULL THEN 'conversation' ELSE 'ticket' END,'category',y.category)`
	if app {
		item = `jsonb_strip_nulls(jsonb_build_object('id',c.id::text,'title',coalesce(` + ticketTitle + `,c.title,c.subject),'ticket',` + summarySQL + `))`
	}
	rows, err := tx.Query(ctx, `SELECT `+item+` FROM conversations c LEFT JOIN tickets k ON k.conversation_id=c.id LEFT JOIN ticket_types y ON y.id=k.type
 WHERE c.id IN (SELECT conversation FROM ticket_links WHERE ticket=$1 UNION ALL SELECT ticket FROM ticket_links WHERE conversation=$1)
 AND `+u.Access.ConversationsSQL("c", u.Number)+" ORDER BY c.id", id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[ticketObject])
}

func (t *talk) deskTicket(ctx context.Context, tx pgx.Tx, u auth.User) (ticketObject, error) {
	k := t.ticket
	typ, err := t.ticketType(ctx, tx, k.kind)
	if err != nil {
		return nil, err
	}
	var number string
	if err = tx.QueryRow(ctx, "SELECT number::text FROM tickets WHERE conversation_id=$1", t.id).Scan(&number); err != nil {
		return nil, err
	}
	links, err := visibleLinks(ctx, tx, u, t.id, true)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT jsonb_build_object('part',p.id::text) ||
 CASE WHEN p.ticket_state IS NOT NULL THEN jsonb_build_object('state',jsonb_build_object('from',p.ticket_state_before::text,'to',p.ticket_state::text))
 ELSE jsonb_build_object('field',jsonb_build_object('name',f.name,'from',p.ticket_value_before,'to',p.ticket_value)) END
 FROM (SELECT * FROM conversation_parts WHERE conversation_id=$1 AND kind<>'source'
       ORDER BY created_at DESC,id DESC LIMIT $2) p LEFT JOIN ticket_fields f ON f.id=p.ticket_field
 WHERE p.kind IN ('ticket_field','ticket_state') AND NOT p.redacted ORDER BY p.id`, t.id, mostParts)
	if err != nil {
		return nil, err
	}
	changes, err := pgx.CollectRows(rows, pgx.RowTo[ticketObject])
	return ticketObject{"number": number, "type": fmt.Sprint(k.kind), "state": fmt.Sprint(k.state.ID), "fields": typ.Shown(k.fields), "company": k.company, "links": links, "changes": changes}, err
}

// Lock all destinations before loading any ticket or contact. A link may
// have disappeared while we waited, so check membership again before copying.
func lockCopies(ctx context.Context, tx pgx.Tx, u auth.User, id int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT c.id FROM conversations c WHERE (c.id=$1 OR c.id IN
 (SELECT conversation FROM ticket_links WHERE ticket=$1)) AND `+u.Access.ConversationsSQL("c", u.Number)+" ORDER BY c.id FOR UPDATE", id)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, "SELECT conversation FROM ticket_links WHERE ticket=$1 AND conversation=ANY($2) ORDER BY conversation", id, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func copyNote(ctx context.Context, tx pgx.Tx, u auth.User, t *talk, ids []int64, p part) error {
	typ, err := t.ticketType(ctx, tx, t.ticket.kind)
	if err != nil {
		return err
	}
	if typ.Category != "Back-office" {
		return httpapi.Fail(400, "Only Back-office notes can be copied.")
	}
	p.files = nil
	for _, id := range ids {
		other, err := open(ctx, tx, id, u.Access.ConversationsSQL("c", u.Number))
		if err != nil {
			return err
		}
		if _, err = other.add(ctx, tx, p); err != nil {
			return err
		}
		if err = other.store(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}
