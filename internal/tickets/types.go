package tickets

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	maxDefinitions = 100
	maxStates      = 20
	archiveFactor  = 10
)

func withinLimit(active, total, limit int) bool {
	return active <= limit && total <= archiveFactor*limit
}

func fits(s string, limit int) bool {
	return utf8.RuneCountInString(s) <= limit && !strings.ContainsRune(s, 0)
}

func validText(s string) bool {
	return s != "" && fits(s, compat.ShortText)
}

type typeInput struct {
	Name        *string      `json:"name"`
	Description *string      `json:"description"`
	Icon        *string      `json:"icon"`
	Category    *string      `json:"category"`
	Archived    *bool        `json:"archived"`
	Internal    bool         `json:"is_internal"`
	States      []string     `json:"states"`
	Fields      []fieldInput `json:"fields"`
}

type fieldInput struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	Multiline   bool   `json:"multiline"`
	Items       []Item `json:"items"`
	Required    bool   `json:"required"`
	Archived    bool   `json:"archived"`
}

func saveType(w http.ResponseWriter, r *http.Request, tx pgx.Tx) (any, audit.Entry, error) {
	var e audit.Entry
	b, err := httpapi.ReadKnown[typeInput](w, r)
	if err != nil {
		return nil, e, err
	}
	app := strings.HasPrefix(r.URL.Path, auth.Path+"/")
	if !app && (b.States != nil || b.Fields != nil) {
		return nil, e, invalid("fields")
	}
	ctx := r.Context()
	t := Type{Category: "Customer", Icon: "🎟️"}
	used := false
	if r.Method == "POST" {
		e.Action = audit.TicketTypeAdded
	} else {
		raw := r.PathValue("ticket_type_id")
		if app {
			raw = r.PathValue("id")
		}
		id, ok := httpapi.ParseID(raw)
		if !ok {
			return nil, e, notFound
		}
		// A new ticket takes a key share lock on the type through its foreign key.
		if _, err = tx.Exec(ctx, "SELECT id FROM ticket_types WHERE id=$1 FOR UPDATE", id); err != nil {
			return nil, e, err
		}
		t, err = Load(ctx, tx, id)
		if err != nil {
			return nil, e, err
		}
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM tickets WHERE type=$1)", t.ID).Scan(&used); err != nil {
			return nil, e, err
		}
		e.Action = audit.TicketTypeChanged
	}
	if b.Name != nil {
		t.Name = strings.TrimSpace(*b.Name)
	}
	if !validText(t.Name) {
		return nil, e, invalid("name")
	}
	if b.Description != nil {
		t.Description = *b.Description
	}
	if b.Icon != nil {
		t.Icon = *b.Icon
	}
	if !fits(t.Description, compat.LongText) {
		return nil, e, invalid("description")
	}
	if !fits(t.Icon, 32) {
		return nil, e, invalid("icon")
	}
	if b.Archived != nil {
		t.Archived = *b.Archived
	}
	var active, total int
	if err := tx.QueryRow(ctx, "SELECT count(*) FILTER (WHERE NOT archived), count(*) FROM ticket_types WHERE id<>$1", t.ID).Scan(&active, &total); err != nil {
		return nil, e, err
	}
	if !t.Archived {
		active++
	}
	if !withinLimit(active, total+1, maxDefinitions) {
		return nil, e, invalid("types")
	}
	if b.Category != nil {
		if used && t.Category != *b.Category {
			return nil, e, invalid("category")
		}
		t.Category = *b.Category
	}
	switch t.Category {
	case "Customer":
		if b.Internal {
			return nil, e, invalid("is_internal")
		}
	case "Back-office", "Tracker":
	default:
		return nil, e, invalid("category")
	}
	t.IsInternal = t.Category != "Customer"
	if t.ID == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO ticket_types(name,description,icon,category,is_internal,archived)
 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, t.Name, t.Description, t.Icon, t.Category, t.IsInternal, t.Archived).Scan(&t.ID)
		t.Fields = []Field{
			{Name: "_default_title_", Kind: "string", BuiltIn: true, Required: true, VisibleOnCreate: true, VisibleToContacts: true, Items: []Item{}},
			{Name: "_default_description_", Kind: "string", BuiltIn: true, Multiline: true, VisibleOnCreate: true, VisibleToContacts: true, Items: []Item{}},
		}
	} else {
		_, err = tx.Exec(ctx, `UPDATE ticket_types SET name=$2,description=$3,icon=$4,category=$5,is_internal=$6,archived=$7,updated_at=now()
 WHERE id=$1`, t.ID, t.Name, t.Description, t.Icon, t.Category, t.IsInternal, t.Archived)
	}
	if err != nil {
		return nil, e, err
	}
	if r.Method == "POST" || b.States != nil {
		if err = setStates(ctx, tx, t.ID, b.States); err != nil {
			return nil, e, err
		}
	}
	if r.Method == "POST" || b.Fields != nil {
		if err = t.editFields(ctx, tx, b.Fields, used); err != nil {
			return nil, e, err
		}
	}
	t, err = Load(ctx, tx, t.ID)
	if err != nil {
		return nil, e, err
	}
	e.Subject = key(t.ID)
	e.Label = t.Name
	if app {
		return t.app(), e, nil
	}
	return t.ShownType(), e, nil
}

func (t Type) editFields(ctx context.Context, tx pgx.Tx, sent []fieldInput, used bool) error {
	old := map[string]Field{}
	for _, f := range t.Fields {
		if f.ID != 0 {
			old[key(f.ID)] = f
		}
	}
	var fields []Field
	// New types start with the built-ins. Later edits keep omitted fields.
	for _, f := range t.Fields {
		if f.ID == 0 {
			fields = append(fields, f)
		}
	}
	for _, in := range sent {
		f := Field{VisibleToContacts: true, VisibleOnCreate: true, Items: []Item{}}
		if in.ID != "" {
			var ok bool
			f, ok = old[in.ID]
			if !ok {
				return invalid("fields")
			}
			delete(old, in.ID)
			if f.BuiltIn && (in.Name != f.Name || in.Archived || in.Kind != f.Kind) {
				return invalid("fields")
			}
			if f.Kind != in.Kind {
				if used {
					return invalid("kind")
				}
				f.Items = []Item{}
			}
		}
		f.Name = strings.TrimSpace(in.Name)
		f.Description = in.Description
		f.Kind = in.Kind
		f.Multiline = in.Multiline
		f.Required = in.Required
		f.Archived = in.Archived
		if in.Items != nil {
			if err := f.setItems(in.Items, false); err != nil {
				return err
			}
		}
		fields = append(fields, f)
	}
	for _, f := range t.Fields {
		if _, ok := old[key(f.ID)]; ok {
			fields = append(fields, f)
		}
	}
	if !fieldsFit(fields) {
		return invalid("fields")
	}
	for i := range fields {
		if err := fields[i].save(ctx, tx, t.ID, i+1); err != nil {
			return err
		}
	}
	return nil
}

func fieldsFit(fields []Field) bool {
	active := 0
	for _, f := range fields {
		if !f.Archived {
			active++
		}
	}
	return withinLimit(active, len(fields), maxDefinitions)
}

func (f *Field) setItems(sent []Item, byText bool) error {
	if len(sent) > maxDefinitions*archiveFactor {
		return invalid("items")
	}
	old := map[string]Item{}
	ids := map[string]string{}
	for _, item := range f.Items {
		old[item.ID] = item
		if !item.Archived || ids[item.Text] == "" {
			ids[item.Text] = item.ID
		}
	}
	items := []Item{}
	seen := map[string]bool{}
	for _, item := range sent {
		item.Text = strings.TrimSpace(item.Text)
		if !validText(item.Text) || !item.Archived && seen[item.Text] {
			return invalid("items")
		}
		if !item.Archived {
			seen[item.Text] = true
		}
		if byText {
			item.ID = ids[item.Text]
		}
		if item.ID == "" {
			item.ID = compat.NewID()
		} else {
			if _, ok := old[item.ID]; !ok {
				return invalid("items")
			}
			delete(old, item.ID)
		}
		items = append(items, item)
	}
	for _, item := range f.Items {
		if _, ok := old[item.ID]; ok {
			item.Archived = true
			items = append(items, item)
		}
	}
	if !withinLimit(len(seen), len(items), maxDefinitions) {
		return invalid("items")
	}
	f.Items = items
	return nil
}

func (f *Field) save(ctx context.Context, tx pgx.Tx, owner int64, pos int) error {
	if !validText(f.Name) {
		return invalid("name")
	}
	if !fits(f.Description, compat.LongText) {
		return invalid("description")
	}
	switch f.Kind {
	case "integer", "decimal", "boolean", "datetime", "list", "string":
	default:
		return invalid("kind")
	}
	if f.Kind != "string" && f.Multiline || f.Kind != "list" && len(f.Items) > 0 {
		return invalid("kind")
	}
	args := []any{owner, f.Name, f.Description, f.Kind, f.Multiline, f.Items, f.Required, f.RequiredForContacts, f.VisibleOnCreate, f.VisibleToContacts, f.BuiltIn, pos, f.Archived}
	if f.ID == 0 {
		return tx.QueryRow(ctx, `INSERT INTO ticket_fields(type,name,description,kind,multiline,items,required,required_for_contacts,
 visible_on_create,visible_to_contacts,built_in,position,archived)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id,created_at,updated_at`, args...).Scan(&f.ID, &f.created, &f.updated)
	}
	return tx.QueryRow(ctx, `UPDATE ticket_fields SET name=$2,description=$3,kind=$4,multiline=$5,items=$6,required=$7,
 required_for_contacts=$8,visible_on_create=$9,visible_to_contacts=$10,built_in=$11,position=$12,archived=$13,updated_at=now()
 WHERE type=$1 AND id=$14 RETURNING updated_at`, append(args, f.ID)...).Scan(&f.updated)
}

func saveAttribute(w http.ResponseWriter, r *http.Request, tx pgx.Tx) (any, audit.Entry, error) {
	var e audit.Entry
	b, err := httpapi.ReadKnown[struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Kind        *string `json:"data_type"`
		Required    *bool   `json:"required_to_create"`
		Contacts    *bool   `json:"required_to_create_for_contacts"`
		Visible     *bool   `json:"visible_on_create"`
		Public      *bool   `json:"visible_to_contacts"`
		Multiline   *bool   `json:"multiline"`
		Items       *string `json:"list_items"`
		Multiple    bool    `json:"allow_multiple_values"`
		Archived    *bool   `json:"archived"`
	}](w, r)
	if err != nil {
		return nil, e, err
	}
	ctx := r.Context()
	id, ok := httpapi.ParseID(r.PathValue("ticket_type_id"))
	if !ok {
		return nil, e, notFound
	}
	t, err := Load(ctx, tx, id)
	if err != nil {
		return nil, e, err
	}
	f := Field{VisibleOnCreate: true, VisibleToContacts: true, Items: []Item{}}
	position := len(t.Fields) + 1
	if r.Method == "POST" {
		if b.Description == nil || b.Kind == nil {
			return nil, e, invalid("attribute")
		}
		f.Kind = *b.Kind
		e.Action = audit.TicketFieldAdded
	} else {
		for i, field := range t.Fields {
			if key(field.ID) == r.PathValue("attribute_id") {
				f = field
				position = i + 1
			}
		}
		if f.ID == 0 {
			return nil, e, httpapi.Fail(404, "There is no such field.")
		}
		if b.Kind != nil {
			return nil, e, invalid("data_type")
		}
		e.Action = audit.TicketFieldChanged
	}
	if b.Multiple {
		return nil, e, invalid("allow_multiple_values")
	}
	if b.Name != nil {
		if f.BuiltIn && f.Name != *b.Name {
			return nil, e, invalid("name")
		}
		f.Name = strings.TrimSpace(*b.Name)
	}
	if b.Description != nil {
		f.Description = *b.Description
	}
	if b.Required != nil {
		f.Required = *b.Required
	}
	if b.Contacts != nil {
		f.RequiredForContacts = *b.Contacts
	}
	if b.Visible != nil {
		f.VisibleOnCreate = *b.Visible
	}
	if b.Public != nil {
		f.VisibleToContacts = *b.Public
	}
	if b.Multiline != nil {
		f.Multiline = *b.Multiline
	}
	if b.Archived != nil {
		f.Archived = *b.Archived
	}
	if f.Archived && f.BuiltIn {
		return nil, e, invalid("archived")
	}
	if b.Items != nil {
		var items []Item
		if *b.Items != "" {
			for _, text := range strings.Split(*b.Items, ",") {
				items = append(items, Item{Text: text})
			}
		}
		if err := f.setItems(items, true); err != nil {
			return nil, e, err
		}
	}
	if f.ID == 0 {
		t.Fields = append(t.Fields, f)
	} else {
		t.Fields[position-1] = f
	}
	if !fieldsFit(t.Fields) {
		return nil, e, invalid("fields")
	}
	if err := f.save(ctx, tx, id, position); err != nil {
		return nil, e, err
	}
	if _, err = tx.Exec(ctx, "UPDATE ticket_types SET updated_at=now() WHERE id=$1", id); err != nil {
		return nil, e, err
	}
	e.Subject = key(f.ID)
	e.Label = f.Name
	return f.shown(id, position), e, nil
}
