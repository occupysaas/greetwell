package contacts

import (
	"net/http"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
)

// searchable are the fields that a search can use. Others of Intercom's are
// refused, because we don't fill them yet.
var searchable = map[string]compat.SearchField{
	"id":                       {Column: "c.id", Kind: compat.Text, Lower: true},
	"role":                     {Column: "c.role", Kind: compat.Text, Lower: true},
	"name":                     {Column: "c.name", Kind: compat.Text},
	"avatar":                   {Column: "c.avatar_url", Kind: compat.Text},
	"owner_id":                 {Column: "c.owner", Kind: compat.Number},
	"email":                    {Column: "c.email", Kind: compat.Text, Lower: true},
	"email_domain":             {Column: "split_part(c.email, '@', 2)", Kind: compat.Text, Lower: true},
	"phone":                    {Column: "c.phone", Kind: compat.Text},
	"external_id":              {Column: "c.external_id", Kind: compat.Text},
	"created_at":               {Column: "c.created_at", Kind: compat.Date},
	"updated_at":               {Column: "c.updated_at", Kind: compat.Date},
	"signed_up_at":             {Column: "c.signed_up_at", Kind: compat.Date},
	"last_seen_at":             {Column: "c.last_seen_at", Kind: compat.Date},
	"unsubscribed_from_emails": {Column: "c.unsubscribed_from_emails", Kind: compat.Boolean},
	"marked_email_as_spam":     {Column: "c.marked_email_as_spam", Kind: compat.Boolean},
	"has_hard_bounced":         {Column: "c.has_hard_bounced", Kind: compat.Boolean},
}

func (s *Service) searchContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	condition, args, p, err := compat.ReadSearch(w, r, searchable, 50)
	if err != nil {
		return err
	}
	return s.people(w, r, p, "NOT c.archived AND "+condition, args...)
}
