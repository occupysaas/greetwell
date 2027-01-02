// Package audit keeps the log of who exported, deleted or changed access. Whoever makes such a
// change writes the entry in the same transaction, so both happen or neither. An entry never
// has text or names of customers, passwords or tokens.
package audit

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// An Action is what happened.
type Action string

const (
	TicketTypeAdded    Action = "ticket_type_added"
	TicketTypeChanged  Action = "ticket_type_changed"
	TicketFieldAdded   Action = "ticket_field_added"
	TicketFieldChanged Action = "ticket_field_changed"
	TicketStateAdded   Action = "ticket_state_added"
	TicketStateChanged Action = "ticket_state_changed"

	ContactExported      Action = "contact_exported"
	ContactDeleted       Action = "contact_deleted"
	ContactMerged        Action = "contact_merged"
	ConversationDeleted  Action = "conversation_deleted"
	ConversationsExpired Action = "conversations_expired"
	TextRedacted         Action = "text_redacted"
	CompanyDeleted       Action = "company_deleted"

	PersonAdded   Action = "person_added"
	PersonChanged Action = "person_changed"
	RoleAdded     Action = "role_added"
	RoleChanged   Action = "role_changed"
	RoleDeleted   Action = "role_deleted"
	TeamAdded     Action = "team_added"
	TeamChanged   Action = "team_changed"
	TeamDeleted   Action = "team_deleted"
	TokenCreated  Action = "token_created"
	TokenDeleted  Action = "token_deleted"

	RetentionChanged    Action = "retention_changed"
	NetworkBlocked      Action = "network_blocked"
	NetworkUnblocked    Action = "network_unblocked"
	WidgetChanged       Action = "widget_changed"
	WidgetSecretCreated Action = "widget_secret_created"
	WidgetSecretDeleted Action = "widget_secret_deleted"
	MailboxAdded        Action = "mailbox_added"
	MailboxChanged      Action = "mailbox_changed"
	MailboxDeleted      Action = "mailbox_deleted"
)

// kinds are what one can narrow the log down to.
var kinds = map[string][]Action{
	"data":     {ContactExported, ContactDeleted, ContactMerged, ConversationDeleted, ConversationsExpired, TextRedacted, CompanyDeleted},
	"access":   {NetworkBlocked, NetworkUnblocked, PersonAdded, PersonChanged, RoleAdded, RoleChanged, RoleDeleted, TeamAdded, TeamChanged, TeamDeleted, TokenCreated, TokenDeleted},
	"settings": {TicketTypeAdded, TicketTypeChanged, TicketFieldAdded, TicketFieldChanged, TicketStateAdded, TicketStateChanged, RetentionChanged, MailboxAdded, MailboxChanged, MailboxDeleted, WidgetChanged, WidgetSecretCreated, WidgetSecretDeleted},
}

// Actor is who does something.
type Actor struct {
	Person int64
	// Token is the hash of the API token, if one was used.
	Token []byte
	// Source is command or server if it is no person.
	Source string
}

// Command and Server do things without a person.
var (
	Command = Actor{Source: "command"}
	Server  = Actor{Source: "server"}
)

// Change is one value that changed. Before or After is nil if there was or is none.
type Change struct {
	Field  string  `json:"field"`
	Before *string `json:"before"`
	After  *string `json:"after"`
}

// Changes collects what is different.
type Changes []Change

// Text adds a change of a text, if it is one.
func (c *Changes) Text(field, before, after string) {
	if before != after {
		*c = append(*c, Change{field, some(before), some(after)})
	}
}

// Flag adds a change of yes or no.
func (c *Changes) Flag(field string, before, after bool) {
	c.Text(field, strconv.FormatBool(before), strconv.FormatBool(after))
}

// Members adds who or what was removed and added in two lists.
func (c *Changes) Members(field string, before, after []string) {
	if gone, new := without(before, after), without(after, before); gone != "" || new != "" {
		*c = append(*c, Change{field, some(gone), some(new)})
	}
}

func without(all, others []string) string {
	known := map[string]bool{}
	for _, one := range others {
		known[one] = true
	}
	var left []string
	for _, one := range all {
		if !known[one] {
			left = append(left, one)
		}
	}
	return strings.Join(left, ", ")
}

func some(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// Entry is one thing that happened.
type Entry struct {
	Action Action
	// Subject is the id of what it is about.
	Subject string
	// Label is its name. It must stay empty for contacts, conversations and companies.
	Label   string
	Count   *int
	Changes Changes
}

// Record writes an entry.
func Record(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, by Actor, e Entry) error {
	source, person := by.Source, &by.Person
	if source != "" {
		person = nil
	} else if source = "app"; by.Token != nil {
		source = "token"
	}
	if e.Changes == nil {
		e.Changes = Changes{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO log (person, source, token, action, subject, label, count, changes)
		VALUES ($1, $2, (SELECT name FROM api_tokens WHERE token_hash = $3), $4, nullif($5, ''), nullif($6, ''), $7, $8)`,
		person, source, by.Token, e.Action, e.Subject, e.Label, e.Count, e.Changes)
	return err
}
