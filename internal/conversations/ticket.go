package conversations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/tickets"
)

func desk(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, auth.Path+"/") }

var noTicket = &httpapi.Error{Status: 404, Code: "ticket_not_found", Message: "There is no such ticket."}

type ticketFields = map[string]json.RawMessage
type ticketContact struct {
	ID       string `json:"id"`
	External string `json:"external_id"`
	Email    string `json:"email"`
}
type ticketAssignment struct {
	Admin string `json:"admin_assignee_id"`
	Team  string `json:"team_assignee_id"`
}

func (s *Service) convertTicket(w http.ResponseWriter, r *http.Request, u auth.User) error {
	type request struct {
		Type   string       `json:"ticket_type_id"`
		Fields ticketFields `json:"attributes"`
	}
	var body request
	var err error
	if desk(r) {
		input, e := httpapi.ReadKnown[struct {
			Type   string       `json:"type"`
			Fields ticketFields `json:"fields"`
		}](w, r)
		err = e
		body.Type, body.Fields = input.Type, input.Fields
	} else {
		body, err = httpapi.ReadKnown[request](w, r)
	}
	if err != nil {
		return err
	}
	return s.ticketRequest(w, r, u, pathID(r), func(ctx context.Context, tx pgx.Tx, t *talk) error {
		if t.internal || t.ticket != nil {
			return httpapi.Fail(400, "Only an ordinary conversation can become a customer ticket.")
		}
		return t.makeTicket(ctx, tx, teammate(u.Number), body.Type, body.Fields, "", nil)
	})
}

func (s *Service) createTicket(w http.ResponseWriter, r *http.Request, u auth.User) error {
	type request struct {
		Type       string               `json:"ticket_type_id"`
		Contacts   []ticketContact      `json:"contacts"`
		Fields     ticketFields         `json:"ticket_attributes"`
		Company    compat.Field[string] `json:"company_id"`
		Channel    string               `json:"channel"`
		Created    compat.Field[int64]  `json:"created_at"`
		Assignment ticketAssignment     `json:"assignment"`
		Link       string               `json:"conversation_to_link_id"`
		Quiet      bool                 `json:"skip_notifications"`
	}
	var body request
	var err error
	if desk(r) {
		input, e := httpapi.ReadKnown[struct {
			Type    string       `json:"type"`
			Contact string       `json:"contact"`
			Fields  ticketFields `json:"fields"`
			Channel string       `json:"channel"`
			Link    string       `json:"link"`
		}](w, r)
		err = e
		body.Type, body.Contacts, body.Fields, body.Channel, body.Link = input.Type, []ticketContact{{ID: input.Contact}}, input.Fields, input.Channel, input.Link
	} else {
		body, err = httpapi.ReadKnown[request](w, r)
	}
	if err != nil {
		return err
	}
	if len(body.Contacts) != 1 {
		return httpapi.Fail(400, "Choose one contact.")
	}
	contact := body.Contacts[0]
	if contact == (ticketContact{}) || contact.ID != "" && (contact.External != "" || contact.Email != "") || contact.External != "" && contact.Email != "" {
		return httpapi.Fail(400, "Identify the contact by id, external id or email.")
	}
	wrong := compat.Problems{}
	var at *time.Time
	wrong.Time("created_at", body.Created, &at)
	var email *string
	wrong.Email("email", compat.Field[string]{Sent: true, Value: &contact.Email}, &email)
	if err := wrong.Err(); err != nil {
		return err
	}
	if body.Channel != "" && body.Channel != "email" && !(desk(r) && body.Channel == "messenger") {
		return httpapi.Fail(400, "Choose email or leave channel out.")
	}
	return s.ticketRequest(w, r, u, 0, func(ctx context.Context, tx pgx.Tx, t *talk) error {
		if email != nil {
			if err := LockContact(ctx, tx, *email); err != nil {
				return err
			}
		}
		var other int64
		if body.Link != "" {
			other, _ = httpapi.ParseID(body.Link)
			if err := lockTarget(ctx, tx, u, other); err != nil {
				return err
			}
		}
		typeID, _ := httpapi.ParseID(body.Type)
		if err := tx.QueryRow(ctx, "SELECT is_internal FROM ticket_types WHERE id=$1", typeID).Scan(&t.internal); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if t.internal && body.Channel != "" {
			return httpapi.Fail(400, "Internal tickets have no channel.")
		}
		if !t.internal && body.Channel == "" {
			body.Channel = "messenger"
		}
		if other != 0 && !t.internal {
			return httpapi.Fail(400, "Only internal tickets can link to conversations.")
		}
		var err error
		var box *int64
		if body.Channel == "email" {
			err = tx.QueryRow(ctx, "SELECT id FROM mailboxes WHERE is_default AND enabled FOR KEY SHARE").Scan(&box)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpapi.Fail(400, "Choose a default mailbox first.")
			}
			if err != nil {
				return err
			}
		}
		t.state, t.read, t.quiet = "open", true, body.Quiet
		err = tx.QueryRow(ctx, `INSERT INTO conversations(delivered_as,state,read,from_widget,mailbox_id,created_at,active_at,internal)
 VALUES('admin_initiated','open',true,$1,$2,coalesce($3,now()),coalesce($3,now()),$4) RETURNING id`, body.Channel == "messenger", box, at, t.internal).Scan(&t.id)
		if err != nil {
			return err
		}
		who := identity{ID: contact.ID, ExternalID: contact.External, Email: text(email)}
		if who.empty() {
			return errContact
		}
		with, err := who.find(ctx, tx, 0)
		if errors.Is(err, errContact) && email != nil {
			with, err = newLead(ctx, tx, *email)
		}
		if err != nil {
			return err
		}
		if body.Channel == "email" {
			var allowed bool
			if err := tx.QueryRow(ctx, "SELECT email IS NOT NULL AND NOT blocked AND NOT has_hard_bounced FROM contacts WHERE id=$1", with.id).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return httpapi.Invalid(map[string]string{"contact": "This contact cannot receive email."})
			}
		}
		if _, err = tx.Exec(ctx, "INSERT INTO conversation_contacts(conversation_id,contact_id) VALUES($1,$2)", t.id, with.id); err != nil {
			return err
		}
		by := teammate(u.Number)
		if _, err = t.add(ctx, tx, part{kind: "source", author: by, at: at}); err != nil {
			return err
		}
		if err = t.makeTicket(ctx, tx, by, body.Type, body.Fields, body.Channel, at); err != nil {
			return err
		}
		if err = t.company(ctx, tx, body.Company); err != nil {
			return err
		}
		if other != 0 {
			if err = changeLink(ctx, tx, t.id, other, true); err != nil {
				return err
			}
		}
		a := body.Assignment
		if a.Admin != "" {
			id, ok := party{ID: a.Admin}.assignee()
			if !ok {
				return httpapi.Fail(400, "Choose a teammate.")
			}
			if err = t.toPerson(ctx, tx, id, part{author: by}); err != nil {
				return err
			}
		}
		if a.Team != "" {
			id, ok := party{ID: a.Team}.assignee()
			if !ok {
				return httpapi.Fail(400, "Choose a team.")
			}
			person := t.assignee
			if err = t.toTeam(ctx, tx, id, part{author: by}); err != nil {
				return err
			}
			if person != nil && number(person) != number(t.assignee) {
				return httpapi.Fail(400, "Choose a member of this team.")
			}
		}
		return nil
	})
}

func (t *talk) makeTicket(ctx context.Context, tx pgx.Tx, by author, raw string, fields ticketFields, channel string, at *time.Time) error {
	id, ok := httpapi.ParseID(raw)
	if !ok {
		return httpapi.Fail(400, "Choose a ticket type.")
	}
	// Hold the category stable through the deferred internal-ticket check.
	if _, err := tx.Exec(ctx, "SELECT id FROM ticket_types WHERE id=$1 FOR SHARE", id); err != nil {
		return err
	}
	typ, err := t.ticketType(ctx, tx, id)
	if err != nil {
		return err
	}
	state, ok := typ.First("submitted")
	if typ.Archived || typ.IsInternal != t.internal || !ok {
		return httpapi.Fail(400, "Choose an active customer ticket type.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO tickets(conversation_id,type,state,channel,created_at) VALUES($1,$2,$3,$4,coalesce($5,now()))`, t.id, id, state.ID, channel, at)
	if err != nil {
		return err
	}
	t.ticket = &ticket{kind: id}
	if err = t.setState(ctx, tx, state, by); err != nil {
		return err
	}
	return t.setFields(ctx, tx, by, typ, fields)
}

func (t *talk) company(ctx context.Context, tx pgx.Tx, f compat.Field[string]) error {
	if !f.Sent || f.Value == nil && t.ticket.company == nil {
		return nil
	}
	if f.Value != nil {
		if t.ticket.company != nil && *f.Value == *t.ticket.company {
			return nil
		}
		var id string
		err := tx.QueryRow(ctx, "SELECT id FROM companies WHERE id=$1 FOR KEY SHARE", *f.Value).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(400, "Choose an existing company.")
		}
		if err != nil {
			return err
		}
	}
	t.changed, t.ticket.changed = true, true
	t.ticket.company = f.Value
	_, err := tx.Exec(ctx, "UPDATE tickets SET company_id=$2 WHERE conversation_id=$1", t.id, f.Value)
	return err
}

func (t *talk) setFields(ctx context.Context, tx pgx.Tx, by author, typ tickets.Type, sent ticketFields) error {
	if len(sent) == 0 {
		return nil
	}
	wrong := compat.Problems{}
	values := typ.Read(sent, t.ticket.fields, wrong)
	if err := wrong.Err(); err != nil {
		return err
	}
	changed := false
	for _, f := range typ.Fields {
		key := strconv.FormatInt(f.ID, 10)
		before, after := t.ticket.fields[key], values[key]
		// JSONB returns literal characters that json.Marshal escapes.
		normalized, err := json.Marshal(before)
		if err != nil {
			return err
		}
		if bytes.Equal(before, after) || bytes.Equal(normalized, after) {
			continue
		}
		changed = true
		if _, err := t.add(ctx, tx, part{author: by, kind: "ticket_field", fieldID: &f.ID, value: after, previousValue: before}); err != nil {
			return err
		}
	}
	if !changed {
		return nil
	}
	t.ticket.changed, t.ticket.fields = true, values
	_, err := tx.Exec(ctx, "UPDATE tickets SET fields=$2 WHERE conversation_id=$1", t.id, values)
	return err
}

func (t *talk) checkRequired(typ tickets.Type) error {
	wrong := map[string]string{}
	for _, field := range typ.Missing(t.ticket.fields) {
		wrong[strconv.FormatInt(field.ID, 10)] = "This field is required."
	}
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	return nil
}

func (s *Service) getTicket(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id := pathID(r)
	return s.ticketRequest(w, r, u, id, nil)
}

func chosenState(typ tickets.Type, raw *string) (*tickets.State, error) {
	if raw == nil {
		return nil, nil
	}
	id, _ := httpapi.ParseID(*raw)
	for _, option := range typ.States {
		if option.ID == id && !option.Archived {
			return &option, nil
		}
	}
	return nil, httpapi.Fail(400, "Choose a state of this type.")
}

func (s *Service) updateTicket(w http.ResponseWriter, r *http.Request, u auth.User) error {
	type request struct {
		Fields   ticketFields         `json:"ticket_attributes"`
		State    *string              `json:"ticket_state_id"`
		Company  compat.Field[string] `json:"company_id"`
		Open     *bool                `json:"open"`
		Shared   *bool                `json:"is_shared"`
		Until    compat.Field[int64]  `json:"snoozed_until"`
		Admin    any                  `json:"admin_id"`
		Assignee any                  `json:"assignee_id"`
		Quiet    bool                 `json:"skip_notifications"`
	}
	var body request
	var err error
	if desk(r) {
		input, e := httpapi.ReadKnown[struct {
			State   *string              `json:"state"`
			Fields  ticketFields         `json:"fields"`
			Company compat.Field[string] `json:"company"`
		}](w, r)
		err = e
		body.State, body.Fields, body.Company = input.State, input.Fields, input.Company
	} else {
		body, err = httpapi.ReadKnown[request](w, r)
	}
	if err != nil {
		return err
	}
	number, err := s.Auth.Acting(r.Context(), u, body.Admin)
	if err != nil {
		return err
	}
	by := teammate(number)
	var until *time.Time
	wrong := compat.Problems{}
	wrong.Time("snoozed_until", body.Until, &until)
	if err := wrong.Err(); err != nil {
		return err
	}
	id := pathID(r)
	return s.ticketRequest(w, r, u, id, func(ctx context.Context, tx pgx.Tx, t *talk) error {
		t.quiet = body.Quiet
		if body.Shared != nil && *body.Shared == t.internal {
			return httpapi.Fail(400, "Sharing cannot be changed.")
		}
		typ, err := t.ticketType(ctx, tx, t.ticket.kind)
		if err != nil {
			return err
		}
		to, err := chosenState(typ, body.State)
		if err != nil {
			return err
		}
		if err = t.company(ctx, tx, body.Company); err != nil {
			return err
		}
		if err = t.setFields(ctx, tx, by, typ, body.Fields); err != nil {
			return err
		}
		if desk(r) && body.Fields != nil {
			if err := t.checkRequired(typ); err != nil {
				return err
			}
		}
		p := part{author: by}
		if err = t.transition(ctx, tx, &p, to, body.Open, until); err != nil {
			return err
		}
		if p.kind != "" {
			if _, err = t.add(ctx, tx, p); err != nil {
				return err
			}
		}
		if body.Assignee == nil {
			return nil
		}
		target, ok := party{ID: body.Assignee}.assignee()
		if !ok {
			return httpapi.Fail(400, "Choose a teammate, team or 0.")
		}
		var person bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM users WHERE number=$1)", target).Scan(&person); err != nil {
			return err
		}
		if target == 0 {
			if err = t.toTeam(ctx, tx, 0, part{author: by}); err != nil {
				return err
			}
		}
		if person || target == 0 {
			return t.toPerson(ctx, tx, target, part{author: by})
		}
		return t.toTeam(ctx, tx, target, part{author: by})
	})
}

func (s *Service) ticketRequest(w http.ResponseWriter, r *http.Request, u auth.User, id int64, change func(context.Context, pgx.Tx, *talk) error) error {
	if err := httpapi.ReadQuery(r).Err(); err != nil {
		return err
	}
	ctx := r.Context()
	var result map[string]any
	creating := r.Pattern == "POST /tickets" || r.Pattern == "POST "+auth.Path+"/tickets"
	opts := pgx.TxOptions{}
	if change == nil {
		// All the parts and definitions must match the ticket without blocking replies.
		opts = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	}
	err := pgx.BeginTxFunc(ctx, s.DB, opts, func(tx pgx.Tx) error {
		t := &talk{}
		var err error
		if !creating {
			t, err = readTalk(ctx, tx, id, u.Access.ConversationsSQL("c", u.Number), change != nil)
			if r.Method != "POST" && (errors.Is(err, errConversation) || err == nil && t.ticket == nil) {
				return noTicket
			}
			if err != nil {
				return err
			}
		}
		t.onState = s.OnTicketState
		if change != nil {
			if err = change(ctx, tx, t); err != nil {
				return err
			}
			if desk(r) && r.Method == "POST" {
				typ, e := t.ticketType(ctx, tx, t.ticket.kind)
				if e != nil {
					return e
				}
				if err := t.checkRequired(typ); err != nil {
					return err
				}
			}
			if err = t.store(ctx, tx); err != nil {
				return err
			}
		}
		if desk(r) {
			if creating {
				result = ticketObject{"id": fmt.Sprint(t.id)}
				return nil
			}
			result, err = t.deskTicket(ctx, tx, u)
		} else {
			result, err = t.shownTicket(ctx, tx, s.Auth.Origin(r), u)
		}
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, 200, result)
	return nil
}

// Each request shares definitions across reads of the same type.
type ticketTypes map[int64]tickets.Type

func (t *talk) ticketType(ctx context.Context, tx pgx.Tx, id int64) (tickets.Type, error) {
	if typ, ok := t.types[id]; ok {
		return typ, nil
	}
	typ, err := tickets.Load(ctx, tx, id)
	if err == nil {
		if t.types == nil {
			t.types = ticketTypes{}
		}
		t.types[id] = typ
	}
	return typ, err
}

type ticketObject = map[string]any

func (t *talk) shownTicket(ctx context.Context, tx pgx.Tx, origin string, u auth.User) (ticketObject, error) {
	k := t.ticket
	typ, err := t.ticketType(ctx, tx, k.kind)
	if err != nil {
		return nil, err
	}
	var created, updated time.Time
	var number, channel string
	err = tx.QueryRow(ctx, `SELECT k.number::text,coalesce(nullif(k.channel,''),CASE WHEN c.mailbox_id IS NULL THEN 'messenger' ELSE 'email' END),
 k.created_at,greatest(k.changed_at,c.updated_at) FROM tickets k JOIN conversations c ON c.id=k.conversation_id WHERE c.id=$1`, t.id).
		Scan(&number, &channel, &created, &updated)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.external_id FROM conversation_contacts l JOIN contacts c ON c.id=l.contact_id WHERE l.conversation_id=$1 ORDER BY l.added_at,c.seq`, t.id)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contactReference, error) {
		p := contactReference{Type: "contact"}
		err := row.Scan(&p.ID, &p.ExternalID)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	parts, err := viewer{db: tx, origin: origin}.ticketParts(ctx, t.id, typ)
	if err != nil {
		return nil, err
	}
	links, err := visibleLinks(ctx, tx, u, t.id, false)
	if err != nil {
		return nil, err
	}
	result := ticketObject{"type": "ticket", "id": fmt.Sprint(t.id), "ticket_id": number, "category": typ.Category, "channel": channel,
		"ticket_type": typ.ShownType(), "ticket_state": k.state.Shown(), "ticket_attributes": typ.Shown(k.fields),
		"open": t.state == "open", "created_at": created.Unix(), "updated_at": updated.Unix(), "is_shared": !t.internal,
		"contacts": ticketObject{"type": "contact.list", "contacts": people}, "ticket_parts": parts,
		"linked_objects": ticketObject{"type": "list", "data": links, "total_count": len(links), "has_more": false}}
	if t.internal {
		result["channel"] = nil
	}
	if t.assignee != nil {
		result["admin_assignee_id"] = fmt.Sprint(*t.assignee)
	}
	if t.team != nil {
		result["team_assignee_id"] = fmt.Sprint(*t.team)
	}
	if t.snoozedUntil != nil {
		result["snoozed_until"] = t.snoozedUntil.Unix()
	}
	return result, nil
}

func ticketPart(p shownPart) ticketObject {
	if p.Author.Type == "lead" {
		p.Author.Type = "user"
	}
	who := ticketObject{"type": p.Author.Type, "id": p.Author.ID, "name": p.Author.Name}
	if p.Author.Email != nil {
		who["email"] = *p.Author.Email
	}
	return ticketObject{"type": "ticket_part", "id": p.ID, "part_type": p.PartType, "author": who, "body": p.Body, "redacted": p.Redacted,
		"created_at": p.CreatedAt, "updated_at": p.UpdatedAt, "attachments": p.Attachments}
}

func (v viewer) ticketParts(ctx context.Context, id int64, typ tickets.Type) (ticketObject, error) {
	parts, total, err := v.parts(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	out := []ticketObject{}
	byID := map[string]ticketObject{}
	for _, p := range parts {
		row := ticketPart(p)
		row["assigned_to"] = p.AssignedTo
		if p.PartType == "ticket_state" || p.PartType == "ticket_field" {
			partID, _ := httpapi.ParseID(p.ID)
			ids = append(ids, partID)
			byID[p.ID] = row
		}
		out = append(out, row)
	}
	rows, err := v.db.Query(ctx, `SELECT p.id::text,s.category,b.category,f.id::text,f.name,p.ticket_value #>> '{}',p.redacted
 FROM conversation_parts p LEFT JOIN ticket_states s ON s.id=p.ticket_state LEFT JOIN ticket_states b ON b.id=p.ticket_state_before
 LEFT JOIN ticket_fields f ON f.id=p.ticket_field WHERE p.id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	// History keeps the item id even after the type stops offering it.
	labels := map[string]map[string]string{}
	for _, f := range typ.Fields {
		if f.Kind != "list" {
			continue
		}
		items := map[string]string{}
		for _, item := range f.Items {
			items[item.ID] = item.Text
		}
		labels[fmt.Sprint(f.ID)] = items
	}
	var key string
	var state, before, field, name, value *string
	var redacted bool
	_, err = pgx.ForEachRow(rows, []any{&key, &state, &before, &field, &name, &value, &redacted}, func() error {
		row := byID[key]
		if row == nil {
			return nil
		}
		if state != nil {
			row["part_type"] = "ticket_state_updated_by_admin"
			row["ticket_state"] = *state
			if before != nil {
				row["previous_ticket_state"] = *before
			}
		}
		if field != nil {
			row["part_type"] = "ticket_attribute_updated_by_admin"
			if !redacted {
				label := text(value)
				if item, ok := labels[*field][label]; ok {
					label = item
				}
				row["updated_attribute_data"] = ticketObject{
					"attribute": ticketObject{"type": "attribute", "id": field, "label": name},
					"value":     ticketObject{"type": "value", "id": value, "label": label},
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ticketObject{"type": "ticket_part.list", "total_count": total, "ticket_parts": out}, nil
}
