package compat

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Kind is what kind of values a field has.
type Kind int

const (
	Text Kind = iota
	Number
	Float
	Decimal
	Date
	Boolean
	// Words is a text of which = finds one whole word.
	Words
)

// SearchField is a field that a search can use.
type SearchField struct {
	Column string
	Kind   Kind
	// Lower is true if the column has no upper case, so that its index works.
	Lower bool
	// Within is for a field with several values, such as "EXISTS (SELECT … AND %s)". It
	// gets the condition for one of them.
	Within string
}

const (
	mostFilters = 15
	mostLevels  = 2
)

// Filter is one condition, or a group of them if the operator is AND or OR.
type Filter struct {
	Field    string          `json:"field"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
}

// Query collects the values of a search among Fields. They never become a part of the SQL.
type Query struct {
	Fields map[string]SearchField
	// Lookup resolves dynamic fields (such as custom_attributes.<name>) on demand.
	Lookup func(q *Query, name string) (SearchField, bool)
	// Ready can answer a whole comparison with SQL of its own. It gets each one first.
	Ready func(q *Query, f Filter) (condition string, ok bool, err error)
	Args  []any
}

// Compile turns a filter AST into a parameterized SQL condition.
func (q *Query) Compile(f Filter) (string, error) {
	condition, err := q.condition(f, 0)
	if err != nil {
		return "", err
	}
	if len(q.Args) > 10_000 {
		return "", WrongQuery("It has too many values.")
	}
	return condition, nil
}

// Arg adds a value and returns its place in the SQL.
func (q *Query) Arg(value any) string {
	q.Args = append(q.Args, value)
	return "$" + strconv.Itoa(len(q.Args))
}

// WrongQuery is a 400 that says what is wrong with a search.
func WrongQuery(format string, args ...any) error {
	return httpapi.Invalid(map[string]string{"query": fmt.Sprintf(format, args...)})
}

// condition writes f as SQL. level is how many groups it is in.
func (q *Query) condition(f Filter, level int) (string, error) {
	if f.Operator != "AND" && f.Operator != "OR" {
		return q.compare(f)
	}
	if f.Field != "" {
		return "", WrongQuery("AND and OR have no field.")
	}
	if level == mostLevels {
		return "", WrongQuery("Groups can be at most %d levels deep.", mostLevels)
	}
	var parts []Filter
	if json.Unmarshal(f.Value, &parts) != nil || len(parts) == 0 {
		return "", WrongQuery("The value of %s must be a list of filters.", f.Operator)
	}
	if len(parts) > mostFilters {
		return "", WrongQuery("A group can have at most %d filters.", mostFilters)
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

func (q *Query) compare(f Filter) (string, error) {
	if q.Ready != nil {
		if condition, ok, err := q.Ready(q, f); ok || err != nil {
			return condition, err
		}
	}
	field, ok := q.Fields[f.Field]
	if !ok && q.Lookup != nil {
		field, ok = q.Lookup(q, f.Field)
	}
	if !ok {
		return "", WrongQuery("Searching by %q isn't supported.", f.Field)
	}
	if field.Within != "" {
		return q.compareSeveral(f, field)
	}
	return q.compareOne(f, field)
}

// compareSeveral finds what has a value like that, or with a negative operator has none.
func (q *Query) compareSeveral(f Filter, field SearchField) (string, error) {
	not := ""
	switch f.Operator {
	case "!=", "!~":
		not, f.Operator = "NOT ", strings.TrimPrefix(f.Operator, "!")
	case "NIN":
		not, f.Operator = "NOT ", "IN"
	}
	if string(f.Value) == "null" || len(f.Value) == 0 {
		if f.Operator != "=" {
			return "", WrongQuery("%s doesn't work with the operator %q.", f.Field, f.Operator)
		}
		// No value at all, or with != any.
		return map[string]string{"": "NOT ", "NOT ": ""}[not] + fmt.Sprintf(field.Within, "true"), nil
	}
	one, err := q.compareOne(f, field)
	return not + fmt.Sprintf(field.Within, one), err
}

func (q *Query) compareOne(f Filter, field SearchField) (string, error) {
	refused := WrongQuery("%s doesn't work with the operator %q.", f.Field, f.Operator)
	if string(f.Value) == "null" || len(f.Value) == 0 {
		switch f.Operator {
		case "=":
			return field.Column + " IS NULL", nil
		case "!=":
			return field.Column + " IS NOT NULL", nil
		}
		return "", refused
	}
	if field.Kind == Date {
		return q.compareDate(f, field, refused)
	}
	if field.Kind == Words {
		return q.compareWords(f, field, refused)
	}
	column := field.Column
	if field.Kind == Text && !field.Lower {
		column = "lower(" + column + ")"
	}
	switch f.Operator {
	case "IN", "NIN":
		var raw []json.RawMessage
		if json.Unmarshal(f.Value, &raw) != nil {
			return "", WrongQuery("The value of %s must be a list.", f.Operator)
		}
		// Without values nothing is in the list.
		found := "false"
		if len(raw) > 0 {
			values := make([]string, len(raw))
			for i, one := range raw {
				value, err := q.value(f.Field, field.Kind, one)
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
		value, err := q.value(f.Field, field.Kind, f.Value)
		if err != nil {
			return "", err
		}
		if f.Operator == "=" {
			// Not with coalesce, which an index can't use.
			return "(" + column + " = " + value + ")", nil
		}
		return "(" + column + " IS DISTINCT FROM " + value + ")", nil
	case "<", ">", "<=", ">=":
		if field.Kind != Number && field.Kind != Float && field.Kind != Decimal {
			return "", refused
		}
		value, err := q.value(f.Field, field.Kind, f.Value)
		return "(" + column + " " + f.Operator + " " + value + ")", err
	case "~", "!~", "^", "$":
		var value string
		if field.Kind != Text {
			return "", refused
		}
		if json.Unmarshal(f.Value, &value) != nil {
			return "", WrongQuery("The value of %s must be text.", f.Field)
		}
		pattern := Like(value)
		if f.Operator != "^" {
			pattern = "%" + pattern
		}
		if f.Operator != "$" {
			pattern += "%"
		}
		if f.Operator == "!~" {
			return "(coalesce(" + field.Column + ", '') NOT ILIKE " + q.Arg(pattern) + ")", nil
		}
		return "(" + field.Column + " ILIKE " + q.Arg(pattern) + ")", nil
	}
	return "", WrongQuery("There is no operator %q.", f.Operator)
}

func (q *Query) compareWords(f Filter, field SearchField, refused error) (string, error) {
	if f.Operator != "=" && f.Operator != "!=" {
		field.Kind = Text
		if f.Operator != "~" && f.Operator != "!~" {
			return "", refused
		}
		return q.compareOne(f, field)
	}
	word, err := q.value(f.Field, Text, f.Value)
	if err != nil {
		return "", err
	}
	found := "coalesce(" + word + " = ANY (regexp_split_to_array(lower(" + field.Column + "), '[^[:alnum:]]+')), false)"
	if f.Operator == "!=" {
		return "NOT " + found, nil
	}
	return found, nil
}

// value checks a value and returns its place in the SQL.
func (q *Query) value(name string, k Kind, raw json.RawMessage) (string, error) {
	switch k {
	case Number:
		if n, ok := whole(raw); ok {
			return q.Arg(n) + "::bigint", nil
		}
		return "", WrongQuery("The value of %s must be a whole number.", name)
	case Decimal:
		value := strings.Trim(string(raw), `"`)
		var n json.Number
		if f, ok := decimal(raw); ok && json.Unmarshal([]byte(value), &n) == nil && n != "" {
			// Too small for a comparison that is exact.
			if digits, _, _ := strings.Cut(strings.ToLower(value), "e"); f == 0 && strings.ContainsAny(digits, "123456789") {
				return "", WrongQuery("The value of %s is too small.", name)
			}
			return q.Arg(string(n)) + "::text::numeric", nil
		}
		return "", WrongQuery("The value of %s must be a number.", name)
	case Float:
		if f, ok := decimal(raw); ok {
			return q.Arg(f) + "::double precision", nil
		}
		return "", WrongQuery("The value of %s must be a number.", name)
	case Boolean:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return "", WrongQuery("The value of %s must be true or false.", name)
		}
		return q.Arg(b) + "::boolean", nil
	default:
		var s *string
		if json.Unmarshal(raw, &s) != nil || s == nil {
			return "", WrongQuery("The value of %s must be text.", name)
		}
		return "lower(" + q.Arg(*s) + "::text)", nil
	}
}

// whole reads a number, also one in quotes, as the examples in the description
// have it.
func whole(raw json.RawMessage) (int64, bool) {
	n, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	return n, err == nil
}

func decimal(raw json.RawMessage) (float64, bool) {
	f, err := strconv.ParseFloat(strings.Trim(string(raw), `"`), 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// compareDate compares whole days in UTC.
func (q *Query) compareDate(f Filter, field SearchField, refused error) (string, error) {
	at, ok := whole(f.Value)
	if f.Operator != "=" && f.Operator != "<" && f.Operator != ">" {
		return "", refused
	}
	if !ok || at < 0 || at > LastSecond {
		return "", WrongQuery("The value of %s must be a time in seconds since 1970.", f.Field)
	}
	day := time.Unix(at, 0).UTC().Truncate(24 * time.Hour)
	after := day.AddDate(0, 0, 1)
	switch f.Operator {
	case "=":
		return "(" + field.Column + " >= " + q.Arg(day) + " AND " + field.Column + " < " + q.Arg(after) + ")", nil
	case "<":
		return "(" + field.Column + " < " + q.Arg(day) + ")", nil
	}
	return "(" + field.Column + " >= " + q.Arg(after) + ")", nil
}

// ReadSearch reads the body of a search among the fields of q. standard is how many it
// shows if the request doesn't say. It returns the condition as SQL. q has its values.
func ReadSearch(w http.ResponseWriter, r *http.Request, q *Query, standard int) (string, Part, error) {
	p := Part{Size: standard, Page: 1}
	body, err := httpapi.ReadKnown[struct {
		Query      *Filter `json:"query"`
		Pagination *struct {
			PerPage       *int   `json:"per_page"`
			StartingAfter string `json:"starting_after"`
		} `json:"pagination"`
	}](w, r)
	if err != nil {
		return "", p, err
	}
	if body.Query == nil {
		return "", p, WrongQuery("It is missing.")
	}
	condition, err := q.Compile(*body.Query)
	if err != nil {
		return "", p, err
	}
	if body.Pagination != nil {
		if n := body.Pagination.PerPage; n != nil {
			p.Size = *n
		}
		if p.Size < 1 || p.Size > LargestPage {
			return "", p, httpapi.Invalid(map[string]string{"pagination": fmt.Sprintf("per_page must be a whole number from 1 to %d.", LargestPage)})
		}
		if after := body.Pagination.StartingAfter; after != "" {
			if p.After = p.Cursor(after); p.After == 0 {
				return "", p, httpapi.Invalid(map[string]string{"pagination": "Use the starting_after from the answer before."})
			}
		}
	}
	return condition, p, nil
}
