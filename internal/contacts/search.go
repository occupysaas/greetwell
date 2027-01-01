package contacts

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
)

// searchable are the built-in fields that a contact search can use.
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

// inSegment answers segment_id with the condition of the segment. It isn't written into the
// query as filters, because a segment can have as many levels as a query.
func (s *Service) inSegment(ctx context.Context) func(*compat.Query, compat.Filter) (string, bool, error) {
	return func(q *compat.Query, f compat.Filter) (string, bool, error) {
		if f.Field != "segment_id" {
			return "", false, nil
		}
		if f.Operator != "=" {
			return "", true, compat.WrongQuery("segment_id only supports the operator =.")
		}
		var id string
		if err := json.Unmarshal(f.Value, &id); err != nil || id == "" {
			return "", true, compat.WrongQuery("The value of segment_id must be a segment id.")
		}
		condition, err := s.segmentConditionInto(ctx, "contact", id, q)
		return "(" + condition + ")", true, err
	}
}

func (s *Service) searchContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	defs, err := LoadAttributes(r.Context(), s.DB, "contact")
	if err != nil {
		return err
	}
	fields := contactSegmentFields()
	// The app can still search typed addresses. API callers cannot identify a contact by one.
	for _, name := range []string{"email", "email_domain"} {
		f := fields[name]
		f.Column = "(CASE WHEN NOT c.email_typed THEN " + f.Column + " END)"
		fields[name] = f
	}
	q := &compat.Query{Fields: fields, Ready: s.inSegment(r.Context()), Lookup: func(q *compat.Query, name string) (compat.SearchField, bool) {
		return AttributeSearchField(defs, "c", name, q)
	}}
	condition, p, err := compat.ReadSearch(w, r, q, 50)
	if err != nil {
		return err
	}
	return s.people(w, r, p, "NOT c.archived AND "+condition, q.Args...)
}
