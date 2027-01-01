package tickets

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/occupysaas/greetwell/internal/compat"
)

// Values uses ids so a rename does not rewrite tickets.
type Values map[string]json.RawMessage

func key(id int64) string { return strconv.FormatInt(id, 10) }

func (t Type) Read(sent map[string]json.RawMessage, now Values, wrong compat.Problems) Values {
	out := Values{}
	maps.Copy(out, now)
	fields := map[string]Field{}
	for _, f := range t.Fields {
		if !f.Archived {
			fields[f.Name] = f
		}
	}
	for name, raw := range sent {
		f, ok := fields[name]
		if !ok {
			wrong[name] = "There is no such active field."
			continue
		}
		id := key(f.ID)
		if string(raw) == "null" {
			delete(out, id)
			continue
		}
		value, ok := f.decode(raw)
		if !ok {
			wrong[name] = "This value does not fit the field."
			continue
		}
		// PostgreSQL rejects unpaired surrogates that Go replaces on decoding.
		out[id], _ = json.Marshal(value)
	}
	return out
}

func (f Field) decode(raw json.RawMessage) (any, bool) {
	switch f.Kind {
	case "string", "list":
		var s string
		if json.Unmarshal(raw, &s) != nil || strings.ContainsRune(s, 0) {
			return nil, false
		}
		if f.Kind == "list" {
			for _, item := range f.Items {
				if item.ID == s && !item.Archived {
					return s, true
				}
			}
			return nil, false
		}
		if f.Multiline {
			return s, utf8.RuneCountInString(s) <= compat.LongText
		}
		return s, !strings.ContainsAny(s, "\r\n") && utf8.RuneCountInString(s) <= compat.ShortText
	case "integer", "datetime":
		var i int64
		ok := json.Unmarshal(raw, &i) == nil
		return i, ok && (f.Kind == "integer" || i >= 0 && i <= compat.LastSecond)
	case "decimal":
		// Validate the range without rounding the stored decimal.
		var n float64
		return json.Number(raw), json.Unmarshal(raw, &n) == nil
	case "boolean":
		var b bool
		ok := json.Unmarshal(raw, &b) == nil
		return b, ok
	}
	return nil, false
}

func (t Type) Shown(v Values) map[string]any {
	out := map[string]any{}
	for _, f := range t.Fields {
		if raw, ok := v[key(f.ID)]; ok {
			var value any
			d := json.NewDecoder(strings.NewReader(string(raw)))
			d.UseNumber()
			if d.Decode(&value) == nil {
				out[f.Name] = value
			}
		}
	}
	return out
}

func (t Type) Missing(v Values) []Field {
	var missing []Field
	for _, f := range t.Fields {
		if f.Required && !f.Archived {
			raw := v[key(f.ID)]
			if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
				missing = append(missing, f)
			}
		}
	}
	return missing
}
