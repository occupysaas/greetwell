// Package export writes everything about a contact into a ZIP file while it downloads.
// Nothing is stored. Without being asked for them it has no private notes, and what other
// customers wrote is never in it.
package export

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
)

const (
	// atOnce is how many exports run on one server. Each keeps a connection to the database.
	atOnce = 2
	// pause is how long the reader may take for one part of the file.
	pause = 5 * time.Minute
)

// Service answers the operation.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
	// running has a place for each export.
	running chan struct{}
}

// Routes adds it.
func (s *Service) Routes(mux *http.ServeMux) {
	s.running = make(chan struct{}, atOnce)
	mux.HandleFunc("GET "+auth.Path+"/contacts/{id}/export", s.Auth.Require(s.export))
}

var (
	errContact = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such contact."}
	errBusy    = httpapi.Fail(http.StatusServiceUnavailable, "Other exports are running. Try again in a minute.")
)

func (s *Service) export(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := u.Access.Need(access.ExportContacts); err != nil {
		return err
	}
	// Otherwise something would be missing, and the file can't say so.
	if u.Access.Conversations != access.All {
		return httpapi.Fail(http.StatusForbidden, "Only someone who sees all conversations can export a contact.")
	}
	q := httpapi.ReadQuery(r)
	e := &export{notes: q.Bool("notes"), language: q.Text("language")}
	if e.language == "" {
		e.language = "en"
	} else if !mail.Known(e.language) {
		q.Wrong("language", "There is no such language.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	select {
	case s.running <- struct{}{}:
		defer func() { <-s.running }()
	default:
		w.Header().Set("Retry-After", "60")
		return errBusy
	}
	ctx, id := r.Context(), r.PathValue("id")
	// The entry comes first: a download that breaks off has shown something too.
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT id FROM contacts WHERE id = $1 FOR KEY SHARE", id).Scan(&e.id); errors.Is(err, pgx.ErrNoRows) {
			return errContact
		} else if err != nil {
			return err
		}
		entry := audit.Entry{Action: audit.ContactExported, Subject: id}
		if e.notes {
			entry.Changes.Text("notes", "", "true")
		}
		return audit.Record(ctx, tx, u.Actor(), entry)
	})
	if err != nil {
		return err
	}
	started := false
	// One look at everything, whatever others change meanwhile.
	err = pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		e.tx, e.conn = tx, http.NewResponseController(w)
		if err := e.read(ctx); errors.Is(err, pgx.ErrNoRows) {
			return errContact
		} else if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="contact-`+e.id+`.zip"`)
		w.Header().Set("Cache-Control", "no-store")
		started = true
		e.zip = zip.NewWriter(w)
		return e.write(ctx)
	})
	if err != nil && started {
		if ctx.Err() == nil {
			slog.Error("an export broke off", "error", err)
		}
		// Breaking the connection keeps half a file from looking like a whole one.
		panic(http.ErrAbortHandler)
	}
	return err
}

type export struct {
	id, language string
	notes        bool
	contact      contact
	tx           pgx.Tx
	conn         *http.ResponseController
	zip          *zip.Writer
}

type contact struct {
	ID               string          `json:"id"`
	Role             string          `json:"role"`
	ExternalID       *string         `json:"externalId"`
	Email            *string         `json:"email"`
	Phone            *string         `json:"phone"`
	Name             *string         `json:"name"`
	Avatar           *string         `json:"avatar"`
	Owner            *string         `json:"owner"`
	Unsubscribed     bool            `json:"unsubscribedFromEmails"`
	Spam             bool            `json:"markedEmailAsSpam"`
	Bounced          bool            `json:"emailBounced"`
	Archived         bool            `json:"archived"`
	Blocked          bool            `json:"blocked"`
	SignedUp         *time.Time      `json:"signedUpAt"`
	WidgetLastUsed   []time.Time     `json:"widgetLastUsed"`
	LastSeen         *time.Time      `json:"lastSeenAt"`
	Created          time.Time       `json:"createdAt"`
	Updated          time.Time       `json:"updatedAt"`
	CustomAttributes json.RawMessage `json:"customAttributes"`
	Tags             []string        `json:"tags"`
	Companies        []company       `json:"companies"`
	// Merged are contacts that became part of this one.
	Merged []string `json:"mergedContacts"`
	// LeftOut is how many private notes aren't in the file.
	LeftOut int `json:"privateNotesLeftOut"`
}

type company struct {
	ID       string  `json:"id"`
	Name     *string `json:"name"`
	Website  *string `json:"website"`
	Industry *string `json:"industry"`
}

// theirs are the conversations that the contact is or was in. $1 is the contact.
const theirs = "(SELECT conversation_id FROM conversation_contacts WHERE contact_id = $1 UNION SELECT conversation_id FROM conversation_parts WHERE contact_id = $1)"

// private are the parts that only teammates see and that have something to read.
const private = "p.conversation_id IN " + theirs + " AND NOT p.public AND (p.body_text <> '' OR EXISTS (SELECT FROM conversation_files f WHERE f.part_id = p.id))"

func (e *export) read(ctx context.Context) error {
	c := &e.contact
	err := e.tx.QueryRow(ctx, `SELECT c.id, c.role, c.external_id, c.email, c.phone, c.name, c.avatar_url, u.name, c.unsubscribed_from_emails, c.marked_email_as_spam,
			c.has_hard_bounced, c.archived, c.blocked, c.signed_up_at, c.last_seen_at, c.created_at, c.updated_at, c.custom_attributes,
			ARRAY(SELECT used_at FROM visitor_sessions WHERE contact_id = c.id ORDER BY used_at),
			ARRAY(SELECT t.name FROM contact_tags ct JOIN tags t ON t.id = ct.tag_id WHERE ct.contact_id = c.id ORDER BY lower(t.name), t.id),
			ARRAY(SELECT m.id FROM merged_contacts m WHERE m.into_id = c.id ORDER BY m.id),
			(SELECT count(*) FROM contact_notes n WHERE n.contact_id = c.id) + (SELECT count(*) FROM conversation_parts p JOIN conversations chat ON chat.id=p.conversation_id WHERE NOT chat.internal AND `+private+`)
		FROM contacts c LEFT JOIN users u ON u.number = c.owner WHERE c.id = $1`, e.id).
		Scan(&c.ID, &c.Role, &c.ExternalID, &c.Email, &c.Phone, &c.Name, &c.Avatar, &c.Owner, &c.Unsubscribed, &c.Spam, &c.Bounced, &c.Archived, &c.Blocked,
			&c.SignedUp, &c.LastSeen, &c.Created, &c.Updated, &c.CustomAttributes, &c.WidgetLastUsed, &c.Tags, &c.Merged, &c.LeftOut)
	if err != nil {
		return err
	}
	if c.Tags == nil {
		c.Tags = []string{}
	}
	if e.notes {
		c.LeftOut = 0
	}
	rows, err := e.tx.Query(ctx, "SELECT f.company_id, f.name, f.website, f.industry FROM contact_companies l JOIN companies f ON f.id = l.company_id WHERE l.contact_id = $1 ORDER BY f.seq", e.id)
	if err != nil {
		return err
	}
	c.Companies, err = pgx.AppendRows([]company{}, rows, pgx.RowToStructByPos[company])
	return err
}

func (e *export) write(ctx context.Context) error {
	if err := e.json("contact.json", e.contact); err != nil {
		return err
	}
	if err := e.talks(ctx); err != nil {
		return err
	}
	if err := e.page(ctx); err != nil {
		return err
	}
	if err := e.files(ctx, `SELECT f.id, f.part_id, f.position, f.name, f.content_type FROM customer_files f JOIN customer_parts p ON p.id = f.part_id
		WHERE p.conversation_id IN `+theirs+" AND "+readable+" ORDER BY f.part_id, f.position", ""); err != nil {
		return err
	}
	if e.notes {
		if err := e.private(ctx); err != nil {
			return err
		}
	}
	return e.zip.Close()
}

// create begins a file. The reader has some time for each.
func (e *export) create(name string, method uint16) (io.Writer, error) {
	_ = e.conn.SetWriteDeadline(time.Now().Add(pause))
	return e.zip.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now().UTC()})
}

func (e *export) json(name string, value any) error {
	w, err := e.create(name, zip.Deflate)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

// readable is true for the parts p that may be in the file: not those that another customer
// wrote, or one who was deleted. If the contact left the conversation, only their own are.
const readable = `(p.contact_id = $1 OR (p.author_type NOT IN ('user', 'lead') AND EXISTS (SELECT FROM conversation_contacts m WHERE m.conversation_id = p.conversation_id AND m.contact_id = $1)))`

type attached struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type message struct {
	At time.Time `json:"at"`
	// From is customer, team or automatic.
	From    string     `json:"from"`
	Name    *string    `json:"name"`
	Text    string     `json:"text"`
	Choices []string   `json:"choices,omitempty"`
	Removed bool       `json:"removed,omitempty"`
	Files   []attached `json:"files"`
}

type talk struct {
	Ticket *struct {
		Type  string `json:"type"`
		State struct {
			Category string  `json:"category"`
			Name     *string `json:"name"`
		} `json:"state"`
	} `json:"ticket,omitempty"`
	SeenAt  *time.Time `json:"seenAt"`
	ID      string     `json:"id"`
	Subject string     `json:"subject,omitempty"`
	State   string     `json:"state"`
	Created time.Time  `json:"createdAt"`
	// LeftOut is how many messages of other customers aren't here.
	LeftOut int `json:"messagesOfOthersLeftOut"`
}

// said is true for the parts p that have something to read. Others only say what happened.
const said = "(p.body_text <> '' OR p.redacted OR p.kind IN ('source', 'comment', 'quick_reply') OR EXISTS (SELECT FROM customer_files f WHERE f.part_id = p.id))"

// each goes through the conversations, with what the customer can see. It keeps only one
// message in memory, because a conversation can be very long.
func (e *export) each(ctx context.Context, begin func(talk) error, do func(message) error, end func() error) error {
	rows, err := e.tx.Query(ctx, "SELECT id FROM conversations WHERE NOT internal AND id IN "+theirs+" ORDER BY created_at, id", e.id)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		t := talk{ID: strconv.FormatInt(id, 10)}
		// The subject belongs to the first message.
		if err := e.tx.QueryRow(ctx, `SELECT coalesce((SELECT c.subject FROM customer_parts p WHERE p.conversation_id = c.id AND p.kind = 'source' AND `+readable+`), ''), c.state, c.created_at,
				(SELECT seen_at FROM conversation_contacts WHERE conversation_id = c.id AND contact_id = $1),
				(SELECT count(*) FROM customer_parts p WHERE p.conversation_id = c.id AND p.author_type IN ('user', 'lead') AND p.contact_id IS DISTINCT FROM $1 AND `+said+`)
			 ,(SELECT jsonb_build_object('type',y.name,'state',jsonb_build_object('category',s.category,'name',s.customer_name)) FROM tickets k
 JOIN ticket_types y ON y.id=k.type JOIN ticket_states s ON s.id=k.state WHERE k.conversation_id=c.id AND EXISTS(SELECT FROM conversation_contacts cc WHERE cc.conversation_id=c.id AND cc.contact_id=$1))
 FROM conversations c WHERE c.id = $2`, e.id, id).Scan(&t.Subject, &t.State, &t.Created, &t.SeenAt, &t.LeftOut, &t.Ticket); err != nil {
			return err
		}
		if err := begin(t); err != nil {
			return err
		}
		rows, err := e.tx.Query(ctx, `SELECT p.id, p.created_at, p.author_type, p.admin_name, coalesce(p.body_text, ''), p.options, p.redacted,
				ARRAY(SELECT f.name FROM customer_files f WHERE f.part_id = p.id ORDER BY f.position), ARRAY(SELECT f.position FROM customer_files f WHERE f.part_id = p.id ORDER BY f.position)
			FROM customer_parts p WHERE p.conversation_id = $2 AND `+readable+` AND `+said+` ORDER BY p.created_at, p.id`, e.id, id)
		if err != nil {
			return err
		}
		if err := stream(e, rows, readMessage, do); err != nil {
			return err
		}
		if err := end(); err != nil {
			return err
		}
	}
	return nil
}

func readMessage(row pgx.CollectableRow) (m message, err error) {
	var part int64
	var author string
	var options []struct {
		Text string `json:"text"`
	}
	var names []string
	var positions []int
	err = row.Scan(&part, &m.At, &author, &m.Name, &m.Text, &options, &m.Removed, &names, &positions)
	switch author {
	case "user", "lead":
		m.From = "customer"
	case "admin":
		m.From = "team"
	default:
		m.From = "automatic"
	}
	for _, o := range options {
		m.Choices = append(m.Choices, o.Text)
	}
	m.Files = attachments("", part, positions, names)
	return m, err
}

// stream writes each row before it reads the next.
func stream[T any](e *export, rows pgx.Rows, read pgx.RowToFunc[T], do func(T) error) error {
	defer rows.Close()
	for rows.Next() {
		one, err := read(rows)
		if err != nil {
			return err
		}
		_ = e.conn.SetWriteDeadline(time.Now().Add(pause))
		if err := do(one); err != nil {
			return err
		}
	}
	return rows.Err()
}

// array writes a JSON list, one element at a time.
type array struct {
	w      io.Writer
	indent string
	more   bool
}

// next writes what stands before an element.
func (a *array) next() error {
	before := "[\n"
	if a.more {
		before = ",\n"
	}
	a.more = true
	_, err := io.WriteString(a.w, before+a.indent)
	return err
}

func (a *array) add(value any) error {
	if err := a.next(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, a.indent, "  ")
	if err != nil {
		return err
	}
	_, err = a.w.Write(data)
	return err
}

func (a *array) end() error {
	text := "[]"
	if a.more {
		text = "\n" + strings.TrimSuffix(a.indent, "  ") + "]"
	}
	_, err := io.WriteString(a.w, text)
	return err
}

func attachments(folder string, part int64, positions []int, names []string) []attached {
	list := make([]attached, len(names))
	for i, name := range names {
		list[i] = attached{name, folder + filePath(part, positions[i], name)}
	}
	return list
}

func (e *export) talks(ctx context.Context) error {
	w, err := e.create("conversations.json", zip.Deflate)
	if err != nil {
		return err
	}
	all := array{w: w, indent: "  "}
	var messages array
	if err := e.each(ctx, func(t talk) error {
		if err := all.next(); err != nil {
			return err
		}
		head, err := json.MarshalIndent(t, "  ", "  ")
		if err != nil {
			return err
		}
		// The messages come into the same object, so its end has to wait.
		_, err = fmt.Fprintf(w, "%s,\n    \"messages\": ", strings.TrimSuffix(string(head), "\n  }"))
		messages = array{w: w, indent: "      "}
		return err
	}, func(m message) error { return messages.add(m) }, func() error {
		if err := messages.end(); err != nil {
			return err
		}
		_, err := io.WriteString(w, "\n  }")
		return err
	}); err != nil {
		return err
	}
	return all.end()
}

// files writes the files that sql finds, one at a time.
func (e *export) files(ctx context.Context, sql, folder string) error {
	rows, err := e.tx.Query(ctx, sql, e.id)
	if err != nil {
		return err
	}
	type file struct {
		id, name, kind string
		part           int64
		position       int
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f file, err error) {
		return f, row.Scan(&f.id, &f.part, &f.position, &f.name, &f.kind)
	})
	if err != nil {
		return err
	}
	for _, f := range all {
		var data []byte
		if err := e.tx.QueryRow(ctx, "SELECT data FROM conversation_files WHERE id = $1", f.id).Scan(&data); err != nil {
			return err
		}
		method := zip.Deflate
		if files.Picture(f.kind) {
			method = zip.Store // they are compressed already
		}
		w, err := e.create(folder+filePath(f.part, f.position, f.name), method)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return nil
}

// filePath is where a file is. The numbers keep names apart, and names that mean something
// to a system, such as CON, never stand alone.
func filePath(part int64, position int, name string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" ._-", r) {
			return r
		}
		return '_'
	}, name)
	ending := []rune(path.Ext(clean))
	if len(ending) > 10 {
		ending = nil
	}
	stem := []rune(clean)
	stem = stem[:len(stem)-len(ending)]
	// Systems count bytes, up to 255. A letter has at most 4.
	stem = stem[:min(len(stem), 40)]
	return fmt.Sprintf("files/%d-%d-%s", part, position+1, strings.TrimRight(string(stem)+string(ending), " ."))
}

type note struct {
	At     time.Time `json:"at"`
	Author *string   `json:"author"`
	Text   string    `json:"text"`
	// Conversation is empty for a note on the contact.
	Conversation string     `json:"conversation,omitempty"`
	Files        []attached `json:"files,omitempty"`
}

// private writes what only teammates see.
func (e *export) private(ctx context.Context) error {
	tickets, err := e.tx.Query(ctx, `SELECT jsonb_build_object('id',k.conversation_id::text,'number',k.number::text,'type',y.name,'category',y.category,'state',coalesce(s.name,s.category),'company',k.company_id,
 'fields',coalesce((SELECT jsonb_object_agg(f.name,k.fields->f.id::text) FROM ticket_fields f WHERE f.type=k.type AND k.fields ? f.id::text),'{}'),
 'changes',coalesce((SELECT jsonb_agg(jsonb_build_object('field',f.name,'from',p.ticket_value_before,'to',p.ticket_value) ORDER BY p.id) FROM conversation_parts p JOIN ticket_fields f ON f.id=p.ticket_field WHERE p.conversation_id=k.conversation_id AND NOT p.redacted),'[]'))
 FROM tickets k JOIN ticket_types y ON y.id=k.type JOIN ticket_states s ON s.id=k.state WHERE k.conversation_id IN `+theirs+" ORDER BY k.number", e.id)
	if err != nil {
		return err
	}
	var history *array
	if err := stream(e, tickets, pgx.RowTo[json.RawMessage], func(ticket json.RawMessage) error {
		if history == nil {
			w, err := e.create("private/tickets.json", zip.Deflate)
			if err != nil {
				return err
			}
			history = &array{w: w, indent: "  "}
		}
		return history.add(ticket)
	}); err != nil {
		return err
	}
	if history != nil {
		if err := history.end(); err != nil {
			return err
		}
	}
	w, err := e.create("private/notes.json", zip.Deflate)
	if err != nil {
		return err
	}
	list := array{w: w, indent: "  "}
	add := func(n note) error { return list.add(n) }
	rows, err := e.tx.Query(ctx, "SELECT n.created_at, u.name, n.body FROM contact_notes n LEFT JOIN users u ON u.number = n.author WHERE n.contact_id = $1 ORDER BY n.created_at, n.id", e.id)
	if err != nil {
		return err
	}
	if err := stream(e, rows, func(row pgx.CollectableRow) (n note, err error) {
		return n, row.Scan(&n.At, &n.Author, &n.Text)
	}, add); err != nil {
		return err
	}
	rows, err = e.tx.Query(ctx, `SELECT p.id, p.conversation_id::text, p.created_at, u.name, coalesce(p.body_text, ''), ARRAY(SELECT f.name FROM conversation_files f WHERE f.part_id = p.id ORDER BY f.position),
			ARRAY(SELECT f.position FROM conversation_files f WHERE f.part_id = p.id ORDER BY f.position)
		FROM conversation_parts p LEFT JOIN users u ON u.number = p.admin WHERE `+private+" ORDER BY p.created_at, p.id", e.id)
	if err != nil {
		return err
	}
	if err := stream(e, rows, func(row pgx.CollectableRow) (n note, err error) {
		var part int64
		var names []string
		var positions []int
		err = row.Scan(&part, &n.Conversation, &n.At, &n.Author, &n.Text, &names, &positions)
		n.Files = attachments("private/", part, positions, names)
		return n, err
	}, add); err != nil {
		return err
	}
	if err := list.end(); err != nil {
		return err
	}
	return e.files(ctx, `SELECT f.id, f.part_id, f.position, f.name, f.content_type FROM conversation_files f JOIN conversation_parts p ON p.id = f.part_id
		WHERE `+private+" ORDER BY f.part_id, f.position", "private/")
}
