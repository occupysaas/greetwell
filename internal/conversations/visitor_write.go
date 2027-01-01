package conversations

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/richtext"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

var (
	sentID     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	noContact  = httpapi.Fail(409, "no_contact")
	badMessage = httpapi.Fail(400, "Invalid message.")
)

func visitorPart(body api.WidgetReply) (part, error) {
	p := part{kind: "comment", public: true}
	if !sentID.MatchString(body.SentId) {
		return p, badMessage
	}
	if body.Text != nil {
		if utf8.RuneCountInString(*body.Text) > 10000 {
			return p, badMessage
		}
		if html := richtext.FromText(*body.Text); html != "" {
			p.body, p.text = &html, body.Text
		}
	}
	if body.Files != nil {
		if len(*body.Files) > files.Most {
			return p, badMessage
		}
		total := 0
		var rejected []string
		for i, upload := range *body.Files {
			data, err := base64.StdEncoding.DecodeString(upload.Data)
			total += len(data)
			if err != nil || total > files.LargestTogether {
				return p, badMessage
			}
			f, err := files.New(upload.Name, upload.Type, data)
			if err != nil {
				return p, badMessage
			}
			if files.Program(upload.Name, data) {
				rejected = append(rejected, strconv.Itoa(i))
			}
			p.files = append(p.files, f)
		}
		if len(rejected) != 0 {
			return p, &httpapi.Error{Status: 400, Message: "program", Fields: map[string]string{"files": strings.Join(rejected, ",")}}
		}
	}
	if body.Choice != nil {
		if *body.Choice == "" || p.body != nil || len(p.files) > 0 {
			return p, badMessage
		}
		p.kind, p.choice = "quick_reply", body.Choice
	} else if p.body == nil && len(p.files) == 0 {
		return p, badMessage
	}
	return p, nil
}

// As in a merge, lock the conversation first. The contact lock serializes
// retries across chats, including two simultaneous first messages.
func lockVisitor(ctx context.Context, tx pgx.Tx, v widgetauth.Visitor, id int64) (writer, error) {
	var from writer
	if id != 0 {
		var locked int64
		err := tx.QueryRow(ctx, `SELECT c.id FROM conversations c WHERE `+widgetauth.Conversations("c", 1)+` AND c.id=$2 FOR UPDATE`, v.Contact, id).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return from, noChat
		}
		if err != nil {
			return from, err
		}
	}
	err := tx.QueryRow(ctx, `SELECT id,role,blocked FROM contacts WHERE id=$1 FOR UPDATE`, v.Contact).Scan(&from.id, &from.role, &from.blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return from, widgetauth.ErrUnknown
	}
	if err != nil {
		return from, err
	}
	if v.User != (from.role == "user") {
		return from, widgetauth.ErrUnknown
	}
	if from.blocked {
		return from, httpapi.Fail(403, "blocked")
	}
	if id != 0 {
		var allowed bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+participant+` AND c.id=$2)`, v.Contact, id).Scan(&allowed)
		if err != nil {
			return from, err
		}
		if !allowed {
			return from, noChat
		}
	}
	return from, nil
}

func (s *Service) send(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if v.Contact == "" {
		return noContact
	}
	var id int64
	if raw := r.PathValue("id"); raw != "" {
		var ok bool
		id, ok = httpapi.ParseID(raw)
		if !ok {
			return noChat
		}
	}
	body, err := httpapi.ReadKnownUpTo[api.WidgetReply](w, r, largestReply)
	if err != nil {
		if e, ok := err.(*httpapi.Error); ok && e.Status == 413 {
			return badMessage
		}
		return err
	}
	p, err := visitorPart(body)
	if err != nil {
		return err
	}
	if id == 0 && p.choice != nil {
		return badMessage
	}
	ctx := r.Context()
	network, err := s.Auth.NetworkHash(ctx, r)
	if err != nil {
		return err
	}
	var bytes int64
	for _, f := range p.files {
		bytes += int64(len(f.Data))
	}
	var out api.WidgetSent
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		from, err := lockVisitor(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if !v.User {
			stopped, err := widgetauth.Stopped(ctx, tx, network, v.Contact)
			if err != nil {
				return err
			}
			if stopped {
				return httpapi.Fail(403, "blocked")
			}
		}
		p.author = from.author()
		var chat, message int64
		var source bool
		// Removing a participant hides the message but doesn't free its sentId.
		err = tx.QueryRow(ctx, `SELECT coalesce(p.conversation_id,0), m.part_id, coalesce(p.kind='source',false)
			FROM widget_messages m LEFT JOIN (
				SELECT p.id,p.conversation_id,p.kind FROM visitor_parts p JOIN conversations c ON c.id=p.conversation_id
				WHERE `+widgetauth.Conversations("c", 1)+`
			) p ON p.id=m.part_id WHERE m.contact_id=$1 AND m.sent_id=$2`, v.Contact, body.SentId).Scan(&chat, &message, &source)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := s.Auth.LimitMessage(ctx, w, tx, network, v.Key(), v.User, len(p.files), bytes); err != nil {
				return err
			}
			if !v.User {
				if err := rememberNetwork(ctx, tx, v.Contact, network); err != nil {
					return err
				}
			}
			chat = id
			if id == 0 {
				chat, message, err = start(ctx, tx, from, p, "open", "")
				if err == nil {
					// The part and membership triggers ran before the widget flag was set.
					_, err = tx.Exec(ctx, `UPDATE conversations SET from_widget=true, widget_anonymous=$3 WHERE id=$1
						RETURNING pg_notify('greetwell', 'visitor:' || $2::text)`, chat, v.Contact, !v.User)
				}
			} else {
				message, err = appendVisitor(ctx, tx, id, p)
			}
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO widget_messages(contact_id,sent_id,part_id) VALUES ($1,$2,$3)", v.Contact, body.SentId, message)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		case (id == 0 && !source) || (id != 0 && chat != id):
			return httpapi.Fail(409, "id_used")
		}
		a, err := getChat(ctx, tx, v.Contact, chat)
		if err != nil {
			return err
		}
		messages, err := visitorMessages(ctx, tx, v.Contact, chat, "p.id=$3", message, 1, false)
		if err != nil {
			return err
		}
		if len(messages) != 1 {
			return noChat
		}
		out = api.WidgetSent{Chat: a.chat, Message: messages[0]}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, out)
	return nil
}

// Membership and the conversation lock are held by lockVisitor.
func appendVisitor(ctx context.Context, tx pgx.Tx, id int64, p part) (int64, error) {
	t, err := open(ctx, tx, id, "true")
	if err != nil {
		return 0, err
	}
	if p.choice != nil {
		var chosen string
		// Filter by the option only after finding the newest visible offer.
		err = tx.QueryRow(ctx, `SELECT o->>'text' FROM (
			SELECT p.options FROM visitor_parts p
			JOIN conversations c ON c.id=p.conversation_id WHERE `+widgetauth.Conversations("c", 1)+`
			AND c.id=$2 AND p.options IS NOT NULL AND NOT p.redacted ORDER BY p.id DESC LIMIT 1) last_offer,
			jsonb_array_elements(last_offer.options) o WHERE o->>'uuid'=$3`, *p.contact, id, *p.choice).Scan(&chosen)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, badMessage
		}
		if err != nil {
			return 0, err
		}
		p.body, p.text = new(richtext.FromText(chosen)), &chosen
	}
	if t.state != "open" {
		t.become("open", nil)
		p.kind = "open"
	}
	t.read = false
	if t.waitingSince == nil {
		t.waitingSince = new(time.Now())
	}
	message, err := t.add(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	if err := t.heardFrom(ctx, tx); err != nil {
		return 0, err
	}
	if p.kind == "open" {
		if err := t.reopened(ctx, tx); err != nil {
			return 0, err
		}
	}
	if err := t.handOver(ctx, tx); err != nil {
		return 0, err
	}
	return message, t.store(ctx, tx)
}

func (s *Service) seen(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	if v.Contact == "" {
		return noContact
	}
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return noChat
	}
	body, err := httpapi.ReadKnown[api.SeenWidgetChatJSONBody](w, r)
	if err != nil {
		return err
	}
	message, ok := httpapi.ParseID(body.Message)
	if !ok {
		return noChat
	}
	if err := s.Auth.LimitFor(w, r, "visitor-seen", v.Key(), 300); err != nil {
		return err
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := lockVisitor(ctx, tx, v, id); err != nil {
			return err
		}
		var previous *int64
		err := tx.QueryRow(ctx, `SELECT cc.seen_part`+participant+` AND c.id=$2 AND EXISTS(
			SELECT FROM visitor_parts WHERE conversation_id=c.id AND id=$3)`, v.Contact, id, message).Scan(&previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return noChat
		}
		if err != nil || (previous != nil && *previous >= message) {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE conversation_contacts SET seen_part=$3,seen_at=now()
			WHERE contact_id=$1 AND conversation_id=$2`, v.Contact, id, message)
		if err != nil || s.OnSeen == nil {
			return err
		}
		return s.OnSeen(ctx, tx, id, v.Contact, message)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Typing sends only the chat id and the state to open inboxes.
func (s *Service) Typing(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok || v.Contact == "" {
		return noChat
	}
	body, err := httpapi.ReadKnown[struct {
		Typing *bool `json:"typing"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Typing == nil {
		return httpapi.Fail(400, "A typing state is required.")
	}
	var allowed bool
	err = s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1`+participant+` AND c.id=$2)`, v.Contact, id).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return noChat
	}
	if err := s.Auth.LimitFor(w, r, "visitor-typing", v.Key(), 300); err != nil {
		return err
	}
	state := ":0"
	if *body.Typing {
		state = ":1"
	}
	if _, err := s.DB.Exec(r.Context(), "SELECT pg_notify('greetwell',$1)", "typing:"+r.PathValue("id")+state); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Keep an open dialog valid only for an uninterrupted stay on the same network.
func rememberNetwork(ctx context.Context, tx pgx.Tx, contact string, network []byte) error {
	if len(network) == 0 {
		_, err := tx.Exec(ctx, "DELETE FROM visitor_networks WHERE contact_id=$1", contact)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO visitor_networks AS v(contact_id,network,mark) VALUES($1,$2,$3)
		ON CONFLICT(contact_id) DO UPDATE SET network=excluded.network, at=now(),
		mark=CASE WHEN v.network=excluded.network AND v.at>now()-interval '24 hours' THEN v.mark ELSE excluded.mark END`, contact, network, rand.Text())
	return err
}
