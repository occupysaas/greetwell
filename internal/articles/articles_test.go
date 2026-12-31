package articles

import (
	"strings"
	"testing"
)

func TestMakeSlugAndSanitize(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		"Getting Started!":           "getting-started",
		"  Two-Factor  Setup (2FA) ": "two-factor-setup-2fa",
		"שלום עולם":                  "שלום-עולם",
		"हिन्दी में":                 "हिन्दी-में",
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

// A capital letter and its small one can differ in length.
func TestSnippetWithLettersOfOtherLengths(t *testing.T) {
	t.Parallel()
	for _, letter := range []string{"Ⱥ", "İ", "K", "ẞ"} {
		text := strings.Repeat(letter+" ", 200) + "brake " + strings.Repeat("x ", 100)
		if got := buildSnippet(text, []string{"brake"}); !strings.Contains(got, "brake") {
			t.Errorf("the snippet after %s lacks the word: %q", letter, got)
		}
	}
}
