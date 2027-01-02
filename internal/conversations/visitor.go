package conversations

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

func (s *Service) VisitorRoutes(mux *http.ServeMux, visitors *widgetauth.Service) {
	mux.HandleFunc("OPTIONS /widget/away", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/visitor/email", visitors.Preflight())
	mux.HandleFunc("GET /widget/away", httpapi.Handle(s.away))
	mux.HandleFunc("POST /widget/visitor/email", visitors.Require(s.setAddress))
	mux.HandleFunc("OPTIONS /widget/unread", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/chats", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/chats/{id}", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/chats/{id}/messages", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/chats/{id}/seen", visitors.Preflight())
	mux.HandleFunc("OPTIONS /widget/files/{id}", visitors.Preflight())
	mux.HandleFunc("GET /widget/unread", visitors.Peek(s.unread))
	mux.HandleFunc("GET /widget/chats", visitors.Require(s.chats))
	mux.HandleFunc("GET /widget/chats/{id}", visitors.Require(s.chat))
	mux.HandleFunc("GET /widget/files/{id}", visitors.Require(s.visitorFile))
	mux.HandleFunc("POST /widget/chats", visitors.Require(s.send))
	mux.HandleFunc("POST /widget/chats/{id}/messages", visitors.Require(s.send))
	mux.HandleFunc("POST /widget/chats/{id}/seen", visitors.Require(s.seen))
}

var noChat = httpapi.Fail(http.StatusNotFound, "There is no such chat.")

// Part ids give the order even when the sender supplied a date.
const unseen = `((p.kind='ticket_state' AND p.author_type='admin')
	OR (p.kind<>'ticket_state' AND p.author_type IN ('admin','bot') AND NOT p.by_email)) AND NOT p.redacted AND p.id>coalesce(cc.seen_part,0)`

var participant = ` FROM conversations c JOIN conversation_contacts cc
	ON cc.conversation_id=c.id AND cc.contact_id=$1 WHERE ` + widgetauth.Conversations("c", 1)

func (s *Service) unread(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if err := s.Auth.LimitRead(w, r, "read", v.Key(), 600, 6000); err != nil {
		return err
	}
	var chats, unread bool
	err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1`+participant+`),
		EXISTS(SELECT 1`+participant+` AND EXISTS(
			SELECT FROM visitor_parts p WHERE p.conversation_id=c.id AND `+unseen+`))`, v.Contact).Scan(&chats, &unread)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]bool{"chats": chats, "unread": unread})
	return nil
}

// State lines participate in paging, but only stand in for a missing message in the list.
var chatSummary = `SELECT c.id, c.team, c.assignee, c.state='closed' AS closed,
	(SELECT min(p.id) FROM visitor_parts p WHERE p.conversation_id=c.id AND ` + unseen + `) AS unread,
	(SELECT min(id) FROM visitor_parts WHERE conversation_id=c.id) AS oldest,
	(SELECT max(id) FROM visitor_parts WHERE conversation_id=c.id) AS newest,
	(SELECT coalesce(max(id) FILTER (WHERE kind <> 'ticket_state'), max(id)) FROM visitor_parts WHERE conversation_id=c.id) AS preview` + participant

const chatFields = `SELECT a.id::text,a.team,a.assignee,a.closed,a.unread,a.oldest,a.newest,a.preview,p.created_at,
	CASE WHEN p.redacted THEN '' ELSE left(coalesce(p.body_text,''),120) END,
	y.name,s.category,s.customer_name,p.kind='ticket_state',(SELECT languages[1] FROM widget_settings)
	FROM available a JOIN visitor_parts p ON p.id=a.preview
	LEFT JOIN tickets k ON k.conversation_id=a.id LEFT JOIN ticket_types y ON y.id=k.type
	LEFT JOIN ticket_states s ON s.id=k.state`

type summary struct {
	team, assignee          *int64
	chat                    api.WidgetChat
	unread                  *int64
	oldest, newest, preview int64
}

func readSummary(row pgx.Row) (summary, error) {
	var a summary
	var at time.Time
	var typ, category, name *string
	var stateOnly bool
	var language string
	err := row.Scan(&a.chat.Id, &a.team, &a.assignee, &a.chat.Closed, &a.unread, &a.oldest,
		&a.newest, &a.preview, &at, &a.chat.Preview, &typ, &category, &name, &stateOnly, &language)
	if typ != nil && category != nil {
		a.chat.Ticket = &api.WidgetTicket{Name: *typ, State: api.WidgetState{Category: api.WidgetStateCategory(*category), Name: name}}
		if stateOnly {
			a.chat.Preview = mail.TicketState(language, *category, name)
		}
	}
	a.chat.At = at.Unix()
	a.chat.Unread = a.unread != nil
	if errors.Is(err, pgx.ErrNoRows) {
		return a, noChat
	}
	return a, err
}

func getChat(ctx context.Context, db querier, contact string, id int64) (summary, error) {
	return readSummary(db.QueryRow(ctx, `WITH available AS (`+chatSummary+` AND c.id=$2) `+chatFields, contact, id))
}

func (s *Service) chats(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if err := s.Auth.LimitRead(w, r, "read", v.Key(), 600, 6000); err != nil {
		return err
	}
	var before int64
	q := httpapi.ReadQuery(r)
	raw := q.Text("before")
	if err := q.Err(); err != nil {
		return err
	}
	if raw != "" {
		id, ok := httpapi.ParseID(raw)
		if !ok {
			return noChat
		}
		a, err := getChat(r.Context(), s.DB, v.Contact, id)
		if err != nil {
			return err
		}
		before = a.preview
	}
	rows, err := s.DB.Query(r.Context(), `WITH available AS (`+chatSummary+`) `+chatFields+`
		WHERE $2::bigint=0 OR a.preview<$2 ORDER BY a.preview DESC LIMIT 21`, v.Contact, before)
	if err != nil {
		return err
	}
	chats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.WidgetChat, error) {
		a, err := readSummary(row)
		return a.chat, err
	})
	if err != nil {
		return err
	}
	address, err := s.address(r.Context(), v)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"address": address, "chats": chats[:min(20, len(chats))], "more": len(chats) > 20})
	return nil
}

func (s *Service) chat(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if err := s.Auth.LimitRead(w, r, "read", v.Key(), 600, 6000); err != nil {
		return err
	}
	ctx := r.Context()
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return noChat
	}
	a, err := getChat(ctx, s.DB, v.Contact, id)
	if err != nil {
		return err
	}
	page := api.WidgetPage{Chat: a.chat}
	page.Away, err = s.availability(ctx, a.team, a.assignee)
	if err != nil {
		return err
	}
	if a.unread != nil {
		page.FirstUnread = new(strconv.FormatInt(*a.unread, 10))
	}
	q := httpapi.ReadQuery(r)
	var mode string
	var cursor int64
	for _, key := range []string{"before", "after", "from"} {
		if !q.Has(key) {
			continue
		}
		if mode != "" {
			return httpapi.Fail(400, "Choose one cursor.")
		}
		mode = key
		cursor, ok = httpapi.ParseID(q.Text(key))
		if !ok {
			return noChat
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	if mode != "" {
		var exists bool
		err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+participant+` AND c.id=$2 AND EXISTS(
			SELECT FROM visitor_parts WHERE conversation_id=c.id AND id=$3))`, v.Contact, id, cursor).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return noChat
		}
	}
	condition, limit, reverse := "p.id <= $3", 50, true
	switch mode {
	case "after":
		condition, reverse = "p.id > $3", false
	case "before":
		condition = "p.id < $3"
	case "from":
		condition, limit, reverse = "p.id >= $3", 200, false
	default:
		cursor = a.newest
		if a.unread != nil {
			cursor = *a.unread
			reverse = false
			condition = `p.id >= (SELECT min(id) FROM (SELECT id FROM visitor_parts
				WHERE conversation_id=$2 AND id<=$3 ORDER BY id DESC LIMIT 11) prior)`
		}
	}
	page.Messages, err = visitorMessages(ctx, s.DB, v.Contact, id, condition, cursor, limit, reverse)
	if err != nil {
		return err
	}
	if n := len(page.Messages); n > 0 {
		page.Older = page.Messages[0].Id != strconv.FormatInt(a.oldest, 10)
		page.Newer = page.Messages[n-1].Id != strconv.FormatInt(a.newest, 10)
	} else {
		page.Older, page.Newer = mode == "after", mode == "before"
	}
	httpapi.JSON(w, http.StatusOK, page)
	return nil
}

func visitorMessages(ctx context.Context, db querier, contact string, id int64, condition string, cursor int64, limit int, reverse bool) ([]api.WidgetMessage, error) {
	order := " ASC"
	if reverse {
		order = " DESC"
	}
	rows, err := db.Query(ctx, `SELECT p.id::text,p.created_at,p.author_type,p.contact_id,p.admin_name,p.by_email,p.redacted,
		p.body,p.body_text,p.options,p.choice,m.sent_id,p.state_category,p.customer_name,
		coalesce((SELECT jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'type',f.content_type,
			'size',octet_length(f.data),'width',f.width,'height',f.height) ORDER BY f.position)
			FROM visitor_files f WHERE f.part_id=p.id),'[]')
		FROM visitor_parts p JOIN conversations c ON c.id=p.conversation_id
		LEFT JOIN widget_messages m ON m.part_id=p.id AND m.contact_id=$1
		WHERE `+widgetauth.Conversations("c", 1)+` AND c.id=$2 AND `+condition+` ORDER BY p.id`+order+` LIMIT $4`, contact, id, cursor, limit)
	if err != nil {
		return nil, err
	}
	messages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.WidgetMessage, error) {
		var m api.WidgetMessage
		var at time.Time
		var author string
		var who, name, category, customer *string
		var email, removed bool
		var options []option
		err := row.Scan(&m.Id, &at, &author, &who, &name, &email, &removed, &m.Html, &m.Text,
			&options, &m.Choice, &m.SentId, &category, &customer, &m.Files)
		if err != nil {
			return m, err
		}
		m.At = at.Unix()
		m.From = "other"
		if author == "admin" || author == "bot" {
			m.From = "team"
		} else if who != nil && *who == contact {
			m.From = "me"
		}
		if m.From != "me" {
			m.SentId = nil
		}
		switch {
		case category != nil:
			m.Kind = "state"
			m.State = &api.WidgetState{Category: api.WidgetStateCategory(*category), Name: customer}
		case email:
			m.Kind = "email"
		case removed:
			m.Kind = "removed"
			m.Html, m.Text, m.Choice = nil, nil, nil
		default:
			m.Kind = "text"
			if author == "admin" {
				m.Name = name
			}
			if len(options) > 0 {
				choices := make([]api.WidgetOption, len(options))
				for i, o := range options {
					choices[i] = api.WidgetOption{Id: o.UUID, Text: o.Text}
				}
				m.Options = &choices
			}
		}
		return m, nil
	})
	if reverse {
		slices.Reverse(messages)
	}
	return messages, err
}

func (s *Service) visitorFile(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if err := s.Auth.LimitRead(w, r, "file", v.Key(), 200, 2000); err != nil {
		return err
	}
	var name, kind string
	var data []byte
	err := s.DB.QueryRow(r.Context(), `SELECT f.name,f.content_type,f.data FROM visitor_files f
		JOIN visitor_parts p ON p.id=f.part_id JOIN conversations c ON c.id=p.conversation_id
		WHERE `+widgetauth.Conversations("c", 1)+` AND f.id=$2`, v.Contact, r.PathValue("id")).Scan(&name, &kind, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return noChat
	}
	if err != nil {
		return err
	}
	how := "inline"
	if !files.Picture(kind) {
		how, kind = "attachment", "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": name}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
	return nil
}
