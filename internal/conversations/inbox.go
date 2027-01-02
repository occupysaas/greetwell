package conversations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/sla"
)

const (
	inboxPage       = 50
	mostViews       = 20
	longestViewName = 100
)

// filter chooses the conversations of a view.
type filter struct {
	Ticket      string `json:"ticket,omitempty"`
	TicketType  string `json:"ticketType,omitempty"`
	TicketState string `json:"ticketState,omitempty"`
	State       string `json:"state"`
	Assignee    string `json:"assignee"` // any, me, none or an id
	Team        string `json:"team"`     // any, mine, none or an id
	Sort        string `json:"sort"`

	mentioned bool  // only those with a note that mentions u
	tag       int64 // optional tag id filter
}

var (
	states = []string{"open", "snoozed", "closed"}
	sorts  = []string{"newest", "waiting", "due"}
)

func idOr(text string, words ...string) bool {
	_, ok := httpapi.ParseID(text)
	return ok || slices.Contains(words, text)
}

// check fills wrong with what isn't allowed.
func (f filter) check(wrong map[string]string) {
	if !slices.Contains([]string{"", "any", "internal", "customer"}, f.Ticket) {
		wrong["ticket"] = "Choose any, internal or customer."
	}
	for name, id := range map[string]string{"ticketType": f.TicketType, "ticketState": f.TicketState} {
		if !idOr(id, "") {
			wrong[name] = "Send an id."
		}
	}
	if !slices.Contains(states, f.State) {
		wrong["state"] = "It must be one of: open, snoozed, closed."
	}
	if !slices.Contains(sorts, f.Sort) {
		wrong["sort"] = "It must be one of: newest, waiting, due."
	}
	if !idOr(f.Assignee, "any", "me", "none") {
		wrong["assignee"] = "It must be any, me, none or the id of a teammate."
	}
	if !idOr(f.Team, "any", "mine", "none") {
		wrong["team"] = "It must be any, mine, none or the id of a team."
	}
}

// sql is the condition for a checked filter, without what u may see.
func (f filter) sql(u auth.User, q *compat.Query) string {
	condition := "true"
	if f.State != "any" { // only for a search
		condition = "c.state = " + q.Arg(f.State)
	}
	if f.Ticket != "" || f.TicketType != "" || f.TicketState != "" {
		condition += " AND EXISTS (SELECT FROM tickets k WHERE k.conversation_id=c.id"
		if f.TicketType != "" {
			condition += " AND k.type=" + q.Arg(f.TicketType) + "::text::bigint"
		}
		if f.TicketState != "" {
			condition += " AND k.state=" + q.Arg(f.TicketState) + "::text::bigint"
		}
		condition += ")"
		if f.Ticket == "internal" || f.Ticket == "customer" {
			condition += " AND c.internal=" + q.Arg(f.Ticket == "internal")
		}
	}
	if f.mentioned {
		condition += " AND c.id IN (SELECT m.conversation_id FROM mentions m WHERE m.person = " + q.Arg(u.Number) + ")"
	}
	if f.tag > 0 {
		condition += " AND EXISTS (SELECT FROM conversation_tags ct WHERE ct.conversation_id = c.id AND ct.tag_id = " + q.Arg(f.tag) + ")"
	}
	switch f.Assignee {
	case "any":
	case "me":
		condition += " AND c.assignee = " + q.Arg(u.Number)
	case "none":
		condition += " AND c.assignee IS NULL"
	default:
		id, _ := httpapi.ParseID(f.Assignee)
		condition += " AND c.assignee = " + q.Arg(id)
	}
	switch f.Team {
	case "any":
	case "mine":
		condition += " AND c.team IN (SELECT team FROM team_members WHERE person = " + q.Arg(u.Number) + ")"
	case "none":
		condition += " AND c.team IS NULL"
	default:
		id, _ := httpapi.ParseID(f.Team)
		condition += " AND c.team = " + q.Arg(id)
	}
	return condition
}

type inboxPerson struct {
	ID    string  `json:"id"`
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// lastMessage is what was written last, also if it is a note.
type lastMessage struct {
	Text  string `json:"text"`
	Note  bool   `json:"note"`
	From  string `json:"from"` // customer, teammate or greetwell
	Files bool   `json:"files"`
}

// mention is a name in a note.
type mention struct {
	Part string `json:"part"`
	Name string `json:"name"`
}

// emailPart carries per-part email metadata shown in the inbox: folded quoted
// text, filenames dropped over attachment limits, and outbound delivery errors.
type emailPart struct {
	Part         string   `json:"part"`
	QuotedHTML   string   `json:"quotedHtml,omitempty"`
	DroppedFiles []string `json:"droppedFiles,omitempty"`
	SendError    string   `json:"sendError,omitempty"`
}

// Widget chats follow the last customer message. Older email sources predate by_email.
const destination = `CASE WHEN c.from_widget THEN CASE WHEN goes_by_email(c.id) THEN 'email' ELSE 'chat' END
	WHEN EXISTS (SELECT FROM tickets WHERE conversation_id=c.id AND channel='email') THEN 'email'
	WHEN EXISTS (SELECT FROM conversation_parts p WHERE p.conversation_id = c.id AND p.kind = 'source'
		AND (p.by_email OR EXISTS (SELECT FROM email_messages e WHERE e.part_id = p.id AND e.direction = 'inbound'))) THEN 'email' END`

// row is a conversation in the inbox.
type row struct {
	Ticket       ticketObject   `json:"ticket"`
	Links        []ticketObject `json:"links,omitempty"`
	Goes         *string        `json:"goes"`
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	State        string         `json:"state"`
	Read         bool           `json:"read"`
	ActiveAt     int64          `json:"activeAt"`
	WaitingSince *int64         `json:"waitingSince"`
	SnoozedUntil *int64         `json:"snoozedUntil"`
	Assignee     *named         `json:"assignee"`
	Team         *named         `json:"team"`
	Contacts     []inboxPerson  `json:"contacts"`
	Last         *lastMessage   `json:"last"`
	// Mentioned says that a note mentions who asks, and they haven't looked yet.
	Mentioned bool `json:"mentioned"`
	// Notified says that who asks has unread notifications about it.
	Notified bool      `json:"notified"`
	Mentions []mention `json:"mentions"`
	// EmailParts are only looked up for one conversation: quoted texts can be long.
	EmailParts []emailPart `json:"emailParts"`
	// Clocks are about the response targets: the newest of each kind.
	Clocks []sla.Shown `json:"clocks"`
	// Tags attached to the conversation.
	Tags []named `json:"tags"`

	number int64
	key    string
}

// rows returns the first of the conversations, as u sees them, for which condition is true. key is what
// they are sorted by. Only those that are shown are looked at closely.
func (s *Service) rows(ctx context.Context, db querier, u auth.User, condition, key, direction string, most int, args []any) ([]row, error) {
	found, err := db.Query(ctx, fmt.Sprintf(`WITH picked AS (SELECT c.*, %[2]s AS key FROM conversations c WHERE %[1]s ORDER BY %[2]s %[3]s, c.id %[3]s LIMIT %[4]d)
		SELECT c.id, `+summarySQL+`, `+destination+`, (c.key AT TIME ZONE 'UTC')::text, coalesce(c.title, c.subject), c.state, c.read, c.active_at, c.waiting_since, c.snoozed_until,
			CASE WHEN u.number IS NOT NULL THEN jsonb_build_object('id', u.number::text, 'name', u.name) END,
			CASE WHEN t.id IS NOT NULL THEN jsonb_build_object('id', t.id::text, 'name', t.name) END,
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'name', p.name, 'email', p.email) ORDER BY l.added_at, p.seq)
				FROM conversation_contacts l JOIN contacts p ON p.id = l.contact_id WHERE l.conversation_id = c.id), '[]'),
			(SELECT jsonb_build_object('text', left(coalesce(p.body_text, ''), 200), 'note', NOT p.public, 'files', EXISTS (SELECT FROM conversation_files f WHERE f.part_id = p.id),
					'from', CASE p.author_type WHEN 'admin' THEN 'teammate' WHEN 'bot' THEN 'greetwell' ELSE 'customer' END)
				FROM conversation_parts p WHERE p.conversation_id = c.id AND NOT p.redacted
					AND (p.body IS NOT NULL OR p.kind IN ('source', 'comment', 'note', 'quick_reply')) ORDER BY p.created_at DESC, p.id DESC LIMIT 1),
			EXISTS (SELECT FROM mentions m WHERE m.conversation_id = c.id AND m.person = %[5]d AND m.seen_at IS NULL),
			EXISTS (SELECT FROM notifications n WHERE n.conversation_id = c.id AND n.person = %[5]d AND n.read_at IS NULL),
			coalesce((SELECT jsonb_agg(jsonb_build_object('part', m.part_id::text, 'name', m.name) ORDER BY m.part_id, m.name) FROM mentions m WHERE m.conversation_id = c.id), '[]'),
			coalesce((SELECT jsonb_agg(jsonb_build_object('id', tg.id::text, 'name', tg.name) ORDER BY lower(tg.name), tg.id) FROM conversation_tags ct JOIN tags tg ON tg.id = ct.tag_id WHERE ct.conversation_id = c.id), '[]')
		FROM picked c LEFT JOIN users u ON u.number = c.assignee LEFT JOIN teams t ON t.id = c.team
		ORDER BY c.key %[3]s, c.id %[3]s`, condition, key, direction, most, u.Number), args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(found, func(r pgx.CollectableRow) (row, error) {
		var c row
		var active time.Time
		var waiting, snoozed *time.Time
		err := r.Scan(&c.number, &c.Ticket, &c.Goes, &c.key, &c.Title, &c.State, &c.Read, &active, &waiting, &snoozed, &c.Assignee, &c.Team, &c.Contacts, &c.Last, &c.Mentioned, &c.Notified, &c.Mentions, &c.Tags)
		c.EmailParts = []emailPart{}
		c.ID, c.ActiveAt, c.WaitingSince, c.SnoozedUntil = strconv.FormatInt(c.number, 10), active.Unix(), compat.Seconds(waiting), compat.Seconds(snoozed)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(all))
	for i := range all {
		ids[i] = all[i].number
	}
	clocks, err := sla.Show(ctx, db, ids, time.Now())
	for i := range all {
		all[i].Clocks = append([]sla.Shown{}, clocks[all[i].number]...)
	}
	return all, err
}

// keyTime is how PostgreSQL writes the time that a list is sorted by.
const keyTime = "2006-01-02 15:04:05.999999"

func (s *Service) inbox(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	f := filter{Ticket: q.OneOf("ticket", "any", "internal", "customer"), TicketType: q.Text("ticketType"), TicketState: q.Text("ticketState"), State: cmp.Or(q.OneOf("state", states...), "open"), Assignee: cmp.Or(q.Text("assignee"), "any"),
		Team: cmp.Or(q.Text("team"), "any"), Sort: cmp.Or(q.OneOf("sort", sorts...), "newest"), mentioned: q.Bool("mentioned")}
	if tagText := q.Text("tag"); tagText != "" {
		id, ok := httpapi.ParseID(tagText)
		if !ok {
			q.Wrong("tag", "It must be a tag id.")
		} else {
			f.tag = id
		}
	}
	wrong := map[string]string{}
	f.check(wrong)
	for _, name := range []string{"assignee", "team", "ticketType", "ticketState"} {
		if wrong[name] != "" {
			q.Wrong(name, wrong[name])
		}
	}
	after := q.Cursor(f.Sort)
	if after != nil && after.Value != "infinity" {
		if _, err := time.Parse(keyTime, after.Value); err != nil {
			q.Wrong("cursor", "Use the one from the answer before, with the same sort.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	key, direction, sign := "c.active_at", "DESC", "<"
	switch f.Sort {
	case "waiting":
		key, direction, sign = "coalesce(c.waiting_since, 'infinity')", "ASC", ">"
	case "due":
		key, direction, sign = "coalesce(c.due_at, 'infinity')", "ASC", ">"
	}
	args := &compat.Query{}
	condition := u.Access.ConversationsSQL("c", u.Number) + " AND " + f.sql(u, args)
	if after != nil {
		condition += fmt.Sprintf(" AND (%s, c.id) %s (%s::text::timestamp AT TIME ZONE 'UTC', %s)", key, sign, args.Arg(after.Value), args.Arg(after.ID))
	}
	found, err := s.rows(r.Context(), s.DB, u, condition, key, direction, inboxPage+1, args.Args)
	if err != nil {
		return err
	}
	var next *string
	if len(found) > inboxPage {
		found = found[:inboxPage]
		last := found[inboxPage-1]
		address := q.Next(w, r, httpapi.Cursor{Sort: f.Sort, Value: last.key, ID: last.number})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"conversations": append([]row{}, found...), "next": next})
	return nil
}

func (s *Service) inboxOne(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, _ := httpapi.ParseID(r.PathValue("id"))
	found, err := s.rows(r.Context(), s.DB, u, "c.id = $1 AND "+u.Access.ConversationsSQL("c", u.Number), "c.active_at", "DESC", 1, []any{id})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errConversation
	}
	if err := s.DB.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(about ORDER BY part), '[]') FROM (
			SELECT part_id AS part, jsonb_strip_nulls(jsonb_build_object('part', part_id::text, 'quotedHtml', nullif(quoted_html, ''),
				'droppedFiles', CASE WHEN cardinality(dropped_files) > 0 THEN to_jsonb(dropped_files) END)) AS about
			FROM email_messages WHERE conversation_id = $1 AND (quoted_html <> '' OR cardinality(dropped_files) > 0)
			UNION ALL
			SELECT part_id, jsonb_build_object('part', part_id::text, 'sendError', last_error)
			FROM email_outbox WHERE conversation_id = $1 AND sent_at IS NULL AND cancelled_at IS NOT NULL
				AND last_error NOT IN ('', 'redacted', 'dropped after backup restore')
			UNION ALL
			-- A deleted mailbox takes its outbox with it. Keep failed answers visible.
			SELECT p.id, jsonb_build_object('part',p.id::text,'sendError',
                CASE WHEN EXISTS (SELECT FROM mailboxes WHERE id=c.mailbox_id AND enabled) THEN 'no recipient' ELSE 'mailbox is disabled or deleted' END)
			FROM emailable_parts p JOIN tickets k ON k.conversation_id=p.conversation_id
			JOIN conversations c ON c.id=k.conversation_id
			WHERE c.id=$1 AND k.channel='email' AND p.author_type='admin' AND p.kind<>'ticket_state' AND NOT p.redacted
			  AND NOT EXISTS (SELECT FROM email_messages WHERE part_id=p.id)
			  AND NOT EXISTS (SELECT FROM email_outbox WHERE part_id=p.id)) parts`, id).Scan(&found[0].EmailParts); err != nil {
		return err
	}
	found[0].Links, err = visibleLinks(r.Context(), s.DB, u, id, true)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, found[0])
	return nil
}

type view struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	filter
	Open int `json:"open"`
}

const viewColumns = "id::text, name, state, assignee, team, sort,ticket,coalesce(ticket_type::text,''),coalesce(ticket_state::text,'')"

func scanView(r pgx.CollectableRow) (view, error) {
	var v view
	return v, r.Scan(&v.ID, &v.Name, &v.State, &v.Assignee, &v.Team, &v.Sort, &v.Ticket, &v.TicketType, &v.TicketState)
}

type teamView struct {
	named
	Open int `json:"open"`
}

// views answers with how many conversations each view has. For a saved one it counts
// those in its state.
func (s *Service) views(w http.ResponseWriter, r *http.Request, u auth.User) error {
	ctx := r.Context()
	found, err := s.DB.Query(ctx, "SELECT "+viewColumns+" FROM inbox_views WHERE owner = $1 ORDER BY lower(name)", u.Number)
	if err != nil {
		return err
	}
	saved, err := pgx.CollectRows(found, scanView)
	if err != nil {
		return err
	}
	if found, err = s.DB.Query(ctx, "SELECT t.id::text, t.name FROM teams t JOIN team_members m ON m.team = t.id WHERE m.person = $1 ORDER BY lower(t.name)", u.Number); err != nil {
		return err
	}
	theirs, err := pgx.CollectRows(found, func(r pgx.CollectableRow) (teamView, error) {
		var t teamView
		return t, r.Scan(&t.ID, &t.Name)
	})
	if err != nil {
		return err
	}
	var mine, team, unassigned, all int
	args := &compat.Query{}
	var columns []string
	var into []any
	count := func(f filter, n *int) {
		columns, into = append(columns, "count(*) FILTER (WHERE "+f.sql(u, args)+")"), append(into, n)
	}
	count(filter{State: "open", Assignee: "me", Team: "any"}, &mine)
	count(filter{State: "open", Assignee: "any", Team: "mine"}, &team)
	count(filter{State: "open", Assignee: "none", Team: "any"}, &unassigned)
	count(filter{State: "open", Assignee: "any", Team: "any"}, &all)
	wanted := []string{"open"}
	for i := range theirs {
		count(filter{State: "open", Assignee: "any", Team: theirs[i].ID}, &theirs[i].Open)
	}
	for i := range saved {
		count(saved[i].filter, &saved[i].Open)
		wanted = append(wanted, saved[i].State)
	}
	if err := s.DB.QueryRow(ctx, "SELECT "+strings.Join(columns, ", ")+" FROM conversations c WHERE c.state = ANY ("+args.Arg(wanted)+") AND "+u.Access.ConversationsSQL("c", u.Number), args.Args...).Scan(into...); err != nil {
		return err
	}
	mentions, err := s.unseen(ctx, u)
	if err != nil {
		return err
	}
	tagRows, err := s.DB.Query(ctx, `SELECT t.id::text, t.name,
		(SELECT count(*) FROM conversation_tags ct JOIN conversations c ON c.id = ct.conversation_id
		 WHERE ct.tag_id = t.id AND c.state = 'open' AND `+u.Access.ConversationsSQL("c", u.Number)+`)
		FROM tags t ORDER BY lower(t.name), t.id`)
	if err != nil {
		return err
	}
	tagViews, err := pgx.CollectRows(tagRows, func(r pgx.CollectableRow) (teamView, error) {
		var tv teamView
		return tv, r.Scan(&tv.ID, &tv.Name, &tv.Open)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"mentions": mentions, "mine": mine, "myTeams": team, "unassigned": unassigned, "all": all,
		"teams": append([]teamView{}, theirs...), "saved": append([]view{}, saved...), "tags": append([]teamView{}, tagViews...)})
	return nil
}

var errView = httpapi.Fail(http.StatusNotFound, "There is no such view.")

// saveView keeps a new view, or changes the one in the path. Everyone has their own.
func (s *Service) saveView(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name string `json:"name"`
		filter
	}](w, r)
	if err != nil {
		return err
	}
	wrong := map[string]string{}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestViewName {
		wrong["name"] = fmt.Sprintf("It can have at most %d characters.", longestViewName)
	}
	body.check(wrong)
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}
	ctx, status := r.Context(), http.StatusOK
	var saved view
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var found pgx.Rows
		var err error
		if r.PathValue("id") == "" {
			status = http.StatusCreated
			// One at a time for each person, so that the limit holds.
			var n int
			if _, err := tx.Exec(ctx, "SELECT FROM users WHERE number = $1 FOR NO KEY UPDATE", u.Number); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM inbox_views WHERE owner = $1", u.Number).Scan(&n); err != nil {
				return err
			}
			if n >= mostViews {
				return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d saved views.", mostViews))
			}
			found, err = tx.Query(ctx, "INSERT INTO inbox_views (owner, name, state, assignee, team, sort,ticket,ticket_type,ticket_state) VALUES ($1, $2, $3, $4, $5, $6,$7,nullif($8,'')::bigint,nullif($9,'')::bigint) RETURNING "+viewColumns,
				u.Number, name, body.State, body.Assignee, body.Team, body.Sort, body.Ticket, body.TicketType, body.TicketState)
		} else {
			id, _ := httpapi.ParseID(r.PathValue("id"))
			found, err = tx.Query(ctx, "UPDATE inbox_views SET name = $3, state = $4, assignee = $5, team = $6, sort = $7,ticket=$8,ticket_type=nullif($9,'')::bigint,ticket_state=nullif($10,'')::bigint WHERE owner = $1 AND id = $2 RETURNING "+viewColumns,
				u.Number, id, name, body.State, body.Assignee, body.Team, body.Sort, body.Ticket, body.TicketType, body.TicketState)
		}
		if err != nil {
			return err
		}
		if saved, err = pgx.CollectExactlyOneRow(found, scanView); errors.Is(err, pgx.ErrNoRows) {
			return errView
		} else if err != nil {
			return err
		}
		args := &compat.Query{}
		condition := saved.sql(u, args)
		return tx.QueryRow(ctx, "SELECT count(*) FROM conversations c WHERE "+condition+" AND "+u.Access.ConversationsSQL("c", u.Number), args.Args...).Scan(&saved.Open)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return httpapi.Fail(400, "Choose an existing ticket type and state.")
	}
	if errors.As(err, &pg) && pg.ConstraintName == "inbox_views_name" {
		return httpapi.Fail(http.StatusConflict, "Another view of yours has this name.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, status, saved)
	return nil
}

func (s *Service) deleteView(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, _ := httpapi.ParseID(r.PathValue("id"))
	tag, err := s.DB.Exec(r.Context(), "DELETE FROM inbox_views WHERE owner = $1 AND id = $2", u.Number, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errView
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
