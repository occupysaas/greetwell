package conversations

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/richtext"
	"github.com/occupysaas/greetwell/internal/teams"
)

const (
	longestBody = 100_000
	mostOptions = 10
	// largestReply has room for files in base64, which makes them a third larger.
	largestReply = files.LargestTogether/3*4 + 1<<20
)

// content is what someone writes.
type content struct {
	Body            compat.Field[string] `json:"body"`
	CreatedAt       compat.Field[int64]  `json:"created_at"`
	AttachmentURLs  []string             `json:"attachment_urls"`
	AttachmentFiles []attachedFile       `json:"attachment_files"`
}

type attachedFile struct {
	ContentType string `json:"content_type"`
	Data        string `json:"data"` // in base64
	Name        string `json:"name"`
}

// read checks and cleans what was written, and fetches pictures.
func (s *Service) read(ctx context.Context, c content, wrong compat.Problems) (part, error) {
	var p part
	if c.Body.Value != nil {
		if utf8.RuneCountInString(*c.Body.Value) > longestBody {
			wrong["body"] = fmt.Sprintf("It can have at most %d characters.", longestBody)
		} else if body := richtext.Clean(*c.Body.Value); body != "" {
			text := richtext.Text(body)
			p.body, p.text = &body, &text
		}
	}
	if wrong.Time("created_at", c.CreatedAt, &p.at); p.at != nil && p.at.After(time.Now().Add(time.Minute)) {
		wrong["created_at"] = "It is in the future."
	}
	if len(c.AttachmentURLs) > files.Most {
		wrong["attachment_urls"] = fmt.Sprintf("There can be at most %d.", files.Most)
	}
	if len(c.AttachmentFiles)+len(c.AttachmentURLs) > files.Most {
		wrong["attachment_files"] = fmt.Sprintf("There can be at most %d.", files.Most)
	}
	if err := wrong.Err(); err != nil {
		return p, err
	}
	total := 0
	for _, f := range c.AttachmentFiles {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			wrong["attachment_files"] = "The data must be base64."
			break
		}
		file, err := files.New(f.Name, f.ContentType, data)
		if err != nil {
			wrong["attachment_files"] = err.Error()
			break
		}
		p.files = append(p.files, file)
	}
	if err := wrong.Err(); err != nil {
		return p, err
	}
	pictures, err := s.Pictures.Pictures(ctx, c.AttachmentURLs)
	if err != nil {
		wrong["attachment_urls"] = err.Error()
	}
	p.files = append(p.files, pictures...)
	for _, f := range p.files {
		total += len(f.Data)
	}
	if total > files.LargestTogether {
		wrong["attachment_files"] = fmt.Sprintf("Together they can have at most %d MB.", files.LargestTogether>>20)
	}
	return p, wrong.Err()
}

// identity names a contact in one of three ways.
type identity struct {
	ID         string `json:"intercom_user_id"`
	ExternalID string `json:"user_id"`
	Email      string `json:"email"`
}

func (i identity) empty() bool { return i == identity{} }

// writer is a contact who writes.
type writer struct {
	id, role string
	blocked  bool
}

func (c writer) author() author { return author{kind: c.role, contact: &c.id} }

// find returns the contact. With in, it must be in that conversation. Leads can share an
// address: then the one in the conversation counts, or else a user before a lead.
func (i identity) find(ctx context.Context, tx pgx.Tx, in int64) (writer, error) {
	var c writer
	// The lock keeps the contact from being deleted meanwhile.
	err := tx.QueryRow(ctx, `SELECT c.id, c.role, c.blocked FROM contacts c
		WHERE CASE WHEN $1 <> '' THEN c.id = $1 WHEN $2 <> '' THEN c.external_id = $2 ELSE NOT c.email_typed AND c.email = lower($3) END
			AND ($4 = 0 OR EXISTS (SELECT FROM conversation_contacts l WHERE l.conversation_id = $4 AND l.contact_id = c.id))
		ORDER BY c.role = 'user' DESC, c.seq DESC LIMIT 1 FOR KEY SHARE`, i.ID, i.ExternalID, i.Email, in).Scan(&c.id, &c.role, &c.blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errContact
	}
	return c, err
}

func (c writer) mayWrite() error {
	if c.blocked {
		return httpapi.Fail(http.StatusForbidden, "This contact is blocked.")
	}
	return nil
}

// start makes a conversation with a contact and returns the ids of it and of the message.
func start(ctx context.Context, tx pgx.Tx, with writer, p part, state, subject string) (id, message int64, err error) {
	delivered := "admin_initiated"
	if p.contact != nil {
		delivered = "customer_initiated"
	}
	at := time.Now()
	if p.at != nil {
		at = *p.at
	}
	var waiting *time.Time
	if p.contact != nil {
		waiting = &at
	}
	if err = tx.QueryRow(ctx, "INSERT INTO conversations (subject, delivered_as, state, waiting_since, read, created_at, active_at) VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id",
		subject, delivered, state, waiting, p.contact == nil, at).Scan(&id); err != nil {
		return
	}
	if _, err = tx.Exec(ctx, "INSERT INTO conversation_contacts (conversation_id, contact_id) VALUES ($1, $2)", id, with.id); err != nil {
		return
	}
	p.kind, p.public, p.at = "source", true, &at
	t := &talk{id: id, state: state, waitingSince: waiting}
	if message, err = t.add(ctx, tx, p); err != nil {
		return
	}
	if err = t.follow(ctx, tx); err != nil {
		return
	}
	if t.due != nil {
		if _, err = tx.Exec(ctx, "UPDATE conversations SET due_at = $2 WHERE id = $1", id, t.due); err != nil {
			return
		}
	}
	err = t.tell(ctx, tx)
	return
}

// fromContact starts a conversation in the name of a contact.
func (s *Service) fromContact(w http.ResponseWriter, r *http.Request, c content, contactID, subject string) error {
	wrong := compat.Problems{}
	p, err := s.read(r.Context(), c, wrong)
	if err != nil {
		return err
	}
	if p.body == nil && p.files == nil {
		return httpapi.Invalid(map[string]string{"body": "It is missing."})
	}
	return s.begin(w, r, p, contactID, subject, "user_message", "open")
}

// begin starts a conversation and answers with the message. Without an author in p, it
// is from the contact.
func (s *Service) begin(w http.ResponseWriter, r *http.Request, p part, contactID, subject, kind, state string) error {
	ctx := r.Context()
	var id, message int64
	var at time.Time
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		with, err := identity{ID: contactID}.find(ctx, tx, 0)
		if err != nil {
			return err
		}
		if p.author.kind == "" {
			if err := with.mayWrite(); err != nil {
				return err
			}
			p.author = with.author()
		}
		if id, message, err = start(ctx, tx, with, p, state, subject); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT created_at FROM conversation_parts WHERE id = $1", message).Scan(&at)
	})
	if err != nil {
		return err
	}
	body := ""
	if p.body != nil {
		body = *p.body
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": kind, "id": strconv.FormatInt(message, 10), "created_at": at.Unix(), "body": body,
		"message_type": "inapp", "conversation_id": strconv.FormatInt(id, 10)})
	return nil
}

type party struct {
	Type string `json:"type"`
	ID   any    `json:"id"`
}

// text returns the id of a teammate or contact as text. The examples have both forms.
func (p party) text() string {
	switch id := p.ID.(type) {
	case string:
		return id
	case float64:
		return strconv.FormatFloat(id, 'f', -1, 64)
	}
	return ""
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		content
		From    party                `json:"from"`
		Subject compat.Field[string] `json:"subject"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	switch body.From.Type {
	case "user", "lead", "contact":
	default:
		wrong["from"] = "Its type must be one of: user, lead, contact."
	}
	if body.AttachmentFiles != nil {
		wrong["attachment_files"] = "This field isn't supported here."
	}
	var subject *string
	wrong.Text("subject", body.Subject, compat.ShortText, &subject)
	if err := wrong.Err(); err != nil {
		return err
	}
	return s.fromContact(w, r, body.content, body.From.text(), text(subject))
}

func text(t *string) string {
	if t == nil {
		return ""
	}
	return *t
}

// message writes to a contact first.
func (s *Service) message(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		MessageType string               `json:"message_type"`
		Subject     compat.Field[string] `json:"subject"`
		Body        compat.Field[string] `json:"body"`
		Template    string               `json:"template"`
		From        *party               `json:"from"`
		To          *party               `json:"to"`
		CC          any                  `json:"cc"`
		BCC         any                  `json:"bcc"`
		CreatedAt   compat.Field[int64]  `json:"created_at"`
		Open        bool                 `json:"create_conversation_without_contact_reply"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	var subject *string
	wrong.Text("subject", body.Subject, compat.ShortText, &subject)
	c := content{Body: body.Body, CreatedAt: body.CreatedAt}
	if body.From != nil && body.From.Type != "admin" {
		if body.From.Type != "user" && body.From.Type != "lead" && body.From.Type != "contact" {
			wrong["from"] = "Its type must be admin."
		}
		if err := wrong.Err(); err != nil {
			return err
		}
		return s.fromContact(w, r, c, body.From.text(), text(subject))
	}
	switch body.MessageType {
	case "in_app", "inapp":
	case "email":
		wrong["message_type"] = "Email isn't supported yet."
	default:
		wrong["message_type"] = "It must be in_app."
	}
	if body.To == nil {
		wrong["to"] = "It is missing."
	}
	if body.CC != nil {
		wrong["cc"] = "This is only for email."
	}
	if body.BCC != nil {
		wrong["bcc"] = "This is only for email."
	}
	p, err := s.read(r.Context(), c, wrong)
	if err != nil {
		return err
	}
	if p.body == nil {
		return httpapi.Invalid(map[string]string{"body": "It is missing."})
	}
	number := u.Number
	if body.From != nil {
		if number, err = s.Auth.Acting(r.Context(), u, body.From.ID); err != nil {
			return err
		}
	}
	p.author = teammate(number)
	// It is in nobody's way until the contact answers.
	state := "closed"
	if body.Open {
		state = "open"
	}
	return s.begin(w, r, p, body.To.text(), text(subject), "admin_message", state)
}

// change locks a conversation that u sees, runs do, and answers with the conversation after it.
func (s *Service) change(w http.ResponseWriter, r *http.Request, u auth.User, id int64, do func(context.Context, pgx.Tx, *talk) error) error {
	return s.changePart(w, r, u, id, nil, do)
}

type writtenReply struct {
	cross *part
	id    int64
	kind  string
}

func (s *Service) changePart(w http.ResponseWriter, r *http.Request, u auth.User, id int64, reply *writtenReply, do func(context.Context, pgx.Tx, *talk) error) error {
	q := httpapi.ReadQuery(r)
	v := s.readDisplay(r, q)
	if err := q.Err(); err != nil {
		return err
	}
	ctx := r.Context()
	var c any
	ticketReply := r.PathValue("ticket_id") != ""
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var copies []int64
		var err error
		if reply != nil && reply.cross != nil {
			copies, err = lockCopies(ctx, tx, u, id)
			if err != nil {
				return err
			}
		}
		t, err := open(ctx, tx, id, u.Access.ConversationsSQL("c", u.Number))
		if ticketReply && (errors.Is(err, errConversation) || err == nil && t.ticket == nil) {
			return noTicket
		}
		if err != nil {
			return err
		}
		if reply != nil && reply.cross != nil {
			if err = copyNote(ctx, tx, u, t, copies, *reply.cross); err != nil {
				return err
			}
		}
		if err := do(ctx, tx, t); err != nil {
			return err
		}
		if err := t.store(ctx, tx); err != nil {
			return err
		}
		v.db = tx
		if ticketReply {
			rows, err := tx.Query(ctx, "SELECT "+partColumns+" WHERE p.id=$1", reply.id, v.plain)
			if err != nil {
				return err
			}
			parts, err := pgx.CollectRows(rows, scanPart)
			if err != nil {
				return err
			}
			if len(parts) == 0 {
				return httpapi.Fail(400, "Send a ticket reply.")
			}
			if err = v.attach(ctx, parts); err != nil {
				return err
			}
			// A customer reply can also reopen the conversation.
			parts[0].PartType = reply.kind
			c = ticketPart(parts[0])
			return nil
		}
		c, err = v.conversation(ctx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, c)
	return nil
}

func pathID(r *http.Request) int64 {
	id, _ := httpapi.ParseID(cmp.Or(r.PathValue("conversation_id"), r.PathValue("ticket_id"), r.PathValue("id"))) // 0 is no conversation
	return id
}

func (s *Service) addAnswer(ctx context.Context, tx pgx.Tx, t *talk, p part) (int64, error) {
	if p.public {
		t.waitingSince, t.read = nil, true
	}
	id, err := t.add(ctx, tx, p)
	if err == nil && !t.quiet && p.public && p.kind != "note" && s.OnPublicReply != nil {
		err = s.OnPublicReply(ctx, tx, t.id, id)
	}
	return id, err
}

func (s *Service) reply(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnownUpTo[struct {
		content
		identity
		MessageType string   `json:"message_type"`
		Type        string   `json:"type"`
		AdminID     any      `json:"admin_id"`
		Options     []option `json:"reply_options"`
		Quiet       bool     `json:"skip_notifications"`
		Cross       bool     `json:"cross_post"`
	}](w, r, largestReply)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	fromAdmin := body.Type == "admin"
	if body.Quiet && r.PathValue("ticket_id") == "" {
		return httpapi.Fail(400, "Only ticket replies can skip notifications.")
	}
	if body.Cross && (r.PathValue("ticket_id") == "" || !fromAdmin || body.MessageType != "note") {
		return httpapi.Fail(400, "Only ticket notes can be copied.")
	}
	switch {
	case !fromAdmin && body.Type != "user" && body.Type != "lead" && body.Type != "contact":
		wrong["type"] = "It must be one of: admin, user."
	case fromAdmin && !body.identity.empty():
		wrong["type"] = "It is admin, but the request also names a contact."
	case !fromAdmin && body.identity.empty():
		wrong["intercom_user_id"] = "Send this, user_id or email."
	case !fromAdmin && body.AdminID != nil:
		wrong["admin_id"] = "The reply is from a contact."
	}
	switch body.MessageType {
	case "comment", "quick_reply":
	case "note":
		if !fromAdmin {
			wrong["message_type"] = "Only teammates write notes."
		}
	default:
		wrong["message_type"] = "It must be one of: comment, note, quick_reply."
	}
	if fromAdmin {
		checkOptions(body.MessageType, body.Options, wrong)
	} else if len(body.Options) > 1 || (len(body.Options) == 0 && body.MessageType == "quick_reply") {
		wrong["reply_options"] = "Send the one that was chosen."
	}
	p, err := s.read(r.Context(), body.content, wrong)
	if err != nil {
		return err
	}
	if p.body == nil && p.files == nil && len(body.Options) == 0 {
		return httpapi.Invalid(map[string]string{"body": "It is missing."})
	}

	written := writtenReply{kind: body.MessageType}
	if fromAdmin {
		number, err := s.Auth.Acting(r.Context(), u, body.AdminID)
		if err != nil {
			return err
		}
		p.kind, p.author, p.public, p.options = body.MessageType, teammate(number), body.MessageType != "note", body.Options
		if body.Cross {
			written.cross = &p
		}
		return s.changePart(w, r, u, pathID(r), &written, func(ctx context.Context, tx pgx.Tx, t *talk) error {
			t.quiet = body.Quiet
			written.id, err = s.addAnswer(ctx, tx, t, p)
			return err
		})
	}

	id := pathID(r)
	if r.PathValue("conversation_id") == "last" {
		if id, err = s.lastOf(r.Context(), u, body.identity); err != nil {
			return err
		}
	}
	return s.changePart(w, r, u, id, &written, func(ctx context.Context, tx pgx.Tx, t *talk) error {
		if t.internal {
			return httpapi.Fail(400, "Customers cannot reply to internal tickets.")
		}
		from, err := body.find(ctx, tx, t.id)
		if err != nil {
			return err
		}
		if err := from.mayWrite(); err != nil {
			return err
		}
		if len(body.Options) == 1 {
			chosen, err := offered(ctx, tx, t.id, body.Options[0].UUID)
			if err != nil {
				return err
			}
			p.choice = &chosen.UUID
			if p.body == nil {
				html := richtext.FromText(chosen.Text)
				p.body, p.text = &html, &chosen.Text
			}
		}
		p.author, p.public, p.kind = from.author(), true, body.MessageType
		if t.state != "open" {
			t.become("open", nil)
			p.kind = "open"
		}
		t.read = false
		if t.waitingSince == nil {
			at := time.Now()
			t.waitingSince = cmp.Or(p.at, &at)
		}
		t.quiet = body.Quiet
		if written.id, err = t.add(ctx, tx, p); err != nil {
			return err
		}
		if err := t.heardFrom(ctx, tx); err != nil {
			return err
		}
		if p.kind == "open" {
			if err := t.reopened(ctx, tx); err != nil {
				return err
			}
		}
		if err := t.handOver(ctx, tx); err != nil {
			return err
		}
		if s.OnCustomerActivity != nil {
			return s.OnCustomerActivity(ctx, tx, t.id)
		}
		return nil
	})
}

func checkOptions(messageType string, options []option, wrong compat.Problems) {
	if messageType != "quick_reply" {
		if len(options) > 0 {
			wrong["reply_options"] = "They are only for quick_reply."
		}
		return
	}
	if len(options) == 0 || len(options) > mostOptions {
		wrong["reply_options"] = fmt.Sprintf("Send 1 to %d.", mostOptions)
	}
	known := map[string]bool{}
	for i := range options {
		o := &options[i]
		o.Text = strings.TrimSpace(o.Text)
		if o.Text == "" || utf8.RuneCountInString(o.Text) > compat.ShortText || o.UUID == "" || len(o.UUID) > 64 || known[o.UUID] {
			wrong["reply_options"] = fmt.Sprintf("Each needs a text of at most %d characters and a uuid of its own.", compat.ShortText)
		}
		known[o.UUID] = true
	}
}

// offered finds a quick reply that a teammate offered in this conversation. What the
// contact sends is only its id: the text is the teammate's.
func offered(ctx context.Context, tx pgx.Tx, id int64, uuid string) (option, error) {
	o := option{UUID: uuid}
	err := tx.QueryRow(ctx, `SELECT o ->> 'text' FROM conversation_parts p, jsonb_array_elements(p.options) o
		WHERE p.conversation_id = $1 AND p.kind = 'quick_reply' AND NOT p.by_email AND o ->> 'uuid' = $2 ORDER BY p.id DESC LIMIT 1`, id, uuid).Scan(&o.Text)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, httpapi.Invalid(map[string]string{"reply_options": "Nobody offered this one."})
	}
	return o, err
}

// lastOf returns the newest conversation of a contact that u sees.
func (s *Service) lastOf(ctx context.Context, u auth.User, who identity) (id int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		c, err := who.find(ctx, tx, 0)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, "SELECT c.id FROM conversation_contacts l JOIN conversations c ON c.id = l.conversation_id WHERE NOT c.internal AND l.contact_id = $1 AND "+u.Access.ConversationsSQL("c", u.Number)+" ORDER BY c.id DESC LIMIT 1", c.id).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errConversation
		}
		return err
	})
	return
}

// manage closes, snoozes, opens and assigns.
func (s *Service) manage(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		MessageType  string               `json:"message_type"`
		Type         string               `json:"type"`
		AdminID      any                  `json:"admin_id"`
		Body         compat.Field[string] `json:"body"`
		SnoozedUntil compat.Field[int64]  `json:"snoozed_until"`
		AssigneeID   any                  `json:"assignee_id"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	assigning := body.MessageType == "assignment"
	if body.Type != "" && body.Type != "admin" && (!assigning || body.Type != "team") {
		wrong["type"] = "It must be admin."
	}
	var until *time.Time
	wrong.Time("snoozed_until", body.SnoozedUntil, &until)
	switch body.MessageType {
	case "open", "snoozed":
		if body.Body.Value != nil {
			wrong["body"] = "This field isn't supported here."
		}
	case "close", "assignment":
	default:
		wrong["message_type"] = "It must be one of: close, snoozed, open, assignment."
	}
	if body.MessageType == "snoozed" {
		if until == nil || !until.After(time.Now()) {
			wrong["snoozed_until"] = "It must be in the future."
		}
	} else if body.SnoozedUntil.Sent {
		wrong["snoozed_until"] = "This field isn't supported here."
	}
	assignee, ok := party{ID: body.AssigneeID}.assignee()
	if assigning && !ok {
		wrong["assignee_id"] = "It must be the id of a teammate or team, or 0 for nobody."
	} else if !assigning && body.AssigneeID != nil {
		wrong["assignee_id"] = "This field isn't supported here."
	}
	p, err := s.read(r.Context(), content{Body: body.Body}, wrong)
	if err != nil {
		return err
	}
	number, err := s.Auth.Acting(r.Context(), u, body.AdminID)
	if err != nil {
		return err
	}
	p.author = teammate(number)
	return s.change(w, r, u, pathID(r), func(ctx context.Context, tx pgx.Tx, t *talk) error {
		if assigning {
			if body.Type == "team" {
				return t.toTeam(ctx, tx, assignee, p)
			}
			return t.toPerson(ctx, tx, assignee, p)
		}
		var opening *bool
		if until == nil {
			opening = new(body.MessageType == "open")
		}
		if err := t.transition(ctx, tx, &p, nil, opening, until); err != nil || p.kind == "" {
			return err
		}
		if p.kind == "open" || p.body != nil {
			if err := t.takeOn(ctx, tx, number); err != nil {
				return err
			}
		}
		partID, err := t.add(ctx, tx, p)
		if err != nil {
			return err
		}
		if p.public && p.kind != "note" && p.author.kind == "admin" && s.OnPublicReply != nil {
			return s.OnPublicReply(ctx, tx, t.id, partID)
		}
		return nil
	})
}

func (t *talk) toPerson(ctx context.Context, tx pgx.Tx, assignee int64, p part) error {
	p.kind = "assignment"
	if assignee == 0 {
		if t.assignee == nil && p.body == nil {
			return nil
		}
		t.assignee, t.queued, p.unassigned = nil, false, true
		_, err := t.add(ctx, tx, p)
		return err
	}
	if able, err := canTake(ctx, tx, assignee); err != nil {
		return err
	} else if !able {
		return httpapi.Invalid(map[string]string{"assignee_id": "There is no such teammate, or they don't see conversations."})
	}
	if t.assignee != nil && *t.assignee == assignee && !t.assignmentReopens() && p.body == nil {
		return nil
	}
	t.assignee, p.assignedTo = &assignee, &assignee
	p.kind = t.assignmentKind()

	_, err := t.add(ctx, tx, p)
	return err
}

// assignee reads an id, or 0 for nobody.
func (p party) assignee() (int64, bool) {
	if p.text() == "0" {
		return 0, true
	}
	return httpapi.ParseID(p.text())
}

// toTeam gives a conversation to a team, or with 0 to none. Whoever has it keeps it only
// if they are in that team.
func (t *talk) toTeam(ctx context.Context, tx pgx.Tx, team int64, p part) error {
	p.kind = "assignment"
	if team == 0 {
		if t.team == nil && p.body == nil {
			return nil
		}
		t.team, t.queued, p.unassigned = nil, false, true
		_, err := t.add(ctx, tx, p)
		return err
	}
	if known, err := teams.Known(ctx, tx, team); err != nil {
		return err
	} else if !known {
		return httpapi.Invalid(map[string]string{"assignee_id": "There is no such team."})
	}
	if t.team != nil && *t.team == team && p.body == nil && !t.assignmentReopens() && (t.state != "open" || t.assignee != nil || t.queued) {
		return nil
	}
	if t.assignee != nil {
		if stays, err := teams.HasMember(ctx, tx, team, *t.assignee); err != nil {
			return err
		} else if !stays {
			t.assignee = nil
		}
	}
	t.team, p.assignedTeam = &team, &team
	p.kind = t.assignmentKind()
	if _, err := t.add(ctx, tx, p); err != nil || t.assignee != nil || t.state != "open" {
		return err
	}
	return t.share(ctx, tx)
}

// canTake says whether a conversation can be given to someone: not if they would never
// see it.
func canTake(ctx context.Context, tx pgx.Tx, number int64) (able bool, err error) {
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users u LEFT JOIN roles r ON r.id = u.role WHERE u.number = $1 AND u.active AND (u.administrator OR r.conversations <> 'none'))", number).Scan(&able)
	return
}

// takeOn assigns a conversation that nobody has to who is working on it.
func (t *talk) takeOn(ctx context.Context, tx pgx.Tx, number int64) error {
	if t.assignee != nil {
		return nil
	}
	known, err := canTake(ctx, tx, number)
	if err == nil && known {
		if t.ticket != nil {
			t.ticket.changed = true
		}
		t.assignee = &number
	}
	return err
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Read       compat.Field[bool]   `json:"read"`
		Title      compat.Field[string] `json:"title"`
		CompanyID  compat.Field[string] `json:"company_id"`
		Attributes json.RawMessage      `json:"custom_attributes"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	if body.CompanyID.Value != nil {
		wrong["company_id"] = "This isn't supported yet."
	}
	var title *string
	wrong.Text("title", body.Title, compat.ShortText, &title)
	if err := wrong.Err(); err != nil {
		return err
	}
	return s.change(w, r, u, pathID(r), func(ctx context.Context, tx pgx.Tx, t *talk) error {
		attrs, attrChanged, err := contacts.ValidateAttributes(ctx, tx, "conversation", body.Attributes, t.customAttrs, wrong)
		if err != nil {
			return err
		}
		if err := wrong.Err(); err != nil {
			return err
		}
		if attrChanged {
			t.customAttrs = attrs
		}
		wrong.Flag(body.Read, &t.read)
		if body.Title.Sent {
			t.title = title
		}
		t.changed = body.Read.Sent || body.Title.Sent || attrChanged
		return nil
	})
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id := pathID(r)
	object, condition, missing := "conversation", "", errConversation
	if r.PathValue("ticket_id") != "" {
		object, condition, missing = "ticket", "EXISTS(SELECT FROM tickets WHERE conversation_id=c.id) AND ", noTicket
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), "DELETE FROM conversations c WHERE id = $1 AND "+condition+u.Access.ConversationsSQL("c", u.Number), id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return missing
		}
		return audit.Record(r.Context(), tx, u.Actor(), audit.Entry{Action: audit.ConversationDeleted, Subject: strconv.FormatInt(id, 10)})
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(id, 10), "object": object, "deleted": true})
	return nil
}

// redact removes a text and its files for good. That it was there stays.
func (s *Service) redact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Type           string `json:"type"`
		ConversationID any    `json:"conversation_id"`
		PartID         any    `json:"conversation_part_id"`
		SourceID       any    `json:"source_id"`
	}](w, r)
	if err != nil {
		return err
	}
	wanted := party{ID: body.PartID}
	switch body.Type {
	case "conversation_part":
	case "source":
		wanted.ID = body.SourceID
	default:
		return httpapi.Invalid(map[string]string{"type": "It must be one of: conversation_part, source."})
	}
	id, _ := httpapi.ParseID(party{ID: body.ConversationID}.text())
	partID, _ := httpapi.ParseID(wanted.text())
	missing := &httpapi.Error{Status: http.StatusNotFound, Code: "conversation_part_or_message_not_found", Message: "There is no such part or message in this conversation."}
	err = s.change(w, r, u, id, func(ctx context.Context, tx pgx.Tx, t *talk) error {
		var redactable, already bool
		err := tx.QueryRow(ctx, `SELECT redacted OR CASE WHEN kind = 'source' THEN author_type IN ('user', 'lead') ELSE kind='ticket_field' OR body IS NOT NULL OR EXISTS (SELECT FROM conversation_files WHERE part_id = $2) END, redacted
			FROM conversation_parts WHERE conversation_id = $1 AND id = $2 AND (kind = 'source') = $3`, id, partID, body.Type == "source").Scan(&redactable, &already)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if !redactable {
			return &httpapi.Error{Status: http.StatusBadRequest, Code: "conversation_part_not_redactable", Message: "Only parts with a text, and first messages from a contact, can be redacted."}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM conversation_files WHERE part_id = $1", partID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM mentions WHERE part_id = $1", partID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM notifications WHERE part_id = $1", partID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE email_messages SET quoted_html = NULL, dropped_files = '{}' WHERE part_id = $1", partID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE email_outbox SET cancelled_at = now(), last_error = 'redacted' WHERE part_id = $1 AND sent_at IS NULL AND cancelled_at IS NULL", partID); err != nil {
			return err
		}
		if body.Type == "source" {
			if _, err := tx.Exec(ctx, "UPDATE conversations SET subject = '' WHERE id = $1", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE email_messages SET subject = '' WHERE conversation_id = $1", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE email_outbox SET subject = '' WHERE conversation_id = $1", id); err != nil {
				return err
			}
		}
		t.changed = true
		_, err = tx.Exec(ctx, "UPDATE conversation_parts SET body = NULL, body_text = NULL, options = NULL, choice = NULL, ticket_value=NULL,ticket_value_before=NULL, redacted = true, updated_at = now() WHERE id = $1", partID)
		if err != nil || already {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{Action: audit.TextRedacted, Subject: strconv.FormatInt(id, 10)})
	})
	if errors.Is(err, errConversation) {
		return missing
	}
	return err
}

func (s *Service) addContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		AdminID  any `json:"admin_id"`
		Customer *struct {
			identity
			// Customer is a contact in whose name this happens.
			Customer *identity `json:"customer"`
		} `json:"customer"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Customer == nil || body.Customer.empty() {
		return httpapi.Invalid(map[string]string{"customer": "Send intercom_user_id, user_id or email."})
	}
	by := author{}
	if body.Customer.Customer == nil {
		number, err := s.Auth.Acting(r.Context(), u, body.AdminID)
		if err != nil {
			return err
		}
		by = teammate(number)
	}
	return s.change(w, r, u, pathID(r), func(ctx context.Context, tx pgx.Tx, t *talk) error {
		if t.internal {
			return httpapi.Fail(400, "Contacts cannot be added to internal tickets.")
		}
		if body.Customer.Customer != nil {
			from, err := body.Customer.Customer.find(ctx, tx, t.id)
			if err != nil {
				return err
			}
			if err := from.mayWrite(); err != nil {
				return err
			}
			by = from.author()
		}
		who := body.Customer.identity
		if _, err := who.find(ctx, tx, t.id); err == nil {
			return nil // already here
		} else if !errors.Is(err, errContact) {
			return err
		}
		added, err := who.find(ctx, tx, 0)
		if errors.Is(err, errContact) && who.ID == "" && who.ExternalID == "" {
			added, err = newLead(ctx, tx, who.Email)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO conversation_contacts (conversation_id, contact_id) VALUES ($1, $2)", t.id, added.id); err != nil {
			return err
		}
		_, err = t.add(ctx, tx, part{kind: "participant_added", author: by})
		return err
	})
}

func newLead(ctx context.Context, tx pgx.Tx, address string) (writer, error) {
	wrong := compat.Problems{}
	var email *string
	wrong.Email("customer", compat.Field[string]{Sent: true, Value: &address}, &email)
	if err := wrong.Err(); err != nil {
		return writer{}, err
	}
	c := writer{id: compat.NewID(), role: "lead"}
	_, err := tx.Exec(ctx, "INSERT INTO contacts (id, role, email) VALUES ($1, $2, $3)", c.id, c.role, email)
	return c, err
}

func (s *Service) removeContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		AdminID any `json:"admin_id"`
	}](w, r)
	if err != nil {
		return err
	}
	number, err := s.Auth.Acting(r.Context(), u, body.AdminID)
	if err != nil {
		return err
	}
	return s.change(w, r, u, pathID(r), func(ctx context.Context, tx pgx.Tx, t *talk) error {
		tag, err := tx.Exec(ctx, "DELETE FROM conversation_contacts WHERE conversation_id = $1 AND contact_id = $2", t.id, r.PathValue("contact_id"))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errContact
		}
		var others bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM conversation_contacts WHERE conversation_id = $1)", t.id).Scan(&others); err != nil {
			return err
		}
		if !others {
			return &httpapi.Error{Status: http.StatusUnprocessableEntity, Code: "parameter_invalid", Message: "The last contact of a conversation can't be removed."}
		}
		_, err = t.add(ctx, tx, part{kind: "participant_removed", author: teammate(number)})
		return err
	})
}

// LockContact serializes creation by normalized email before locking conversations.
func LockContact(ctx context.Context, tx pgx.Tx, email string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('mailbox_contact'), hashtext($1))`, email)
	return err
}
