package contacts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	mostAttrOptions = 100
	longestAttrName = 100
)

var attrNameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)

// DataAttribute is a custom or built-in attribute as the compatible API returns it.
type DataAttribute struct {
	Type              string   `json:"type"`
	ID                *int64   `json:"id,omitempty"`
	Model             string   `json:"model"`
	Name              string   `json:"name"`
	FullName          string   `json:"full_name"`
	Label             string   `json:"label"`
	Description       string   `json:"description,omitempty"`
	DataType          string   `json:"data_type"`
	Options           []string `json:"options,omitempty"`
	APIWritable       bool     `json:"api_writable"`
	MessengerWritable bool     `json:"messenger_writable"`
	UIWritable        bool     `json:"ui_writable"`
	Custom            bool     `json:"custom"`
	Archived          bool     `json:"archived"`
	CreatedAt         *int64   `json:"created_at,omitempty"`
	UpdatedAt         *int64   `json:"updated_at,omitempty"`
	AdminID           *string  `json:"admin_id,omitempty"`
}

// AttributeDef is one custom attribute definition from PostgreSQL.
type AttributeDef struct {
	ID                int64
	Model             string
	Name              string
	Label             string
	Description       string
	DataType          string
	Options           []string
	MessengerWritable bool
	Archived          bool
	CreatedBy         *int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (a AttributeDef) shown() DataAttribute {
	id := a.ID
	created, updated := a.CreatedAt.Unix(), a.UpdatedAt.Unix()
	out := DataAttribute{
		Type:              "data_attribute",
		ID:                &id,
		Model:             a.Model,
		Name:              a.Name,
		FullName:          "custom_attributes." + a.Name,
		Label:             a.Label,
		Description:       a.Description,
		DataType:          a.DataType,
		Options:           a.Options,
		APIWritable:       !a.Archived,
		MessengerWritable: a.MessengerWritable && !a.Archived,
		UIWritable:        !a.Archived,
		Custom:            true,
		Archived:          a.Archived,
		CreatedAt:         &created,
		UpdatedAt:         &updated,
	}
	if a.CreatedBy != nil {
		s := strconv.FormatInt(*a.CreatedBy, 10)
		out.AdminID = &s
	}
	return out
}

// builtInAttributes are the standard fields returned alongside custom definitions.
var builtInAttributes = map[string][]DataAttribute{
	"contact": {
		builtIn("contact", "name", "Name", "string", true, true),
		builtIn("contact", "email", "Email", "string", true, true),
		builtIn("contact", "phone", "Phone", "string", true, true),
		builtIn("contact", "external_id", "User ID", "string", true, false),
		builtIn("contact", "role", "Role", "string", true, false),
		builtIn("contact", "signed_up_at", "Signed up", "date", true, false),
		builtIn("contact", "last_seen_at", "Last seen", "date", true, false),
		builtIn("contact", "unsubscribed_from_emails", "Unsubscribed from emails", "boolean", true, true),
		builtIn("contact", "created_at", "Created at", "date", false, false),
		builtIn("contact", "updated_at", "Updated at", "date", false, false),
	},
	"company": {
		builtIn("company", "name", "Name", "string", true, true),
		builtIn("company", "company_id", "Company ID", "string", true, false),
		builtIn("company", "plan", "Plan", "string", true, true),
		builtIn("company", "size", "Size", "integer", true, true),
		builtIn("company", "website", "Website", "string", true, true),
		builtIn("company", "industry", "Industry", "string", true, true),
		builtIn("company", "monthly_spend", "Monthly spend", "integer", true, true),
		builtIn("company", "remote_created_at", "Company created at", "date", true, false),
	},
	"conversation": {
		builtIn("conversation", "title", "Title", "string", true, true),
		builtIn("conversation", "state", "State", "string", false, false),
		builtIn("conversation", "priority", "Priority", "string", false, false),
		builtIn("conversation", "created_at", "Created at", "date", false, false),
		builtIn("conversation", "updated_at", "Updated at", "date", false, false),
	},
}

func builtIn(model, name, label, dataType string, apiW, uiW bool) DataAttribute {
	return DataAttribute{
		Type:        "data_attribute",
		Model:       model,
		Name:        name,
		FullName:    name,
		Label:       label,
		DataType:    dataType,
		APIWritable: apiW,
		UIWritable:  uiW,
		Custom:      false,
		Archived:    false,
	}
}

func isBuiltInName(model, name string) bool {
	lower := strings.ToLower(name)
	for _, b := range builtInAttributes[model] {
		if strings.ToLower(b.Name) == lower {
			return true
		}
	}
	return false
}

// LoadAttributes returns all custom attribute definitions for model keyed by name.
func LoadAttributes(ctx context.Context, db querier, model string) (map[string]AttributeDef, error) {
	rows, err := db.Query(ctx, `SELECT id, model, name, label, description, data_type, options, messenger_writable, archived, created_by, created_at, updated_at
		FROM data_attributes WHERE model = $1 ORDER BY id`, model)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, scanAttributeDef)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]AttributeDef, len(all))
	for _, a := range all {
		byName[a.Name] = a
	}
	return byName, nil
}

func scanAttributeDef(row pgx.CollectableRow) (AttributeDef, error) {
	var a AttributeDef
	err := row.Scan(&a.ID, &a.Model, &a.Name, &a.Label, &a.Description, &a.DataType, &a.Options, &a.MessengerWritable, &a.Archived, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

// ValidateAttributes validates and merges incoming custom_attributes JSON into existing.
// Empty, null, or {} leaves existing unchanged. Keys set to null are deleted.
func ValidateAttributes(ctx context.Context, db querier, model string, raw json.RawMessage, existing map[string]any, wrong compat.Problems) (map[string]any, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return existing, false, nil
	}
	var incoming map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &incoming); err != nil {
		wrong["custom_attributes"] = "Custom attributes must be a JSON object."
		return existing, false, nil
	}
	if len(incoming) == 0 {
		return existing, false, nil
	}
	defs, err := LoadAttributes(ctx, db, model)
	if err != nil {
		return existing, false, err
	}
	merged := map[string]any{}
	maps.Copy(merged, existing)
	for key, rawVal := range incoming {
		def, ok := defs[key]
		if !ok {
			wrong["custom_attributes."+key] = fmt.Sprintf("Unknown custom attribute %q.", key)
			continue
		}
		if def.Archived {
			wrong["custom_attributes."+key] = fmt.Sprintf("Custom attribute %q is archived.", key)
			continue
		}
		vtrim := bytes.TrimSpace(rawVal)
		if len(vtrim) == 0 || bytes.Equal(vtrim, []byte("null")) {
			delete(merged, key)
			continue
		}
		val, msg := parseAttributeValue(def, vtrim)
		if msg != "" {
			wrong["custom_attributes."+key] = msg
			continue
		}
		merged[key] = val
	}
	return merged, true, nil
}

func parseAttributeValue(def AttributeDef, raw []byte) (any, string) {
	switch def.DataType {
	case "string":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, "It must be text."
		}
		if utf8.RuneCountInString(s) > compat.ShortText {
			return nil, fmt.Sprintf("It can have at most %d characters.", compat.ShortText)
		}
		if len(def.Options) > 0 && !slices.Contains(def.Options, s) {
			return nil, "It must be one of the allowed options."
		}
		return s, ""
	case "integer":
		var num json.Number
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&num); err != nil {
			return nil, "It must be a whole number."
		}
		n, err := strconv.ParseInt(num.String(), 10, 64)
		if err != nil {
			return nil, "It must be a whole number."
		}
		return n, ""
	case "float":
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, "It must be a finite number."
		}
		return f, ""
	case "boolean":
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, "It must be true or false."
		}
		return b, ""
	case "date":
		var num json.Number
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&num); err != nil {
			return nil, "It must be a time in seconds since 1970."
		}
		n, err := strconv.ParseInt(num.String(), 10, 64)
		if err != nil || n < 0 || n > compat.LastSecond {
			return nil, "It must be a time in seconds since 1970."
		}
		return n, ""
	default:
		return nil, "Unsupported attribute type."
	}
}

// AttributeSearchField turns a custom_attributes.<name> search key into a safe parameterized SearchField.
func AttributeSearchField(defs map[string]AttributeDef, alias, field string, q *compat.Query) (compat.SearchField, bool) {
	name, ok := strings.CutPrefix(field, "custom_attributes.")
	if !ok || name == "" {
		return compat.SearchField{}, false
	}
	def, found := defs[name]
	if !found {
		return compat.SearchField{}, false
	}
	k := q.Arg(def.Name)
	switch def.DataType {
	case "string":
		return compat.SearchField{
			Column: fmt.Sprintf("(%s.custom_attributes ->> %s)", alias, k),
			Kind:   compat.Text,
		}, true
	case "integer":
		return compat.SearchField{
			Column: fmt.Sprintf("(CASE WHEN jsonb_typeof(%s.custom_attributes -> %s) = 'number' THEN (%s.custom_attributes ->> %s)::bigint END)", alias, k, alias, k),
			Kind:   compat.Number,
		}, true
	case "float":
		return compat.SearchField{
			Column: fmt.Sprintf("(CASE WHEN jsonb_typeof(%s.custom_attributes -> %s) = 'number' THEN (%s.custom_attributes ->> %s)::double precision END)", alias, k, alias, k),
			Kind:   compat.Float,
		}, true
	case "boolean":
		return compat.SearchField{
			Column: fmt.Sprintf("(CASE WHEN jsonb_typeof(%s.custom_attributes -> %s) = 'boolean' THEN (%s.custom_attributes ->> %s)::boolean END)", alias, k, alias, k),
			Kind:   compat.Boolean,
		}, true
	case "date":
		return compat.SearchField{
			Column: fmt.Sprintf("(CASE WHEN jsonb_typeof(%s.custom_attributes -> %s) = 'number' THEN to_timestamp((%s.custom_attributes ->> %s)::bigint) END)", alias, k, alias, k),
			Kind:   compat.Date,
		}, true
	}
	return compat.SearchField{}, false
}

// ParseStoredAttributes decodes a JSONB column into a non-nil map.
func ParseStoredAttributes(raw []byte) map[string]any {
	out := map[string]any{}
	if len(raw) > 0 {
		// Large whole numbers would lose their last digits as float64.
		in := json.NewDecoder(bytes.NewReader(raw))
		in.UseNumber()
		_ = in.Decode(&out)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out
}

func (s *Service) listDataAttributes(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	model := q.OneOf("model", "contact", "company", "conversation")
	includeArchived := q.Bool("include_archived")
	if err := q.Err(); err != nil {
		return err
	}
	seeContacts := u.Access.Need(access.SeeContacts) == nil
	seeConversations := u.Access.NeedConversations() == nil
	if !seeContacts && !seeConversations {
		return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you see attributes.")
	}
	var models []string
	switch model {
	case "contact", "company":
		if !seeContacts {
			return u.Access.Need(access.SeeContacts)
		}
		models = []string{model}
	case "conversation":
		if !seeConversations {
			return u.Access.NeedConversations()
		}
		models = []string{"conversation"}
	default:
		if seeContacts {
			models = append(models, "contact", "company")
		}
		if seeConversations {
			models = append(models, "conversation")
		}
	}

	out := []DataAttribute{}
	for _, m := range models {
		out = append(out, builtInAttributes[m]...)
	}
	cond := "model = ANY($1)"
	if !includeArchived {
		cond += " AND NOT archived"
	}
	rows, err := s.DB.Query(r.Context(), `SELECT id, model, name, label, description, data_type, options, messenger_writable, archived, created_by, created_at, updated_at
		FROM data_attributes WHERE `+cond+` ORDER BY id`, models)
	if err != nil {
		return err
	}
	customs, err := pgx.CollectRows(rows, scanAttributeDef)
	if err != nil {
		return err
	}
	for _, a := range customs {
		out = append(out, a.shown())
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": out})
	return nil
}

type optionItem struct {
	Value string `json:"value"`
}

func parseOptionItems(raw json.RawMessage, wrong compat.Problems) ([]string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	// Accept either [{"value":"x"}] (Intercom OpenAPI) or ["x"] (convenience).
	var objs []optionItem
	var strs []string
	if err := json.Unmarshal(trimmed, &objs); err == nil {
		seen := map[string]bool{}
		for _, o := range objs {
			v := strings.TrimSpace(o.Value)
			if v == "" || utf8.RuneCountInString(v) > compat.ShortText {
				wrong["options"] = "Each option must be non-empty text up to 255 characters."
				return nil, true
			}
			if !seen[v] {
				seen[v] = true
				strs = append(strs, v)
			}
		}
	} else if err := json.Unmarshal(trimmed, &strs); err == nil {
		clean := make([]string, 0, len(strs))
		seen := map[string]bool{}
		for _, s := range strs {
			v := strings.TrimSpace(s)
			if v == "" || utf8.RuneCountInString(v) > compat.ShortText {
				wrong["options"] = "Each option must be non-empty text up to 255 characters."
				return nil, true
			}
			if !seen[v] {
				seen[v] = true
				clean = append(clean, v)
			}
		}
		strs = clean
	} else {
		wrong["options"] = "Options must be a list of values."
		return nil, true
	}
	if len(strs) == 0 {
		wrong["options"] = "Provide at least one option."
		return nil, true
	}
	if len(strs) > mostAttrOptions {
		wrong["options"] = fmt.Sprintf("There can be at most %d options.", mostAttrOptions)
		return nil, true
	}
	return strs, true
}

func (s *Service) createDataAttribute(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name              string               `json:"name"`
		Label             compat.Field[string] `json:"label"`
		Model             string               `json:"model"`
		DataType          string               `json:"data_type"`
		Description       compat.Field[string] `json:"description"`
		Options           json.RawMessage      `json:"options"`
		MessengerWritable compat.Field[bool]   `json:"messenger_writable"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	name := strings.TrimSpace(body.Name)
	if !attrNameRe.MatchString(name) {
		wrong["name"] = "Use 1 to 100 letters, digits, underscores or hyphens."
	}
	if body.Model != "contact" && body.Model != "company" && body.Model != "conversation" {
		wrong["model"] = "It must be one of: contact, company, conversation."
	} else if name != "" && isBuiltInName(body.Model, name) {
		wrong["name"] = "This name belongs to a built-in attribute."
	}

	dataType := body.DataType
	isOptions := false
	switch dataType {
	case "string", "integer", "float", "boolean", "date":
	case "datetime":
		dataType = "date"
	case "options":
		dataType = "string"
		isOptions = true
	default:
		wrong["data_type"] = "It must be one of: string, integer, float, boolean, date, options."
	}

	options, sentOptions := parseOptionItems(body.Options, wrong)
	if isOptions && !sentOptions && wrong["options"] == "" {
		wrong["options"] = "Options are required for data_type options."
	}
	if sentOptions && dataType != "string" {
		wrong["options"] = "Options are only supported for text attributes."
	}

	var labelPtr, descPtr *string
	wrong.Text("label", body.Label, compat.ShortText, &labelPtr)
	wrong.Text("description", body.Description, compat.LongText, &descPtr)
	mw := false
	wrong.Flag(body.MessengerWritable, &mw)
	if err := wrong.Err(); err != nil {
		return err
	}
	label := name
	if labelPtr != nil {
		label = *labelPtr
	}
	desc := ""
	if descPtr != nil {
		desc = *descPtr
	}

	var a AttributeDef
	err = s.DB.QueryRow(r.Context(), `INSERT INTO data_attributes (model, name, label, description, data_type, options, messenger_writable, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, model, name, label, description, data_type, options, messenger_writable, archived, created_by, created_at, updated_at`,
		body.Model, name, label, desc, dataType, options, mw, u.Number).
		Scan(&a.ID, &a.Model, &a.Name, &a.Label, &a.Description, &a.DataType, &a.Options, &a.MessengerWritable, &a.Archived, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "data_attributes_model_name" {
		return httpapi.Fail(http.StatusConflict, "An attribute with this name already exists for this model.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, a.shown())
	return nil
}

func (s *Service) updateDataAttribute(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := httpapi.ParseID(r.PathValue("data_attribute_id"))
	if !ok {
		return errAttribute
	}
	body, err := httpapi.ReadKnown[struct {
		Archived          compat.Field[bool]   `json:"archived"`
		Description       compat.Field[string] `json:"description"`
		Label             compat.Field[string] `json:"label"`
		MessengerWritable compat.Field[bool]   `json:"messenger_writable"`
		Options           json.RawMessage      `json:"options"`
	}](w, r)
	if err != nil {
		return err
	}
	var out AttributeDef
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		row := tx.QueryRow(r.Context(), `SELECT id, model, name, label, description, data_type, options, messenger_writable, archived, created_by, created_at, updated_at
			FROM data_attributes WHERE id = $1 FOR UPDATE`, id)
		var a AttributeDef
		if err := row.Scan(&a.ID, &a.Model, &a.Name, &a.Label, &a.Description, &a.DataType, &a.Options, &a.MessengerWritable, &a.Archived, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errAttribute
			}
			return err
		}
		wrong := compat.Problems{}
		var descPtr, labelPtr *string
		wrong.Text("description", body.Description, compat.LongText, &descPtr)
		wrong.Text("label", body.Label, compat.ShortText, &labelPtr)
		options, sentOptions := parseOptionItems(body.Options, wrong)
		if sentOptions && a.DataType != "string" {
			wrong["options"] = "Options are only supported for text attributes."
		}
		if body.Archived.Sent {
			wrong.Flag(body.Archived, &a.Archived)
		}
		if body.MessengerWritable.Sent {
			wrong.Flag(body.MessengerWritable, &a.MessengerWritable)
		}
		if err := wrong.Err(); err != nil {
			return err
		}
		if body.Description.Sent {
			if descPtr != nil {
				a.Description = *descPtr
			} else {
				a.Description = ""
			}
		}
		if body.Label.Sent && labelPtr != nil {
			a.Label = *labelPtr
		}
		if sentOptions {
			a.Options = options
		}
		return tx.QueryRow(r.Context(), `UPDATE data_attributes SET label = $2, description = $3, options = $4, messenger_writable = $5, archived = $6, updated_at = now()
			WHERE id = $1
			RETURNING id, model, name, label, description, data_type, options, messenger_writable, archived, created_by, created_at, updated_at`,
			a.ID, a.Label, a.Description, a.Options, a.MessengerWritable, a.Archived).
			Scan(&out.ID, &out.Model, &out.Name, &out.Label, &out.Description, &out.DataType, &out.Options, &out.MessengerWritable, &out.Archived, &out.CreatedBy, &out.CreatedAt, &out.UpdatedAt)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out.shown())
	return nil
}

var errAttribute = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such data attribute."}
