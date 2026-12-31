package server

import (
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/mailbox"
)

// letters is a site with a mailbox and an email from rosa@example.com, with an answer that waits.
func letters(t *testing.T) (s *site, ada *client, lead, conversation string) {
	t.Helper()
	s = newSite(t)
	ada = s.signIn("ada@example.com")
	ada.want(201, "POST", own+"/mailboxes", `{"name":"Support","address":"support@example.com"}`)
	var id int64
	if err := s.db.QueryRow(t.Context(), "SELECT id FROM mailboxes").Scan(&id); err != nil {
		t.Fatal(err)
	}
	got, err := (&mailbox.Service{DB: s.db}).Ingest(t.Context(), id, []byte("From: rosa@example.com\r\nTo: support@example.com\r\n\r\nHello\r\n\r\nOn Mon, Ada wrote:\r\n> An old line\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	conversation = got.ConversationID
	ada.want(200, "POST", "/conversations/"+conversation+"/reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Answer"}`)
	// Another test is about when answers are put in here.
	if _, err := s.db.Exec(t.Context(), `INSERT INTO email_outbox (mailbox_id, conversation_id, part_id, to_address, kind)
		SELECT $1, conversation_id, id, 'rosa@example.com', 'reply' FROM conversation_parts WHERE author_type = 'admin'`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(t.Context(), "SELECT id FROM contacts WHERE email = 'rosa@example.com'").Scan(&lead); err != nil {
		t.Fatal(err)
	}
	return
}

func (s *site) addresses() string {
	s.t.Helper()
	var all string
	if err := s.db.QueryRow(s.t.Context(), `SELECT concat((SELECT string_agg(from_address, ',') FROM email_messages), ' / ',
		(SELECT string_agg(to_address, ',') FROM email_outbox WHERE cancelled_at IS NULL))`).Scan(&all); err != nil {
		s.t.Fatal(err)
	}
	return all
}

func TestMergingKeepsAnswersThatWait(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, user, want string }{
		{"the same address", `"email":"rosa@example.com",`, "rosa@example.com / rosa@example.com"},
		{"no address", ``, "rosa@example.com / rosa@example.com"},
		{"another address", `"email":"r.diaz@example.com",`, "r.diaz@example.com / r.diaz@example.com"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, ada, lead, _ := letters(t)
			user := ada.want(200, "POST", "/contacts", `{`+c.user+`"role":"user","external_id":"r1"}`).at("id").(string)
			ada.want(200, "POST", "/contacts/merge", `{"from":"`+lead+`","into":"`+user+`"}`)
			equal(t, "addresses after merging", s.addresses(), c.want)
			ada.want(200, "DELETE", "/contacts/"+user, "")
			equal(t, "addresses after deleting", s.addresses(), " / ")
		})
	}
}

func TestDeletingOneOfTwoWithTheSameAddress(t *testing.T) {
	t.Parallel()
	s, ada, _, _ := letters(t)
	other := ada.want(200, "POST", "/contacts", `{"role":"lead","email":"rosa@example.com"}`).at("id").(string)
	ada.want(200, "DELETE", "/contacts/"+other, "")
	equal(t, "addresses", s.addresses(), "rosa@example.com / rosa@example.com")
}

func TestQuotedTextIsOnlyInTheOpenConversation(t *testing.T) {
	t.Parallel()
	_, ada, _, conversation := letters(t)
	equal(t, "in the list", len(ada.want(200, "GET", own+"/inbox", "").at("conversations", 0, "emailParts").([]any)), 0)
	quoted := ada.want(200, "GET", own+"/inbox/"+conversation, "").at("emailParts", 0, "quotedHtml").(string)
	if !strings.Contains(quoted, "An old line") {
		t.Errorf("the quoted text is %q", quoted)
	}
}
