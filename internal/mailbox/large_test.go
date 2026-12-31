package mailbox_test

import (
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/mailbox"
)

// Anyone can send these. Looking at the rest of the email again for each line or tag would
// take hours, so this wouldn't end.
func TestLargeEmailsAreReadInOnePass(t *testing.T) {
	t.Parallel()
	many := strings.Repeat
	for name, email := range map[string]string{
		"blank lines":  "\r\n" + many("\n", 5<<20) + "end",
		"quoted lines": "\r\nstart\n" + many(">\n", 2<<20) + "end",
		"text":         "\r\nstart\n" + many("An ordinary line of a log file.\n", 400_000) + "end",
		"quotes":       "Content-Type: text/html\r\n\r\nstart" + many("<p class=gmail_quote>", 200_000) + "<p>end",
		"references":   "References:" + many(" <a@example.com>", 200_000) + "\r\n\r\nend",
		"recipients":   "To: a@example.com" + many(", a@example.com", 100_000) + "\r\n\r\nend",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := mailbox.ParseRaw([]byte("From: rosa@example.com\r\n" + email))
			if err != nil {
				t.Fatal(err)
			}
			if got.BodyText == "" || len(got.References) > 50 || len(got.EnvelopeTo) > 1 {
				t.Errorf("text %d, references %d, recipients %d", len(got.BodyText), len(got.References), len(got.EnvelopeTo))
			}
		})
	}
}
