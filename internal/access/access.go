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
	WriteSharedReplies  Permission = "write_shared_replies"
	ExportContacts      Permission = "export_contacts"
	SeeTeammateNumbers  Permission = "see_teammate_numbers"
	WriteHelpCenter     Permission = "write_help_center"
)

// Permissions are all there are.
var Permissions = []Permission{WriteConversations, DeleteConversations, SeeContacts, WriteContacts, DeleteContacts, WriteSharedReplies, ExportContacts, SeeTeammateNumbers, WriteHelpCenter}

// needs are permissions that make no sense without another.
var needs = map[Permission]Permission{WriteContacts: SeeContacts, DeleteContacts: SeeContacts, WriteSharedReplies: WriteConversations, ExportContacts: SeeContacts}

// Which conversations someone sees.
const (
	All  = "all"
	Team = "team" // theirs, those of their teams, and those that have neither
	Own  = "own"  // theirs, and those that nobody has, unless they are in another team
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
	if r.Conversations != All && r.Conversations != Team && r.Conversations != Own && r.Conversations != None {
		wrong["conversations"] = "It must be one of: all, team, own, none."
	}
	for _, p := range r.Permissions {
		if !slices.Contains(Permissions, p) {
			wrong["permissions"] = fmt.Sprintf("There is no permission %q.", p)
		} else if needed, ok := needs[p]; ok && !r.has(needed) {
			wrong["permissions"] = fmt.Sprintf("%s also needs %s.", p, needed)
		} else if r.Conversations == None && (p == WriteConversations || p == DeleteConversations || p == SeeTeammateNumbers) {
			wrong["permissions"] = fmt.Sprintf("%s needs conversations that someone sees.", p)
		} else if r.Conversations != All && p == ExportContacts {
			// An export would be incomplete, or show what they may not see.
			wrong["permissions"] = fmt.Sprintf("%s needs all conversations.", p)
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
	WriteSharedReplies:  "Your role doesn't let you change shared replies.",
	ExportContacts:      "Your role doesn't let you export contacts.",
	SeeTeammateNumbers:  "Your role doesn't let you see numbers about single teammates.",
	WriteHelpCenter:     "Your role doesn't let you write or publish help articles.",
}

// May says whether someone has the permission.
func (r Rights) May(p Permission) bool { return r.has(p) }

// Need returns an error without the permission.
func (r Rights) Need(p Permission) error {
	if r.has(p) {
		return nil
	}
	return httpapi.Fail(http.StatusForbidden, refusals[p])
}

// NeedConversations returns an error for someone who never sees a conversation.
func (r Rights) NeedConversations() error {
	if r.Conversations == All || r.Conversations == Team || r.Conversations == Own {
		return nil
	}
	return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you see conversations.")
}

// ConversationsSQL is the condition for the conversations that person sees. c is the name
// of the table there. This is the only place that knows the rule.
func (r Rights) ConversationsSQL(c string, person int64) string {
	theirs := fmt.Sprintf("%s.team IN (SELECT m.team FROM team_members m WHERE m.person = %d)", c, person)
	switch r.Conversations {
	case All:
		return "true"
	case Team:
		return fmt.Sprintf("(%[1]s.assignee = %[2]d OR (%[1]s.assignee IS NULL AND %[1]s.team IS NULL) OR %[3]s)", c, person, theirs)
	case Own:
		return fmt.Sprintf("(%[1]s.assignee = %[2]d OR (%[1]s.assignee IS NULL AND (%[1]s.team IS NULL OR %[3]s)))", c, person, theirs)
	}
	return "false"
}
