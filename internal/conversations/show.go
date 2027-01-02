package conversations

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/sla"
)

// newID is the id of a file.
var newID = compat.NewID

type reference struct {
	Type string  `json:"type"`
	ID   *string `json:"id"`
}

type contactReference struct {
	Type       string  `json:"type"`
	ID         string  `json:"id"`
	ExternalID *string `json:"external_id"`
}

type shownAuthor struct {
	Type  string  `json:"type"`
	ID    string  `json:"id"`
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type attachment struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        int    `json:"filesize"`
	Width       *int   `json:"width,omitempty"`
	Height      *int   `json:"height,omitempty"`
}

type option struct {
	Text string `json:"text"`
	UUID string `json:"uuid"`
}

type metadata struct {
	Options []option `json:"quick_reply_options,omitempty"`
	Choice  *string  `json:"quick_reply_uuid,omitempty"`
}

type source struct {
	Type        string       `json:"type"`
	ID          string       `json:"id"`
	DeliveredAs string       `json:"delivered_as"`
	Subject     string       `json:"subject"`
	Body        string       `json:"body"`
	Author      shownAuthor  `json:"author"`
	Attachments []attachment `json:"attachments"`
	URL         *string      `json:"url"`
	Redacted    bool         `json:"redacted"`
}

type shownPart struct {
	Type           string       `json:"type"`
	ID             string       `json:"id"`
	PartType       string       `json:"part_type"`
	Body           *string      `json:"body"`
	CreatedAt      int64        `json:"created_at"`
	UpdatedAt      int64        `json:"updated_at"`
	NotifiedAt     int64        `json:"notified_at"`
	AssignedTo     *reference   `json:"assigned_to"`
	Author         shownAuthor  `json:"author"`
	Attachments    []attachment `json:"attachments"`
	ExternalID     *string      `json:"external_id"`
	Redacted       bool         `json:"redacted"`
	EmailMetadata  *string      `json:"email_message_metadata"`
	Metadata       *metadata    `json:"metadata"`
	State          string       `json:"state"`
	Tags           []string     `json:"tags"`
	EventDetails   *string      `json:"event_details"`
	AppPackageCode *string      `json:"app_package_code"`

	conversation int64
	at           time.Time
}

type firstReply struct {
	CreatedAt int64   `json:"created_at"`
	Type      string  `json:"type"`
	URL       *string `json:"url"`
}

type linkedObjects struct {
	Type       string     `json:"type"`
	TotalCount int        `json:"total_count"`
	HasMore    bool       `json:"has_more"`
	Data       []struct{} `json:"data"`
}

// item is a conversation in a list. What we don't fill yet is empty or missing.
type item struct {
	Type            string         `json:"type"`
	ID              string         `json:"id"`
	Title           *string        `json:"title"`
	CreatedAt       int64          `json:"created_at"`
	UpdatedAt       int64          `json:"updated_at"`
	WaitingSince    *int64         `json:"waiting_since"`
	SnoozedUntil    *int64         `json:"snoozed_until"`
	Open            bool           `json:"open"`
	State           string         `json:"state"`
	Read            bool           `json:"read"`
	Priority        string         `json:"priority"`
	AdminAssigneeID *int64         `json:"admin_assignee_id"`
	TeamAssigneeID  *int64         `json:"team_assignee_id"`
	Tags            any            `json:"tags"`
	Source          source         `json:"source"`
	Contacts        any            `json:"contacts"`
	Teammates       any            `json:"teammates"`
	Attributes      map[string]any `json:"custom_attributes"`
	FirstReply      *firstReply    `json:"first_contact_reply,omitempty"`
	LinkedObjects   linkedObjects  `json:"linked_objects"`
	AgentTookPart   bool           `json:"ai_agent_participated"`
	Agent           *string        `json:"ai_agent"`
	SLA             *sla.Applied   `json:"sla_applied"`
	Statistics      *statistics    `json:"statistics"`

	number int64
}

type conversation struct {
	item
	Parts any `json:"conversation_parts"`
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// viewer writes answers. plain is for display_as=plaintext.
type viewer struct {
	db     querier
	origin string
	plain  bool
}

const partColumns = `p.id, p.conversation_id, p.kind, CASE WHEN $2 THEN p.body_text ELSE p.body END, p.state, p.author_type, p.contact_id, p.admin,
	coalesce(u.name, CASE WHEN c.archived THEN NULL ELSE c.name END), coalesce(u.email, CASE WHEN c.archived THEN NULL ELSE c.email END),
	p.options, p.choice, p.assigned_to, p.assigned_team, p.unassigned, p.redacted, p.created_at, p.updated_at
	FROM conversation_parts p LEFT JOIN users u ON u.number = p.admin LEFT JOIN contacts c ON c.id = p.contact_id`

func scanPart(row pgx.CollectableRow) (shownPart, error) {
	p := shownPart{Type: "conversation_part", Attachments: []attachment{}, Tags: []string{}}
	var id int64
	var contact *string
	var admin, assigned, team *int64
	var unassigned bool
	var options []option
	var choice *string
	var updated time.Time
	if err := row.Scan(&id, &p.conversation, &p.PartType, &p.Body, &p.State, &p.Author.Type, &contact, &admin, &p.Author.Name, &p.Author.Email,
		&options, &choice, &assigned, &team, &unassigned, &p.Redacted, &p.at, &updated); err != nil {
		return p, err
	}
	p.ID, p.CreatedAt, p.UpdatedAt, p.NotifiedAt = strconv.FormatInt(id, 10), p.at.Unix(), updated.Unix(), p.at.Unix()
	switch {
	case contact != nil:
		p.Author.ID = *contact
	case admin != nil:
		p.Author.ID = strconv.FormatInt(*admin, 10)
	case p.Author.Type == "bot":
		name := "Greetwell"
		p.Author.ID, p.Author.Name = "0", &name
	}
	switch {
	case unassigned:
		p.AssignedTo = &reference{Type: "nobody_admin"}
	case assigned != nil:
		to := strconv.FormatInt(*assigned, 10)
		p.AssignedTo = &reference{"admin", &to}
	case team != nil:
		to := strconv.FormatInt(*team, 10)
		p.AssignedTo = &reference{"team", &to}
	}
	if len(options) > 0 || choice != nil {
		p.Metadata = &metadata{options, choice}
	}
	return p, nil
}

// attach adds the files to parts.
func (v viewer) attach(ctx context.Context, parts []shownPart) error {
	at := map[int64]int{}
	ids := []int64{}
	for i, p := range parts {
		id, _ := strconv.ParseInt(p.ID, 10, 64)
		at[id] = i
		ids = append(ids, id)
	}
	rows, err := v.db.Query(ctx, "SELECT part_id, id, name, content_type, octet_length(data), width, height FROM conversation_files WHERE part_id = ANY ($1) ORDER BY part_id, position", ids)
	if err != nil {
		return err
	}
	var part int64
	var id string
	a := attachment{Type: "upload"}
	_, err = pgx.ForEachRow(rows, []any{&part, &id, &a.Name, &a.ContentType, &a.Size, &a.Width, &a.Height}, func() error {
		a.URL = v.origin + auth.Path + "/files/" + id
		parts[at[part]].Attachments = append(parts[at[part]].Attachments, a)
		return nil
	})
	return err
}

// items returns conversations in the order of ids.
func (v viewer) items(ctx context.Context, ids []int64) ([]item, error) {
	rows, err := v.db.Query(ctx, `SELECT c.id, c.title, c.created_at, c.updated_at, c.waiting_since, c.snoozed_until, c.state, c.read, c.priority, c.assignee, c.team, c.subject, c.delivered_as, c.custom_attributes,
			ARRAY(SELECT DISTINCT p.admin FROM conversation_parts p WHERE p.conversation_id = c.id AND p.admin IS NOT NULL ORDER BY p.admin),
			(SELECT min(p.created_at) FROM conversation_parts p WHERE p.conversation_id = c.id AND p.author_type IN ('user', 'lead'))
		FROM conversations c WHERE c.id = ANY ($1) ORDER BY array_position($1, c.id)`, ids)
	if err != nil {
		return nil, err
	}
	people := map[int64][]contactReference{}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		c := item{Type: "conversation", Priority: "not_priority", Tags: map[string]any{"type": "tag.list", "tags": []contacts.ShownTag{}}, LinkedObjects: linkedObjects{Type: "list", Data: []struct{}{}}}
		var created, updated time.Time
		var waiting, snoozed, first *time.Time
		var priority bool
		var teammates []int64
		var rawAttrs []byte
		err := row.Scan(&c.number, &c.Title, &created, &updated, &waiting, &snoozed, &c.State, &c.Read, &priority, &c.AdminAssigneeID, &c.TeamAssigneeID, &c.Source.Subject, &c.Source.DeliveredAs, &rawAttrs, &teammates, &first)
		c.Attributes = contacts.ParseStoredAttributes(rawAttrs)
		c.ID, c.CreatedAt, c.UpdatedAt, c.WaitingSince, c.SnoozedUntil = strconv.FormatInt(c.number, 10), created.Unix(), updated.Unix(), compat.Seconds(waiting), compat.Seconds(snoozed)
		c.Open = c.State == "open"
		if priority {
			c.Priority = "priority"
		}
		references := []reference{}
		for _, number := range teammates {
			id := strconv.FormatInt(number, 10)
			references = append(references, reference{"admin", &id})
		}
		c.Teammates = map[string]any{"type": "admin.list", "teammates": references}
		if first != nil {
			c.FirstReply = &firstReply{CreatedAt: first.Unix(), Type: "conversation"}
		}
		return c, err
	})
	if err != nil {
		return nil, err
	}
	if rows, err = v.db.Query(ctx, `SELECT l.conversation_id, c.id, c.external_id FROM conversation_contacts l JOIN contacts c ON c.id = l.contact_id
		WHERE l.conversation_id = ANY ($1) ORDER BY l.added_at, c.seq`, ids); err != nil {
		return nil, err
	}
	var in int64
	person := contactReference{Type: "contact"}
	if _, err := pgx.ForEachRow(rows, []any{&in, &person.ID, &person.ExternalID}, func() error {
		people[in] = append(people[in], person)
		return nil
	}); err != nil {
		return nil, err
	}
	if rows, err = v.db.Query(ctx, "SELECT "+partColumns+" WHERE p.conversation_id = ANY ($1) AND p.kind = 'source'", ids, v.plain); err != nil {
		return nil, err
	}
	sources, err := pgx.CollectRows(rows, scanPart)
	if err != nil {
		return nil, err
	}
	if err := v.attach(ctx, sources); err != nil {
		return nil, err
	}
	applied, err := sla.Status(ctx, v.db, ids)
	if err != nil {
		return nil, err
	}
	counted, err := count(ctx, v.db, ids)
	if err != nil {
		return nil, err
	}
	tagMap := map[int64][]contacts.ShownTag{}
	if len(ids) > 0 {
		trows, err := v.db.Query(ctx, `SELECT l.conversation_id, t.id, t.name, l.applied_at, l.applied_by
			FROM conversation_tags l JOIN tags t ON t.id = l.tag_id
			WHERE l.conversation_id = ANY ($1) ORDER BY lower(t.name), t.id`, ids)
		if err != nil {
			return nil, err
		}
		var cid, tid int64
		var tname string
		var appliedAt time.Time
		var appliedBy *int64
		if _, err := pgx.ForEachRow(trows, []any{&cid, &tid, &tname, &appliedAt, &appliedBy}, func() error {
			at := appliedAt.Unix()
			st := contacts.ShownTag{Type: "tag", ID: strconv.FormatInt(tid, 10), Name: tname, AppliedAt: &at}
			if appliedBy != nil {
				st.AppliedBy = &contacts.TagRef{Type: "admin", ID: strconv.FormatInt(*appliedBy, 10)}
			}
			tagMap[cid] = append(tagMap[cid], st)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for i := range all {
		c := &all[i]
		c.SLA, c.Statistics = applied[c.number], counted[c.number]
		c.Tags = map[string]any{"type": "tag.list", "tags": append([]contacts.ShownTag{}, tagMap[c.number]...)}
		c.Contacts = map[string]any{"type": "contact.list", "contacts": append([]contactReference{}, people[c.number]...)}
		for _, p := range sources {
			if p.conversation != c.number {
				continue
			}
			c.Source.Type, c.Source.ID, c.Source.Author, c.Source.Attachments, c.Source.Redacted = "conversation", p.ID, p.Author, p.Attachments, p.Redacted
			if p.Body != nil {
				c.Source.Body = *p.Body
			}
		}
	}
	return all, nil
}

// mostParts is how many parts an answer has: the newest ones.
const mostParts = 500

func (v viewer) conversation(ctx context.Context, id int64) (*conversation, error) {
	found, err := v.items(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errConversation
	}
	parts, total, err := v.parts(ctx, id)
	if err != nil {
		return nil, err
	}
	return &conversation{found[0], map[string]any{"type": "conversation_part.list", "conversation_parts": append([]shownPart{}, parts...), "total_count": total}}, nil
}

func (v viewer) parts(ctx context.Context, id int64) ([]shownPart, int, error) {
	rows, err := v.db.Query(ctx, "SELECT "+partColumns+" WHERE p.conversation_id = $1 AND p.kind <> 'source' ORDER BY p.created_at DESC, p.id DESC LIMIT $3", id, v.plain, mostParts)
	if err != nil {
		return nil, 0, err
	}
	parts, err := pgx.CollectRows(rows, scanPart)
	if err != nil {
		return nil, 0, err
	}
	slices.Reverse(parts)
	if err := v.attach(ctx, parts); err != nil {
		return nil, 0, err
	}
	total := len(parts)
	if total == mostParts {
		if err := v.db.QueryRow(ctx, "SELECT count(*) FROM conversation_parts WHERE conversation_id = $1 AND kind <> 'source'", id).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	return parts, total, nil
}

// readDisplay reads display_as.
func (s *Service) readDisplay(r *http.Request, q *httpapi.Query) viewer {
	return viewer{db: s.DB, origin: s.Auth.Origin(r), plain: q.OneOf("display_as", "plaintext", "html") == "plaintext"}
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	v := s.readDisplay(r, q)
	q.Refuse("include_translations", "Translations aren't supported yet.")
	if err := q.Err(); err != nil {
		return err
	}
	if err := s.CanSee(r.Context(), u, r.PathValue("conversation_id")); err != nil {
		return err
	}
	id, _ := httpapi.ParseID(r.PathValue("conversation_id"))
	c, err := v.conversation(r.Context(), id)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, c)
	return nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 20)
	if err := q.Err(); err != nil {
		return err
	}
	return s.conversations(w, r, u, p, "true")
}

// conversations answers with a part of those that u sees and for which condition is true,
// newest first.
func (s *Service) conversations(w http.ResponseWriter, r *http.Request, u auth.User, p compat.Part, condition string, args ...any) error {
	from := " FROM conversations c JOIN conversation_parts s ON s.conversation_id = c.id AND s.kind = 'source' WHERE NOT c.internal AND " + u.Access.ConversationsSQL("c", u.Number) + " AND "
	ctx := r.Context()
	n := len(args)
	var total, before int
	if err := s.DB.QueryRow(ctx, fmt.Sprintf("SELECT count(*), count(*) FILTER (WHERE $%d > 0 AND c.id >= $%d)%s%s", n+1, n+1, from, condition),
		append(slices.Clone(args), p.After)...).Scan(&total, &before); err != nil {
		return err
	}
	offset := 0
	if p.After == 0 {
		offset = (p.Page - 1) * p.Size
		before = offset
	}
	rows, err := s.DB.Query(ctx, fmt.Sprintf("SELECT c.id%s%s AND ($%d = 0 OR c.id < $%d) ORDER BY c.id DESC LIMIT $%d OFFSET $%d", from, condition, n+1, n+1, n+2, n+3),
		append(slices.Clone(args), p.After, p.Size, offset)...)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	found, err := viewer{db: s.DB, origin: s.Auth.Origin(r)}.items(ctx, append([]int64{}, ids...))
	if err != nil {
		return err
	}
	var last int64
	if len(ids) > 0 {
		last = ids[len(ids)-1]
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "conversation.list", "conversations": append([]item{}, found...), "total_count": total, "pages": p.Pages(total, before, len(ids), last)})
	return nil
}

const (
	inContacts  = "EXISTS (SELECT FROM conversation_contacts l WHERE l.conversation_id = c.id AND %s)"
	byTeammates = "EXISTS (SELECT FROM conversation_parts t WHERE t.conversation_id = c.id AND t.admin IS NOT NULL AND %s)"
	inTags      = "EXISTS (SELECT FROM conversation_tags ct WHERE ct.conversation_id = c.id AND %s)"
)

// searchable are the fields that a search can use. Statistics are refused because
// they are only counted for conversations that are shown.
var searchable = map[string]compat.SearchField{
	"id":                  {Column: "c.id", Kind: compat.Number},
	"created_at":          {Column: "c.created_at", Kind: compat.Date},
	"updated_at":          {Column: "c.updated_at", Kind: compat.Date},
	"waiting_since":       {Column: "c.waiting_since", Kind: compat.Date},
	"snoozed_until":       {Column: "c.snoozed_until", Kind: compat.Date},
	"source.type":         {Column: "'conversation'::text", Kind: compat.Text, Lower: true},
	"source.id":           {Column: "s.id", Kind: compat.Number},
	"source.delivered_as": {Column: "c.delivered_as", Kind: compat.Text, Lower: true},
	"source.subject":      {Column: "c.subject", Kind: compat.Text},
	"source.body":         {Column: "s.body_text", Kind: compat.Words},
	"source.author.id":    {Column: "coalesce(s.contact_id, s.admin::text)", Kind: compat.Text, Lower: true},
	"source.author.type":  {Column: "s.author_type", Kind: compat.Text, Lower: true},
	"source.author.name":  {Column: "coalesce((SELECT name FROM users WHERE number = s.admin), (SELECT name FROM contacts WHERE id = s.contact_id))", Kind: compat.Text},
	"source.author.email": {Column: "coalesce((SELECT email FROM users WHERE number = s.admin), (SELECT email FROM contacts WHERE id = s.contact_id))", Kind: compat.Text, Lower: true},
	"contact_ids":         {Column: "l.contact_id", Kind: compat.Text, Lower: true, Within: inContacts},
	"teammate_ids":        {Column: "t.admin::text", Kind: compat.Text, Lower: true, Within: byTeammates},
	"tag_ids":             {Column: "ct.tag_id", Kind: compat.Number, Within: inTags},
	"admin_assignee_id":   {Column: "c.assignee", Kind: compat.Number},
	"team_assignee_id":    {Column: "c.team", Kind: compat.Number},
	"open":                {Column: "(c.state = 'open')", Kind: compat.Boolean},
	"read":                {Column: "c.read", Kind: compat.Boolean},
	"state":               {Column: "c.state", Kind: compat.Text, Lower: true},
	"priority":            {Column: "CASE WHEN c.priority THEN 'priority' ELSE 'not_priority' END", Kind: compat.Text, Lower: true},
}

func (s *Service) search(w http.ResponseWriter, r *http.Request, u auth.User) error {
	defs, err := contacts.LoadAttributes(r.Context(), s.DB, "conversation")
	if err != nil {
		return err
	}
	q := &compat.Query{Fields: searchable, Lookup: func(q *compat.Query, name string) (compat.SearchField, bool) {
		return contacts.AttributeSearchField(defs, "c", name, q)
	}}
	condition, p, err := compat.ReadSearch(w, r, q, 20)
	if err != nil {
		return err
	}
	return s.conversations(w, r, u, p, condition, q.Args...)
}

// file sends a file. Only pictures open in the browser: anything else could be a page
// that acts as the one who opens it.
func (s *Service) file(w http.ResponseWriter, r *http.Request, u auth.User) error {
	var name, kind string
	var data []byte
	var in int64
	err := s.DB.QueryRow(r.Context(), "SELECT f.name, f.content_type, f.data, p.conversation_id FROM conversation_files f JOIN conversation_parts p ON p.id = f.part_id WHERE f.id = $1", r.PathValue("id")).
		Scan(&name, &kind, &data, &in)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no such file.")
	}
	if err != nil {
		return err
	}
	if err := s.CanSee(r.Context(), u, strconv.FormatInt(in, 10)); err != nil {
		return err
	}
	how := "attachment"
	if files.Picture(kind) {
		how = "inline"
	} else if strings.HasPrefix(kind, "text/") {
		kind += "; charset=utf-8"
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": name}))
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store") // it can be redacted
	_, _ = w.Write(data)
	return nil
}
