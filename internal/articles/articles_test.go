package articles

import (
	"testing"
)

func TestMakeSlugAndSanitize(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		"Getting Started!":           "getting-started",
		"  Two-Factor  Setup (2FA) ": "two-factor-setup-2fa",
		"שלום עולם":                  "שלום-עולם",
		"   !!!   ":                  "article",
		"Safe\u202eBidi\u200fTitle":  "safebidititle",
	} {
		if got := makeSlug(input, "article"); got != want {
			t.Errorf("makeSlug(%q) = %q, want %q", input, got, want)
		}
	}

	htmlOut, textOut := sanitizeBody(`<h1>Guide</h1><script>evil()</script><p><a href="javascript:x()">bad</a> <a href="https://example.com">ok</a></p>`)
	if htmlOut != `<h1>Guide</h1><p>bad <a href="https://example.com">ok</a></p>` {
		t.Errorf("sanitizeBody html = %q", htmlOut)
	}
	if textOut == "" {
		t.Errorf("sanitizeBody text is empty")
	}
}
