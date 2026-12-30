package replies

import (
	"slices"
	"testing"
)

func TestFill(t *testing.T) {
	values := map[string]string{"user.name": "{{user.email}}", "user.email": "rosa@example.com", "user.first_name": "Rosa"}
	for _, c := range []struct {
		text, want string
		missing    []string
	}{
		{"Hi {{user.first_name}}!", "Hi Rosa!", nil},
		{`Hi {{ user.first_name | fallback: 'there' }}!`, "Hi Rosa!", nil},
		{`{{user.phone|fallback:"there"}} {{user.phone|fallback:'you'}}{{user.phone|fallback:""}}.`, "there you.", nil},
		{"{{user.name}}", "{{user.email}}", nil}, // not filled in again
		{"{{user.phone}} {{company.name}} {{user.phone}}", "{{user.phone}} {{company.name}} {{user.phone}}", []string{"{{user.phone}}", "{{company.name}}"}},
		{"{{ {user.email} }", "{{ {user.email} }", nil},
	} {
		got, missing := fill(c.text, values)
		if got != c.want || !slices.Equal(missing, c.missing) {
			t.Errorf("%s: got %q and %q", c.text, got, missing)
		}
	}
}

func TestUnknown(t *testing.T) {
	for _, text := range []string{"{{user.age}}", "{{}}", "{{user.name|upper}}", `{{user.name|fallback:there}}`, "{{ code }}"} {
		if unknown(text) == "" {
			t.Errorf("%s was taken", text)
		}
	}
	for _, text := range []string{"Hi", "{user.age}", "{{", `{{company.name|fallback:"your company"}}`} {
		if message := unknown(text); message != "" {
			t.Errorf("%s: %s", text, message)
		}
	}
	if firstWord(" Rosa \n Maria Almeida") != "Rosa" || firstWord("") != "" {
		t.Error("first word")
	}
}
