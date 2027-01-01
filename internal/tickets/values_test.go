package tickets

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/compat"
)

func TestTicketValues(t *testing.T) {
	for _, tc := range []struct{ kind, good, edge, bad string }{
		{"string", `"hello"`, `"` + strings.Repeat("a", 255) + `"`, `3`},
		{"integer", "-4", "9223372036854775807", "1.2"},
		{"decimal", "1.234567890123456789", "0", "1e400"},
		{"boolean", "true", "false", "1"},
		{"datetime", "123", "253402300799", "-1"},
		{"list", `"a"`, `"b"`, `"Blue"`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			typ := Type{Fields: []Field{{ID: 1, Name: "Color", Kind: tc.kind, Required: true, Items: []Item{{"a", "Blue", false}, {"b", "Red", false}, {"c", "Green", true}}}, {ID: 2, Name: "Old", Archived: true}}}
			read := func(name, value string, valid bool, now Values) Values {
				t.Helper()
				wrong := compat.Problems{}
				v := typ.Read(map[string]json.RawMessage{name: json.RawMessage(value)}, now, wrong)
				if (len(wrong) == 0) != valid {
					t.Fatalf("%s %s: %v", name, value, wrong)
				}
				return v
			}
			for _, value := range []string{tc.good, tc.edge} {
				v := read("Color", value, true, nil)
				b, _ := json.Marshal(typ.Shown(v)["Color"])
				if string(b) != value || len(typ.Missing(v)) != 0 {
					t.Fatalf("round trip %s: %s", value, b)
				}
				if len(typ.Missing(read("Color", "null", true, v))) != 1 {
					t.Error("still present")
				}
			}
			if tc.kind == "string" {
				v := read("Color", `"\ud800"`, true, nil)
				if string(v["1"]) != `"�"` {
					t.Errorf("unpaired surrogate retained: %s", v["1"])
				}
			}
			read("Color", tc.bad, false, nil)
			read("Old", tc.good, false, nil)
			read("Unknown", tc.good, false, nil)
			if tc.kind == "list" {
				v := Values{"1": json.RawMessage(`"c"`)}
				read("Color", `"c"`, false, nil)
				if typ.Shown(typ.Read(nil, v, compat.Problems{}))["Color"] != "c" {
					t.Error("lost archived item")
				}
			}
		})
	}
}

func TestTicketMultiline(t *testing.T) {
	typ := Type{Fields: []Field{{ID: 1, Name: "Details", Kind: "string", Multiline: true}}, States: []State{{ID: 1, Category: "submitted", Archived: true}, {ID: 2, Category: "submitted"}, {ID: 3, Category: "submitted"}}}
	first, ok := typ.First("submitted")
	if !ok || first.ID != 2 {
		t.Error("wrong first submitted state")
	}
	if _, ok := typ.First("resolved"); ok {
		t.Error("found absent state")
	}
	for _, n := range []int{compat.LongText, compat.LongText + 1} {
		raw, _ := json.Marshal("\n" + strings.Repeat("a", n-1))
		wrong := compat.Problems{}
		now := Values{"2": json.RawMessage("false")}
		out := typ.Read(map[string]json.RawMessage{"Details": raw}, now, wrong)
		if (len(wrong) == 0) != (n == compat.LongText) || len(now) != 1 || string(out["2"]) != "false" {
			t.Errorf("length %d: %v", n, wrong)
		}
	}
}
