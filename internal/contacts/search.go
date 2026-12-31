package contacts

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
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

// expandSegmentFilters rewrites segment_id leaf nodes into their live segment query AST.
func (s *Service) expandSegmentFilters(ctx context.Context, f compat.Filter, depth int) (compat.Filter, error) {
	if depth > 2 {
		return f, nil
	}
	if f.Operator == "AND" || f.Operator == "OR" {
		var parts []compat.Filter
		if err := json.Unmarshal(f.Value, &parts); err != nil {
			return f, nil
		}
		for i, part := range parts {
			expanded, err := s.expandSegmentFilters(ctx, part, depth+1)
			if err != nil {
				return f, err
			}
			parts[i] = expanded
		}
		raw, _ := json.Marshal(parts)
		f.Value = raw
		return f, nil
	}
	if f.Field != "segment_id" {
		return f, nil
	}
	if f.Operator != "=" {
		return f, compat.WrongQuery("segment_id only supports the operator =.")
	}
	var segID string
	if err := json.Unmarshal(f.Value, &segID); err != nil || segID == "" {
		return f, compat.WrongQuery("The value of segment_id must be a segment id.")
	}
	rows, err := s.DB.Query(ctx, "SELECT "+segmentColumns+" FROM segments WHERE id = $1 AND model = 'contact'", segID)
	if err != nil {
		return f, err
	}
	seg, err := pgxCollectSegment(rows)
	if err != nil {
		return f, err
	}
	var inner compat.Filter
	if err := json.Unmarshal(seg.query, &inner); err != nil {
		return f, compat.WrongQuery("Segment has an invalid query.")
	}
	if seg.personType == "user" {
		roleVal, _ := json.Marshal("user")
		parts, _ := json.Marshal([]compat.Filter{
			{Field: "role", Operator: "=", Value: roleVal},
			inner,
		})
		return compat.Filter{Operator: "AND", Value: parts}, nil
	}
	return inner, nil
}

func (s *Service) searchContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	p := compat.Part{Size: 50, Page: 1}
	body, err := httpapi.ReadKnown[struct {
		Query      *compat.Filter `json:"query"`
		Pagination *struct {
			PerPage       *int   `json:"per_page"`
			StartingAfter string `json:"starting_after"`
		} `json:"pagination"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Query == nil {
		return compat.WrongQuery("It is missing.")
	}
	expanded, err := s.expandSegmentFilters(r.Context(), *body.Query, 0)
	if err != nil {
		return err
	}
	defs, err := LoadAttributes(r.Context(), s.DB, "contact")
	if err != nil {
		return err
	}
	fields := contactSegmentFields()
	q := &compat.Query{
		Fields: fields,
		Lookup: func(q *compat.Query, name string) (compat.SearchField, bool) {
			return AttributeSearchField(defs, "c", name, q)
		},
	}
	condition, err := q.Compile(expanded)
	if err != nil {
		return err
	}
	if body.Pagination != nil {
		if n := body.Pagination.PerPage; n != nil {
			p.Size = *n
		}
		if p.Size < 1 || p.Size > compat.LargestPage {
			return httpapi.Invalid(map[string]string{"pagination": "per_page must be a whole number from 1 to 150."})
		}
		if after := body.Pagination.StartingAfter; after != "" {
			if p.After = p.Cursor(after); p.After == 0 {
				return httpapi.Invalid(map[string]string{"pagination": "Use the starting_after from the answer before."})
			}
		}
	}
	return s.people(w, r, p, "NOT c.archived AND ("+condition+")", q.Args...)
}
