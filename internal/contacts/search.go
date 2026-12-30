package contacts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type kind int

const (
	text kind = iota
	number
	date
	boolean
)

type searchField struct {
	column string
	kind   kind
	// lower is true if the column has no upper case, so that its index works.
	lower bool
}

// searchable are the fields that a search can use. Others of Intercom's are
// refused, because we don't fill them yet.
var searchable = map[string]searchField{
	"id":                       {"c.id", text, true},
	"role":                     {"c.role", text, true},
	"name":                     {"c.name", text, false},
	"avatar":                   {"c.avatar_url", text, false},
	"owner_id":                 {"c.owner", number, false},
	"email":                    {"c.email", text, true},
	"email_domain":             {"split_part(c.email, '@', 2)", text, true},
	"phone":                    {"c.phone", text, false},
	"external_id":              {"c.external_id", text, false},
	"created_at":               {"c.created_at", date, false},
	"updated_at":               {"c.updated_at", date, false},
	"signed_up_at":             {"c.signed_up_at", date, false},
	"last_seen_at":             {"c.last_seen_at", date, false},
	"unsubscribed_from_emails": {"c.unsubscribed_from_emails", boolean, false},
	"marked_email_as_spam":     {"c.marked_email_as_spam", boolean, false},
	"has_hard_bounced":         {"c.has_hard_bounced", boolean, false},
}

const (
	mostFilters = 15
	mostLevels  = 2
)

// filter is one condition, or a group of them if the operator is AND or OR.
type filter struct {
	Field    string          `json:"field"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
}

// query collects the values of a search. They never become a part of the SQL.
type query struct{ args []any }

func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return "$" + strconv.Itoa(len(q.args))
}

func wrongQuery(format string, args ...any) error {
	return httpapi.Invalid(map[string]string{"query": fmt.Sprintf(format, args...)})
}

// condition writes f as SQL. level is how many groups it is in.
func (q *query) condition(f filter, level int) (string, error) {
	if f.Operator != "AND" && f.Operator != "OR" {
		return q.compare(f)
	}
	if f.Field != "" {
		return "", wrongQuery("AND and OR have no field.")
	}
	if level == mostLevels {
		return "", wrongQuery("Groups can be at most %d levels deep.", mostLevels)
	}
	var parts []filter
	if json.Unmarshal(f.Value, &parts) != nil || len(parts) == 0 {
		return "", wrongQuery("The value of %s must be a list of filters.", f.Operator)
	}
	if len(parts) > mostFilters {
		return "", wrongQuery("A group can have at most %d filters.", mostFilters)
	}
	all := make([]string, len(parts))
	for i, part := range parts {
		var err error
		if all[i], err = q.condition(part, level+1); err != nil {
			return "", err
		}
	}
	return "(" + strings.Join(all, " "+f.Operator+" ") + ")", nil
}

func (q *query) compare(f filter) (string, error) {
	field, ok := searchable[f.Field]
	if !ok {
		return "", wrongQuery("Searching by %q isn't supported.", f.Field)
	}
	refused := wrongQuery("%s doesn't work with the operator %q.", f.Field, f.Operator)
	if string(f.Value) == "null" || len(f.Value) == 0 {
		switch f.Operator {
		case "=":
			return field.column + " IS NULL", nil
		case "!=":
			return field.column + " IS NOT NULL", nil
		}
		return "", refused
	}
	if field.kind == date {
		return q.compareDate(f, field, refused)
	}
	column := field.column
	if field.kind == text && !field.lower {
		column = "lower(" + column + ")"
	}
	switch f.Operator {
	case "IN", "NIN":
		var raw []json.RawMessage
		if json.Unmarshal(f.Value, &raw) != nil {
			return "", wrongQuery("The value of %s must be a list.", f.Operator)
		}
		// Without values nothing is in the list.
		found := "false"
		if len(raw) > 0 {
			values := make([]string, len(raw))
			for i, one := range raw {
				value, err := q.value(f.Field, field.kind, one)
				if err != nil {
					return "", err
				}
				values[i] = value
			}
			found = "coalesce(" + column + " IN (" + strings.Join(values, ", ") + "), false)"
		}
		if f.Operator == "NIN" {
			return "NOT " + found, nil
		}
		return found, nil
	case "=", "!=":
		value, err := q.value(f.Field, field.kind, f.Value)
		if err != nil {
			return "", err
		}
		if f.Operator == "=" {
			// Not with coalesce, which an index can't use.
			return "(" + column + " = " + value + ")", nil
		}
		return "(" + column + " IS DISTINCT FROM " + value + ")", nil
	case "<", ">", "<=", ">=":
		if field.kind != number {
			return "", refused
		}
		value, err := q.value(f.Field, field.kind, f.Value)
		return "(" + column + " " + f.Operator + " " + value + ")", err
	case "~", "!~", "^", "$":
		var value string
		if field.kind != text {
			return "", refused
		}
		if json.Unmarshal(f.Value, &value) != nil {
			return "", wrongQuery("The value of %s must be text.", f.Field)
		}
		pattern := like(value)
		if f.Operator != "^" {
			pattern = "%" + pattern
		}
		if f.Operator != "$" {
			pattern += "%"
		}
		if f.Operator == "!~" {
			return "(coalesce(" + field.column + ", '') NOT ILIKE " + q.arg(pattern) + ")", nil
		}
		return "(" + field.column + " ILIKE " + q.arg(pattern) + ")", nil
	}
	return "", wrongQuery("There is no operator %q.", f.Operator)
}

// value checks a value and returns its place in the SQL.
func (q *query) value(name string, k kind, raw json.RawMessage) (string, error) {
	switch k {
	case number:
		if n, ok := whole(raw); ok {
			return q.arg(n) + "::bigint", nil
		}
		return "", wrongQuery("The value of %s must be a whole number.", name)
	case boolean:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return "", wrongQuery("The value of %s must be true or false.", name)
		}
		return q.arg(b) + "::boolean", nil
	default:
		var s *string
		if json.Unmarshal(raw, &s) != nil || s == nil {
			return "", wrongQuery("The value of %s must be text.", name)
		}
		return "lower(" + q.arg(*s) + "::text)", nil
	}
}

// whole reads a number, also one in quotes, as the examples in the description
// have it.
func whole(raw json.RawMessage) (int64, bool) {
	n, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	return n, err == nil
}

// compareDate compares whole days in UTC.
func (q *query) compareDate(f filter, field searchField, refused error) (string, error) {
	at, ok := whole(f.Value)
	if f.Operator != "=" && f.Operator != "<" && f.Operator != ">" {
		return "", refused
	}
	if !ok || at < 0 || at > lastSecond {
		return "", wrongQuery("The value of %s must be a time in seconds since 1970.", f.Field)
	}
	day := time.Unix(at, 0).UTC().Truncate(24 * time.Hour)
	after := day.AddDate(0, 0, 1)
	switch f.Operator {
	case "=":
		return "(" + field.column + " >= " + q.arg(day) + " AND " + field.column + " < " + q.arg(after) + ")", nil
	case "<":
		return "(" + field.column + " < " + q.arg(day) + ")", nil
	}
	return "(" + field.column + " >= " + q.arg(after) + ")", nil
}

func (s *Service) searchContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Query      *filter `json:"query"`
		Pagination *struct {
			PerPage       *int   `json:"per_page"`
			StartingAfter string `json:"starting_after"`
		} `json:"pagination"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.Query == nil {
		return wrongQuery("It is missing.")
	}
	q := &query{}
	condition, err := q.condition(*body.Query, 0)
	if err != nil {
		return err
	}
	if len(q.args) > 10_000 {
		return wrongQuery("It has too many values.")
	}
	p := part{size: 50, page: 1}
	if body.Pagination != nil {
		if n := body.Pagination.PerPage; n != nil {
			p.size = *n
		}
		if p.size < 1 || p.size > largestPage {
			return httpapi.Invalid(map[string]string{"pagination": fmt.Sprintf("per_page must be a whole number from 1 to %d.", largestPage)})
		}
		if after := body.Pagination.StartingAfter; after != "" {
			if p.after = p.cursor(after); p.after == 0 {
				return httpapi.Invalid(map[string]string{"pagination": "Use the starting_after from the answer before."})
			}
		}
	}
	return s.people(w, r, p, "NOT c.archived AND "+condition, q.args...)
}
