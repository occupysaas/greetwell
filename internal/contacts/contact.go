package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// person is a contact as the database has it.
type person struct {
	id, role                               string
	seq                                    int64
	externalID, email, phone, name, avatar *string
	owner                                  *int64
	unsubscribed, spam, bounced            bool
	signedUp, lastSeen                     *time.Time
	created, updated                       time.Time
	archived, blocked, emailTyped          bool
	customAttrs                            map[string]any
	companies, notes, tags                 int
	firstCompanies                         []string
	firstNotes, firstTags                  []int64
}

const personColumns = `c.id, c.seq, c.role, c.external_id, c.email, c.phone, c.name, c.avatar_url, c.owner,
	c.unsubscribed_from_emails, c.marked_email_as_spam, c.has_hard_bounced, c.signed_up_at, c.last_seen_at,
	c.created_at, c.updated_at, c.archived, c.blocked, c.email_typed, c.custom_attributes,
	(SELECT count(*) FROM contact_companies l WHERE l.contact_id = c.id),
	(SELECT count(*) FROM contact_notes n WHERE n.contact_id = c.id),
	(SELECT count(*) FROM contact_tags t WHERE t.contact_id = c.id),
	ARRAY(SELECT l.company_id FROM contact_companies l WHERE l.contact_id = c.id ORDER BY l.company_id LIMIT 10),
	ARRAY(SELECT n.id FROM contact_notes n WHERE n.contact_id = c.id ORDER BY n.id DESC LIMIT 10),
	ARRAY(SELECT t.tag_id FROM contact_tags t WHERE t.contact_id = c.id ORDER BY t.tag_id LIMIT 10)`

func scanPerson(row pgx.CollectableRow) (person, error) {
	var p person
	var rawAttrs []byte
	err := row.Scan(&p.id, &p.seq, &p.role, &p.externalID, &p.email, &p.phone, &p.name, &p.avatar, &p.owner,
		&p.unsubscribed, &p.spam, &p.bounced, &p.signedUp, &p.lastSeen, &p.created, &p.updated, &p.archived, &p.blocked, &p.emailTyped, &rawAttrs,
		&p.companies, &p.notes, &p.tags, &p.firstCompanies, &p.firstNotes, &p.firstTags)
	p.customAttrs = ParseStoredAttributes(rawAttrs)
	return p, err
}

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getPerson(ctx context.Context, db querier, condition string, args ...any) (person, error) {
	rows, err := db.Query(ctx, "SELECT "+personColumns+" FROM contacts c WHERE "+condition, args...)
	if err != nil {
		return person{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanPerson)
	if errors.Is(err, pgx.ErrNoRows) {
		return person{}, errContact
	}
	return p, err
}

type avatar struct {
	Type     string `json:"type"`
	ImageURL string `json:"image_url"`
}

type linked struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	URL  string `json:"url"`
}

type linkedList struct {
	Data       []linked `json:"data"`
	URL        string   `json:"url"`
	TotalCount int      `json:"total_count"`
	HasMore    bool     `json:"has_more"`
}

type location struct {
	Type    string  `json:"type"`
	Country *string `json:"country"`
	Region  *string `json:"region"`
	City    *string `json:"city"`
}

// contact is a person as the compatible API shows one. What we don't fill yet is
// null, false or empty: see internal/api for all fields.
type contact struct {
	Type                   string         `json:"type"`
	ID                     string         `json:"id"`
	WorkspaceID            string         `json:"workspace_id"`
	ExternalID             *string        `json:"external_id"`
	Role                   string         `json:"role"`
	Email                  string         `json:"email"`
	EmailDomain            string         `json:"email_domain"`
	Phone                  *string        `json:"phone"`
	Name                   *string        `json:"name"`
	Avatar                 *avatar        `json:"avatar"`
	OwnerID                *int64         `json:"owner_id"`
	HasHardBounced         bool           `json:"has_hard_bounced"`
	MarkedEmailAsSpam      bool           `json:"marked_email_as_spam"`
	UnsubscribedFromEmails bool           `json:"unsubscribed_from_emails"`
	CreatedAt              int64          `json:"created_at"`
	UpdatedAt              int64          `json:"updated_at"`
	SignedUpAt             *int64         `json:"signed_up_at"`
	LastSeenAt             *int64         `json:"last_seen_at"`
	LastRepliedAt          *int64         `json:"last_replied_at"`
	LastContactedAt        *int64         `json:"last_contacted_at"`
	LastEmailOpenedAt      *int64         `json:"last_email_opened_at"`
	LastEmailClickedAt     *int64         `json:"last_email_clicked_at"`
	LanguageOverride       *string        `json:"language_override"`
	Browser                *string        `json:"browser"`
	BrowserVersion         *string        `json:"browser_version"`
	BrowserLanguage        *string        `json:"browser_language"`
	OS                     *string        `json:"os"`
	AndroidAppName         *string        `json:"android_app_name"`
	AndroidAppVersion      *string        `json:"android_app_version"`
	AndroidDevice          *string        `json:"android_device"`
	AndroidOSVersion       *string        `json:"android_os_version"`
	AndroidSDKVersion      *string        `json:"android_sdk_version"`
	AndroidLastSeenAt      *int64         `json:"android_last_seen_at"`
	IOSAppName             *string        `json:"ios_app_name"`
	IOSAppVersion          *string        `json:"ios_app_version"`
	IOSDevice              *string        `json:"ios_device"`
	IOSOSVersion           *string        `json:"ios_os_version"`
	IOSSDKVersion          *string        `json:"ios_sdk_version"`
	IOSLastSeenAt          *int64         `json:"ios_last_seen_at"`
	CustomAttributes       map[string]any `json:"custom_attributes"`
	Location               location       `json:"location"`
	SocialProfiles         map[string]any `json:"social_profiles"`
	Tags                   linkedList     `json:"tags"`
	Notes                  linkedList     `json:"notes"`
	Companies              linkedList     `json:"companies"`
}

func (p person) contact() contact {
	address := "/contacts/" + p.id
	attrs := p.customAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	c := contact{
		Type: "contact", ID: p.id, WorkspaceID: compat.Workspace, ExternalID: p.externalID, Role: p.role, Phone: p.phone, Name: p.name,
		OwnerID: p.owner, HasHardBounced: p.bounced, MarkedEmailAsSpam: p.spam, UnsubscribedFromEmails: p.unsubscribed,
		CreatedAt: p.created.Unix(), UpdatedAt: p.updated.Unix(), SignedUpAt: compat.Seconds(p.signedUp), LastSeenAt: compat.Seconds(p.lastSeen),
		CustomAttributes: attrs,
		Location:         location{Type: "location"}, SocialProfiles: map[string]any{"data": []any{}},
		Tags:      linkedList{Data: []linked{}, URL: address + "/tags", TotalCount: p.tags, HasMore: p.tags > len(p.firstTags)},
		Notes:     linkedList{Data: []linked{}, URL: address + "/notes", TotalCount: p.notes, HasMore: p.notes > len(p.firstNotes)},
		Companies: linkedList{Data: []linked{}, URL: address + "/companies", TotalCount: p.companies, HasMore: p.companies > len(p.firstCompanies)},
	}
	if p.email != nil {
		c.Email = *p.email
		_, c.EmailDomain, _ = strings.Cut(*p.email, "@")
	}
	if p.avatar != nil {
		c.Avatar = &avatar{"avatar", *p.avatar}
	}
	for _, id := range p.firstTags {
		c.Tags.Data = append(c.Tags.Data, linked{"tag", fmt.Sprint(id), fmt.Sprintf("/tags/%d", id)})
	}
	for _, id := range p.firstCompanies {
		c.Companies.Data = append(c.Companies.Data, linked{"company", id, "/companies/" + id})
	}
	for _, id := range p.firstNotes {
		c.Notes.Data = append(c.Notes.Data, linked{"note", fmt.Sprint(id), fmt.Sprintf("/notes/%d", id)})
	}
	return c
}

type contactList struct {
	Type       string        `json:"type"`
	Data       []contact     `json:"data"`
	TotalCount int           `json:"total_count"`
	Pages      *compat.Pages `json:"pages"`
}

// people answers with a part of the contacts for which condition is true, newest
// first.
func (s *Service) people(w http.ResponseWriter, r *http.Request, p compat.Part, condition string, args ...any) error {
	ctx := r.Context()
	var total, before int
	n := len(args)
	err := s.DB.QueryRow(ctx, fmt.Sprintf("SELECT count(*), count(*) FILTER (WHERE $%d > 0 AND c.seq >= $%d) FROM contacts c WHERE %s", n+1, n+1, condition),
		append(slices.Clone(args), p.After)...).Scan(&total, &before)
	if err != nil {
		return err
	}
	offset := 0
	if p.After == 0 {
		offset = (p.Page - 1) * p.Size
		before = offset
	}
	rows, err := s.DB.Query(ctx, fmt.Sprintf(`SELECT %s FROM contacts c WHERE %s AND ($%d = 0 OR c.seq < $%d) ORDER BY c.seq DESC LIMIT $%d OFFSET $%d`,
		personColumns, condition, n+1, n+1, n+2, n+3), append(slices.Clone(args), p.After, p.Size, offset)...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, scanPerson)
	if err != nil {
		return err
	}
	out := contactList{Type: "list", Data: []contact{}, TotalCount: total}
	var last int64
	for _, p := range found {
		out.Data = append(out.Data, p.contact())
		last = p.seq
	}
	out.Pages = p.Pages(total, before, len(found), last)
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) listContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 10)
	if err := q.Err(); err != nil {
		return err
	}
	return s.people(w, r, p, "NOT c.archived")
}

func (s *Service) showContact(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	return s.show(w, r, "c.id = $1", r.PathValue("contact_id"))
}

// showByExternalID only finds users, as the description says.
func (s *Service) showByExternalID(w http.ResponseWriter, r *http.Request, externalID string) error {
	return s.show(w, r, "c.external_id = $1 AND c.role = 'user'", externalID)
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, condition string, args ...any) error {
	p, err := getPerson(r.Context(), s.DB, condition, args...)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, p.contact())
	return nil
}

type contactRequest struct {
	Role                   compat.Field[string] `json:"role"`
	ExternalID             compat.Field[string] `json:"external_id"`
	Email                  compat.Field[string] `json:"email"`
	Phone                  compat.Field[string] `json:"phone"`
	Name                   compat.Field[string] `json:"name"`
	Avatar                 compat.Field[string] `json:"avatar"`
	SignedUpAt             compat.Field[int64]  `json:"signed_up_at"`
	LastSeenAt             compat.Field[int64]  `json:"last_seen_at"`
	OwnerID                compat.Field[int64]  `json:"owner_id"`
	UnsubscribedFromEmails compat.Field[bool]   `json:"unsubscribed_from_emails"`
	CustomAttributes       json.RawMessage      `json:"custom_attributes"`
}

// apply changes p as the request says, and checks the values.
func (c contactRequest) apply(ctx context.Context, tx pgx.Tx, p *person) error {
	wrong := compat.Problems{}
	if c.Role.Sent {
		if c.Role.Value == nil || (*c.Role.Value != "lead" && *c.Role.Value != "user") {
			wrong["role"] = "It must be one of: user, lead."
		} else {
			p.role = *c.Role.Value
		}
	}
	wrong.Text("external_id", c.ExternalID, compat.ShortText, &p.externalID)
	old := p.email
	wrong.Email("email", c.Email, &p.email)
	if old != nil && (p.email == nil || *old != *p.email) {
		p.emailTyped = false
	}
	wrong.Text("phone", c.Phone, compat.ShortText, &p.phone)
	wrong.Text("name", c.Name, compat.ShortText, &p.name)
	wrong.Link("avatar", c.Avatar, &p.avatar)
	wrong.Time("signed_up_at", c.SignedUpAt, &p.signedUp)
	wrong.Time("last_seen_at", c.LastSeenAt, &p.lastSeen)
	wrong.Flag(c.UnsubscribedFromEmails, &p.unsubscribed)
	attrs, changed, err := ValidateAttributes(ctx, tx, "contact", c.CustomAttributes, p.customAttrs, wrong)
	if err != nil {
		return err
	}
	if changed {
		p.customAttrs = attrs
	}
	if c.OwnerID.Sent {
		p.owner = c.OwnerID.Value
		if p.owner != nil {
			var known bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE number = $1 AND active)", *p.owner).Scan(&known); err != nil {
				return err
			}
			if !known {
				wrong["owner_id"] = "There is no such teammate."
			}
		}
	}
	return wrong.Err()
}

// unique refuses a person that is already there: see the design of C1. It locks
// the address and external id, so that two requests can't both pass.
func unique(ctx context.Context, tx pgx.Tx, p *person) error {
	var keys []string
	if p.externalID != nil {
		keys = append(keys, "contact external_id "+*p.externalID)
	}
	if p.role == "user" && p.email != nil {
		keys = append(keys, "contact email "+*p.email)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", key); err != nil {
			return err
		}
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM contacts WHERE id <> $1 AND (external_id = $2
		OR ($3 = 'user' AND $2::text IS NULL AND role = 'user' AND email = $4)) ORDER BY seq LIMIT 1`,
		p.id, p.externalID, p.role, p.email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &httpapi.Error{Status: http.StatusConflict, Code: "conflict", Message: "There is already a contact with these details. Its id is " + id + "."}
}

// store writes p, which is new or was locked before.
func store(ctx context.Context, tx pgx.Tx, p *person) error {
	if err := unique(ctx, tx, p); err != nil {
		return err
	}
	attrs := p.customAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	rawAttrs, err := json.Marshal(attrs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO contacts (id, role, external_id, email, phone, name, avatar_url, owner, unsubscribed_from_emails, signed_up_at, last_seen_at, custom_attributes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (id) DO UPDATE SET role = $2, external_id = $3, email = $4, phone = $5, name = $6, avatar_url = $7, owner = $8,
			unsubscribed_from_emails = $9, signed_up_at = $10, last_seen_at = $11, custom_attributes = $12, email_typed = $13, updated_at = now()`,
		p.id, p.role, p.externalID, p.email, p.phone, p.name, p.avatar, p.owner, p.unsubscribed, p.signedUp, p.lastSeen, rawAttrs, p.emailTyped)
	if err != nil {
		return err
	}
	if p.role == "user" {
		if _, err := tx.Exec(ctx, "DELETE FROM visitor_networks WHERE contact_id=$1", p.id); err != nil {
			return err
		}
	}
	return invalidateSegmentCounts(ctx, tx, "contact")
}

func (s *Service) createContact(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[contactRequest](w, r)
	if err != nil {
		return err
	}
	if !body.Role.Sent && !body.Email.Sent && !body.ExternalID.Sent {
		return httpapi.Invalid(map[string]string{"email": "Send an email, an external_id or a role."})
	}
	p := person{id: compat.NewID(), role: "user"}
	return s.change(w, r, &p, func(ctx context.Context, tx pgx.Tx) error {
		if err := body.apply(ctx, tx, &p); err != nil {
			return err
		}
		return store(ctx, tx, &p)
	})
}

func (s *Service) updateContact(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[contactRequest](w, r)
	if err != nil {
		return err
	}
	var p person
	return s.change(w, r, &p, func(ctx context.Context, tx pgx.Tx) error {
		if p, err = getPerson(ctx, tx, "c.id = $1 FOR UPDATE", r.PathValue("contact_id")); err != nil {
			return err
		}
		if err := body.apply(ctx, tx, &p); err != nil {
			return err
		}
		return store(ctx, tx, &p)
	})
}

// change runs do in a transaction and answers with the contact p after it.
func (s *Service) change(w http.ResponseWriter, r *http.Request, p *person, do func(context.Context, pgx.Tx) error) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := do(ctx, tx); err != nil {
			return err
		}
		var err error
		*p, err = getPerson(ctx, tx, "c.id = $1", p.id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, p.contact())
	return nil
}

// TypeAddress records a delivery address without making it proof of identity.
func TypeAddress(ctx context.Context, tx pgx.Tx, contact, email string) error {
	wrong := compat.Problems{}
	var address *string
	wrong.Email("email", compat.Field[string]{Sent: true, Value: &email}, &address)
	if address == nil {
		wrong["email"] = "Send an email address."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	if err := lockConversations(ctx, tx, contact); err != nil {
		return err
	}
	p, err := getPerson(ctx, tx, "c.id = $1 FOR UPDATE", contact)
	if err != nil {
		return err
	}
	if p.role != "lead" || (p.email != nil && !p.emailTyped) {
		return &httpapi.Error{Status: http.StatusConflict, Code: "address_set", Message: "The address is already set."}
	}
	if _, err = tx.Exec(ctx, `UPDATE contacts SET email = $2, email_typed = true, has_hard_bounced = false, updated_at = now() WHERE id = $1`, contact, address); err != nil {
		return err
	}
	return invalidateSegmentCounts(ctx, tx, "contact")
}

func NewVisitor(ctx context.Context, tx pgx.Tx) (string, error) {
	p := person{id: compat.NewID(), role: "lead"}
	return p.id, store(ctx, tx, &p)
}

// SignedIn matches only the id the site vouched for, never an email address.
func SignedIn(ctx context.Context, tx pgx.Tx, externalID string, email, name *string) (string, error) {
	const find = "c.external_id = $1 FOR UPDATE"
	p, err := getPerson(ctx, tx, find, externalID)
	if err == errContact {
		p = person{id: compat.NewID(), role: "user", externalID: &externalID, email: email, name: name}
		// Release the advisory locks before taking the row lock if another tab won.
		err = pgx.BeginFunc(ctx, tx, func(create pgx.Tx) error {
			return store(ctx, create, &p)
		})
		var conflict *httpapi.Error
		if !errors.As(err, &conflict) || conflict.Code != "conflict" {
			return p.id, err
		}
		p, err = getPerson(ctx, tx, find, externalID)
	}
	if err != nil {
		return "", err
	}
	if p.blocked {
		return "", httpapi.Fail(http.StatusForbidden, "blocked")
	}
	changed := p.role != "user"
	p.role = "user"
	if email != nil && (p.emailTyped || p.email == nil || *email != *p.email) {
		p.email, p.emailTyped, changed = email, false, true
	}
	if name != nil && (p.name == nil || *name != *p.name) {
		p.name, changed = name, true
	}
	if changed {
		err = store(ctx, tx, &p)
	}
	return p.id, err
}

// mergeContact moves everything of a lead to a user, and removes the lead.
func (s *Service) mergeContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		From string `json:"from"`
		Into string `json:"into"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	if body.From == "" {
		wrong["from"] = "It is missing."
	}
	if body.Into == "" {
		wrong["into"] = "It is missing."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	var into person
	return s.change(w, r, &into, func(ctx context.Context, tx pgx.Tx) error {
		into.id = body.Into
		return Merge(ctx, tx, body.From, body.Into, true, u.Actor())
	})
}

// Merge moves a lead to a user. Only a teammate can fill in missing details.
func Merge(ctx context.Context, tx pgx.Tx, fromID, intoID string, fillDetails bool, by audit.Actor) error {
	if err := lockConversations(ctx, tx, fromID, intoID); err != nil {
		return err
	}
	// In one order, so that two merges don't wait for each other.
	if _, err := tx.Exec(ctx, "SELECT FROM contacts WHERE id IN ($1, $2) ORDER BY id FOR UPDATE", fromID, intoID); err != nil {
		return err
	}
	from, err := getPerson(ctx, tx, "c.id = $1", fromID)
	if !fillDetails && err == errContact {
		return nil
	}
	if err != nil {
		return err
	}
	into, err := getPerson(ctx, tx, "c.id = $1", intoID)
	if err != nil {
		return err
	}

	if !fillDetails {
		if into.blocked {
			return httpapi.Fail(http.StatusForbidden, "blocked")
		}
		if from.blocked || from.role != "lead" {
			return nil
		}
	}
	wrong := compat.Problems{}
	if from.role != "lead" {
		wrong["from"] = "It must be a lead."
	}
	if into.role != "user" {
		wrong["into"] = "It must be a user."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	batch := &pgx.Batch{}
	batch.Queue("UPDATE contact_notes SET contact_id = $2 WHERE contact_id = $1", from.id, into.id)
	batch.Queue("INSERT INTO contact_companies SELECT $2, company_id FROM contact_companies WHERE contact_id = $1 ON CONFLICT DO NOTHING", from.id, into.id)
	batch.Queue("INSERT INTO contact_tags (contact_id, tag_id, applied_at, applied_by) SELECT $2, tag_id, applied_at, applied_by FROM contact_tags WHERE contact_id = $1 ON CONFLICT DO NOTHING", from.id, into.id)
	batch.Queue("UPDATE conversation_parts SET contact_id = $2 WHERE contact_id = $1", from.id, into.id)
	batch.Queue(`INSERT INTO conversation_contacts (conversation_id, contact_id, added_at, seen_part, seen_at)
		SELECT conversation_id, $2, added_at, seen_part, seen_at FROM conversation_contacts WHERE contact_id = $1
		ON CONFLICT (conversation_id, contact_id) DO UPDATE SET seen_part = excluded.seen_part, seen_at = excluded.seen_at
		WHERE excluded.seen_part > coalesce(conversation_contacts.seen_part, 0)`, from.id, into.id)
	batch.Queue(`INSERT INTO widget_messages (contact_id, sent_id, part_id)
		SELECT $2, sent_id, part_id FROM widget_messages WHERE contact_id = $1 ON CONFLICT DO NOTHING`, from.id, into.id)
	batch.Queue("DELETE FROM conversation_contacts WHERE contact_id = $1", from.id)
	batch.Queue("UPDATE merged_contacts SET into_id = $2 WHERE into_id = $1", from.id, into.id)
	batch.Queue("INSERT INTO merged_contacts (id, into_id) VALUES ($1, $2)", from.id, into.id)
	batch.Queue("DELETE FROM contacts WHERE id = $1", from.id)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	if fillDetails {
		fill(&into.externalID, from.externalID)
		if into.email == nil {
			into.email, into.emailTyped = from.email, from.emailTyped
		}
		fill(&into.phone, from.phone)
		fill(&into.name, from.name)
		fill(&into.avatar, from.avatar)
		fill(&into.owner, from.owner)
		fill(&into.signedUp, from.signedUp)
		if into.lastSeen == nil || (from.lastSeen != nil && from.lastSeen.After(*into.lastSeen)) {
			into.lastSeen = from.lastSeen
		}
		// Whoever said no to email once must not get it again.
		into.unsubscribed = into.unsubscribed || from.unsubscribed
		// Fill custom attributes missing on into, preserving into's own values.
		if into.customAttrs == nil {
			into.customAttrs = map[string]any{}
		}
		for k, v := range from.customAttrs {
			if _, exists := into.customAttrs[k]; !exists {
				into.customAttrs[k] = v
			}
		}
		if err := store(ctx, tx, &into); err != nil {
			return err
		}
	} else if err := invalidateSegmentCounts(ctx, tx, "contact"); err != nil {
		return err
	}
	e := audit.Entry{Action: audit.ContactMerged, Subject: into.id}
	e.Changes.Text("merged", from.id, "")
	return audit.Record(ctx, tx, by, e)
}

func fill[T any](to **T, from *T) {
	if *to == nil {
		*to = from
	}
}

// reference is the short form of a contact in some answers.
type reference struct {
	Type       string  `json:"type"`
	ID         string  `json:"id"`
	ExternalID *string `json:"external_id"`
	Archived   *bool   `json:"archived,omitempty"`
	Blocked    *bool   `json:"blocked,omitempty"`
	Deleted    *bool   `json:"deleted,omitempty"`
}

// mark sets the column archived or blocked.
func (s *Service) mark(column string, on bool) handler {
	return func(w http.ResponseWriter, r *http.Request, _ auth.User) error {
		out := reference{Type: "contact"}
		err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
			err := tx.QueryRow(r.Context(), "UPDATE contacts SET "+column+" = $2, updated_at = now() WHERE id = $1 RETURNING id, external_id",
				r.PathValue("contact_id"), on).Scan(&out.ID, &out.ExternalID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errContact
			}
			if err != nil {
				return err
			}
			return invalidateSegmentCounts(r.Context(), tx, "contact")
		})
		if err != nil {
			return err
		}
		if column == "archived" {
			out.Archived = &on
		} else {
			out.Blocked = &on
		}
		httpapi.JSON(w, http.StatusOK, out)
		return nil
	}
}

// lockConversations locks the conversations of contacts. A reply also locks the
// conversation before the contact, so neither waits for the other in a circle.
func lockConversations(ctx context.Context, tx pgx.Tx, contacts ...string) error {
	_, err := tx.Exec(ctx, "SELECT FROM conversations WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = ANY ($1) UNION SELECT conversation_id FROM conversation_parts WHERE contact_id = ANY ($1)) ORDER BY id FOR UPDATE", contacts)
	return err
}
