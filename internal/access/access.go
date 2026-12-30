// Package access decides what a teammate sees and does. Everything that shows or changes
// what customers wrote asks it: the API, live updates, search, exports and email.
package access

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

// A Permission allows one kind of action. Contacts include companies and notes on them.
type Permission string

const (
	WriteConversations  Permission = "write_conversations"
	DeleteConversations Permission = "delete_conversations"
	SeeContacts         Permission = "see_contacts"
	WriteContacts       Permission = "write_contacts"
	DeleteContacts      Permission = "delete_contacts"
)

// Permissions are all there are.
var Permissions = []Permission{WriteConversations, DeleteConversations, SeeContacts, WriteContacts, DeleteContacts}

// needs are permissions that make no sense without another.
var needs = map[Permission]Permission{WriteContacts: SeeContacts, DeleteContacts: SeeContacts}

// Which conversations someone sees.
const (
	All  = "all"
	Own  = "own" // theirs, and those that nobody has
	None = "none"
)

// Rights are what one person may do. The zero value allows nothing.
type Rights struct {
	Conversations string       `json:"conversations"`
	Permissions   []Permission `json:"permissions"`
}

// Everything is for administrators.
var Everything = Rights{Conversations: All, Permissions: Permissions}

// Check returns what is wrong with rights that someone chose, by field.
func (r Rights) Check() map[string]string {
	wrong := map[string]string{}
	if r.Conversations != All && r.Conversations != Own && r.Conversations != None {
		wrong["conversations"] = "It must be one of: all, own, none."
	}
	for _, p := range r.Permissions {
		if !slices.Contains(Permissions, p) {
			wrong["permissions"] = fmt.Sprintf("There is no permission %q.", p)
		} else if needed, ok := needs[p]; ok && !r.has(needed) {
			wrong["permissions"] = fmt.Sprintf("%s also needs %s.", p, needed)
		} else if r.Conversations == None && (p == WriteConversations || p == DeleteConversations) {
			wrong["permissions"] = fmt.Sprintf("%s needs conversations that someone sees.", p)
		}
	}
	return wrong
}

func (r Rights) has(p Permission) bool { return slices.Contains(r.Permissions, p) }

var refusals = map[Permission]string{
	WriteConversations:  "Your role doesn't let you write in conversations.",
	DeleteConversations: "Your role doesn't let you delete conversations.",
	SeeContacts:         "Your role doesn't let you see contacts.",
	WriteContacts:       "Your role doesn't let you change contacts.",
	DeleteContacts:      "Your role doesn't let you delete contacts.",
}

// Need returns an error without the permission.
func (r Rights) Need(p Permission) error {
	if r.has(p) {
		return nil
	}
	return httpapi.Fail(http.StatusForbidden, refusals[p])
}

// NeedConversations returns an error for someone who never sees a conversation.
func (r Rights) NeedConversations() error {
	if r.Conversations == All || r.Conversations == Own {
		return nil
	}
	return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you see conversations.")
}

// SeesConversation says whether person sees a conversation that assignee has. Without an
// assignee, nobody has it.
func (r Rights) SeesConversation(person int64, assignee *int64) bool {
	return r.Conversations == All || (r.Conversations == Own && (assignee == nil || *assignee == person))
}

// ConversationsSQL is the same as a condition. c is the name of the table there.
func (r Rights) ConversationsSQL(c string, person int64) string {
	switch r.Conversations {
	case All:
		return "true"
	case Own:
		return fmt.Sprintf("(%s.assignee IS NULL OR %s.assignee = %d)", c, c, person)
	}
	return "false"
}
