package search

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func show(pieces []Piece) string {
	var b strings.Builder
	for _, p := range pieces {
		if p.Marked {
			b.WriteString("[" + p.Text + "]")
		} else {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func TestCut(t *testing.T) {
	t.Parallel()
	marked := map[string]bool{"refund": true, "Café": true, "שלום": true}
	for text, want := range map[string]string{
		"A refund,\n\nplease":  "A [refund], please",
		"refund refund":        "[refund] [refund]",
		"Café? <b>refund</b>":  "[Café]? <b>[refund]</b>",
		"nothing":              "nothing",
		"(שלום)":               "([שלום])",
		"prerefund unrefunded": "prerefund unrefunded",
	} {
		if got := show(cut(text, marked)); got != want {
			t.Errorf("cut(%q) = %q, want %q", text, got, want)
		}
	}
	long := show(cut(strings.Repeat("eins zwei ", 100)+"refund"+strings.Repeat(" drei vier", 100), marked))
	if !strings.HasPrefix(long, "…") || !strings.HasSuffix(long, "…") || !strings.Contains(long, "zwei [refund] drei") || utf8.RuneCountInString(long) > shown+4 {
		t.Errorf("a long text is %q", long)
	}
	// Without spaces it is cut between characters.
	for _, text := range []string{strings.Repeat("日本語", 200), strings.Repeat("é", 500), strings.Repeat("字", 300) + " refund"} {
		if got := show(cut(text, marked)); !utf8.ValidString(got) || utf8.RuneCountInString(got) > shown+4 {
			t.Errorf("%q is wrong or too long", got)
		}
	}
}
