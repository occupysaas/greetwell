package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func newEmailSite(t *testing.T) *site {
	t.Helper()
	db := storetest.New(t)
	handler, err := New(Config{App: fstest.MapFS{}, DB: db, Live: running(t, db), Email: true, URL: "https://help.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s := &site{t: t, url: srv.URL, db: db}
	s.ada = s.addUser("ada@example.com", "Ada Bello", true)
	s.mei = s.addUser("mei@example.com", "Mei Tanaka", false)
	return s
}

func TestMailboxAPIAndEndToEndFlow(t *testing.T) {
	t.Parallel()
	s := newEmailSite(t)
	anon := s.anonymous()
	ada := s.signIn("ada@example.com")
	mei := s.signIn("mei@example.com")

	// Anonymous gets 401; non-admin Mei gets 403.
	anon.want(401, "GET", "/api/greetwell/1/mailboxes", "")
	anon.want(401, "GET", "/api/greetwell/1/mailboxes/ignored", "")
	mei.want(403, "GET", "/api/greetwell/1/mailboxes", "")
	mei.want(403, "POST", "/api/greetwell/1/mailboxes", `{"name":"Support","address":"support@example.com"}`)
	mei.want(403, "GET", "/api/greetwell/1/mailboxes/ignored", "")

	// Ada creates a default mailbox and receives a one-time ingest token.
	created := ada.want(201, "POST", "/api/greetwell/1/mailboxes",
		`{"name":"Support","address":"support@example.com","reply_domain":"mail.example.com","is_default":true,"handoff_delay_seconds":60}`)
	mbID := created.at("id").(string)
	token := created.at("ingest_token").(string)
	if !strings.HasPrefix(token, "gw_in_") {
		t.Fatalf("unexpected ingest_token %q", token)
	}

	// List never leaks secrets or ingest_token.
	listed := ada.want(200, "GET", "/api/greetwell/1/mailboxes", "")
	rawList, _ := json.Marshal(listed.body)
	if strings.Contains(string(rawList), token) || strings.Contains(string(rawList), "reply_secret") {
		t.Fatalf("mailbox list leaked secret: %s", rawList)
	}

	// Inbound without token or with wrong token -> 401.
	rawEmail := "From: Rosa Diaz <rosa@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: Need help with order\r\n" +
		"Message-ID: <order-1@example.com>\r\n\r\n" +
		"Where is my order?\r\n"

	postInbound := func(tok, contentType string, body []byte) *http.Response {
		t.Helper()
		req, err := http.NewRequest("POST", s.url+"/api/greetwell/1/mailboxes/"+mbID+"/inbound", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		req.Header.Set("Content-Type", contentType)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	res := postInbound("", "message/rfc822", []byte(rawEmail))
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("missing token status = %d, want 401", res.StatusCode)
	}
	res = postInbound("gw_in_wrong", "message/rfc822", []byte(rawEmail))
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("wrong token status = %d, want 401", res.StatusCode)
	}

	// Deliver inbound email via raw message/rfc822 with valid Bearer token.
	res = postInbound(token, "message/rfc822", []byte(rawEmail))
	var ingested map[string]any
	if err := json.NewDecoder(res.Body).Decode(&ingested); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 || ingested["status"] != "created" {
		t.Fatalf("inbound status=%d body=%v", res.StatusCode, ingested)
	}
	convID := ingested["conversation_id"].(string)

	// Ada writes BOTH a private note and a public reply on the conversation.
	ada.want(200, "POST", "/conversations/"+convID+"/reply",
		`{"message_type":"note","type":"admin","admin_id":"1","body":"INTERNAL ONLY DO NOT SEND"}`)
	ada.want(200, "POST", "/conversations/"+convID+"/reply",
		`{"message_type":"comment","type":"admin","admin_id":"1","body":"Your order ships today!"}`)

	// Deliver outbox via mailtest SMTP server.
	smtpSrv := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtpSrv.Addr, From: "Greetwell <noreply@example.com>", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}
	worker := mailbox.Worker{DB: s.db, Mail: sender, Now: func() time.Time { return time.Now().Add(time.Second) }}
	if err := worker.SendDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	msgs := smtpSrv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("SMTP got %d emails, want 1", len(msgs))
	}
	if strings.Contains(msgs[0].Data, "INTERNAL ONLY DO NOT SEND") {
		t.Fatal("private note was sent by email!")
	}
	if !strings.Contains(msgs[0].Data, "Your order ships today!") {
		t.Fatalf("public reply missing from outbound email:\n%s", msgs[0].Data)
	}

	// Item 5: SMTP refusal records error and surfaces it in /api/greetwell/1/inbox/{id} emailParts.
	smtpSrv.Answer("RCPT", "550 5.1.1 User unknown")
	ada.want(200, "POST", "/conversations/"+convID+"/reply",
		`{"message_type":"comment","type":"admin","admin_id":"1","body":"Checking back in"}`)
	if err := worker.SendDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	smtpSrv.Answer("RCPT", "ok")
	inboxItem := ada.want(200, "GET", "/api/greetwell/1/inbox/"+convID, "")
	sendErr, _ := inboxItem.at("emailParts", 0, "sendError").(string)
	if !strings.Contains(sendErr, "550") || !strings.Contains(sendErr, "User unknown") {
		t.Fatalf("inbox item missing SMTP sendError: %q", sendErr)
	}

	// Send an auto-reply over JSON inbound -> ignored and visible to Ada on /mailboxes/ignored.
	jsonPayload, _ := json.Marshal(map[string]string{
		"raw": "From: Rosa Diaz <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Out of Office\r\n" +
			"Message-ID: <ooo-http@example.com>\r\nAuto-Submitted: auto-replied\r\n\r\nAway until Monday.\r\n",
	})
	res = postInbound(token, "application/json", jsonPayload)
	var ignoredRes map[string]any
	if err := json.NewDecoder(res.Body).Decode(&ignoredRes); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 || ignoredRes["status"] != "ignored" || ignoredRes["reason"] != "auto_submitted" {
		t.Fatalf("expected ignored auto_submitted, got %d %v", res.StatusCode, ignoredRes)
	}
	ignoredList := ada.want(200, "GET", "/api/greetwell/1/mailboxes/ignored", "")
	equal(t, "ignored reason", ignoredList.at("ignored_emails", 0, "reason"), "auto_submitted")

	// Rotate token invalidates old token and accepts new one.
	rotated := ada.want(200, "POST", "/api/greetwell/1/mailboxes/"+mbID+"/rotate-token", "")
	newToken := rotated.at("ingest_token").(string)
	res = postInbound(token, "message/rfc822", []byte(rawEmail))
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("old token after rotate status = %d, want 401", res.StatusCode)
	}
	res = postInbound(newToken, "message/rfc822", []byte(rawEmail))
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("new token after rotate status = %d, want 200", res.StatusCode)
	}

	// Item 2 (inbox quotedHtml) + GDPR redaction clears quoted_html, subject, and outbox subject.
	quotedRaw := "From: Rosa Diaz <rosa@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: Sensitive subject\r\n" +
		"Message-ID: <redact-quoted@example.com>\r\n\r\n" +
		"Visible line\r\n\r\nOn Mon, Someone wrote:\r\n> Secret quoted PII\r\n"
	res = postInbound(newToken, "message/rfc822", []byte(quotedRaw))
	var quotedRes map[string]any
	if err := json.NewDecoder(res.Body).Decode(&quotedRes); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 || quotedRes["status"] != "created" {
		t.Fatalf("quoted inbound failed: %d %v", res.StatusCode, quotedRes)
	}
	qConvID := quotedRes["conversation_id"].(string)
	qPartID := quotedRes["part_id"].(string)

	// Inbox endpoint exposes quotedHtml before redaction.
	quotedInbox := ada.want(200, "GET", "/api/greetwell/1/inbox/"+qConvID, "")
	rawQuotedInbox, _ := json.Marshal(quotedInbox.body)
	if !strings.Contains(string(rawQuotedInbox), "Secret quoted PII") {
		t.Fatalf("inbox item missing quotedHtml: %s", rawQuotedInbox)
	}

	// Queue a reply in email_outbox carrying the original subject before redacting source.
	ada.want(200, "POST", "/conversations/"+qConvID+"/reply",
		`{"message_type":"comment","type":"admin","admin_id":"1","body":"Looking into it"}`)
	ada.want(200, "POST", "/conversations/redact",
		`{"type":"source","conversation_id":"`+qConvID+`","source_id":"`+qPartID+`"}`)
	var storedQuoted *string
	var storedSubject, outboxSubject string
	if err := s.db.QueryRow(t.Context(), `SELECT quoted_html, subject FROM email_messages WHERE part_id = $1`, qPartID).
		Scan(&storedQuoted, &storedSubject); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(t.Context(), `SELECT subject FROM email_outbox WHERE conversation_id = $1 ORDER BY id DESC LIMIT 1`, qConvID).
		Scan(&outboxSubject); err != nil {
		t.Fatal(err)
	}
	if storedQuoted != nil || storedSubject != "" || outboxSubject != "" {
		t.Fatalf("redaction left data: quoted_html=%v subject=%q outboxSubject=%q", storedQuoted, storedSubject, outboxSubject)
	}

	// Update and delete mailbox; verify audit log recorded added/changed/deleted.
	ada.want(200, "PUT", "/api/greetwell/1/mailboxes/"+mbID,
		`{"name":"Customer Care","address":"support@example.com","reply_domain":"mail.example.com","enabled":true,"is_default":true,"handoff_delay_seconds":90}`)
	ada.want(204, "DELETE", "/api/greetwell/1/mailboxes/"+mbID, "")

	logRes := ada.want(200, "GET", "/api/greetwell/1/log?kind=settings", "")
	rawLog, _ := json.Marshal(logRes.body)
	for _, action := range []string{"mailbox_added", "mailbox_changed", "mailbox_deleted"} {
		if !strings.Contains(string(rawLog), action) {
			t.Fatalf("audit log missing %q: %s", action, rawLog)
		}
	}
}

// Item 10: Without SMTP configured (Email: false), replying to a conversation
// must NOT pile up rows in email_outbox.
func TestNoOutboxWithoutSMTP(t *testing.T) {
	t.Parallel()
	s := newSite(t) // Email: false
	ada := s.signIn("ada@example.com")

	created := ada.want(201, "POST", "/api/greetwell/1/mailboxes",
		`{"name":"Support","address":"support@example.com","is_default":true}`)
	mbID := created.at("id").(string)
	token := created.at("ingest_token").(string)

	req, _ := http.NewRequest("POST", s.url+"/api/greetwell/1/mailboxes/"+mbID+"/inbound", bytes.NewReader([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Hi\r\nMessage-ID: <nosmtp@example.com>\r\n\r\nHello\r\n")))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "message/rfc822")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ingested map[string]any
	_ = json.NewDecoder(res.Body).Decode(&ingested)
	_ = res.Body.Close()
	convID := ingested["conversation_id"].(string)

	ada.want(200, "POST", "/conversations/"+convID+"/reply",
		`{"message_type":"comment","type":"admin","admin_id":"1","body":"We got it"}`)

	var outboxCount int
	if err := s.db.QueryRow(t.Context(), `SELECT count(*) FROM email_outbox`).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 0 {
		t.Fatalf("email_outbox has %d rows when SMTP is unconfigured, want 0", outboxCount)
	}
}

// Item 11: Deleting a contact who shares a conversation with another contact
// must scrub all of their address, subject, quoted text, and outbox rows.
func TestDeleteContactInMultiContactThreadPurgesEmailData(t *testing.T) {
	t.Parallel()
	s := newEmailSite(t)
	ada := s.signIn("ada@example.com")

	created := ada.want(201, "POST", "/api/greetwell/1/mailboxes",
		`{"name":"Support","address":"support@example.com","is_default":true}`)
	mbID := created.at("id").(string)
	token := created.at("ingest_token").(string)

	// Contact A starts an email conversation with subject & quoted text.
	req, _ := http.NewRequest("POST", s.url+"/api/greetwell/1/mailboxes/"+mbID+"/inbound", bytes.NewReader([]byte(
		"From: Alice Secret <alice-secret@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Alice Private Subject\r\n"+
			"Message-ID: <alice-shared-1@example.com>\r\n\r\n"+
			"Alice message\r\n\r\nOn Mon, Bob wrote:\r\n> Alice secret quote\r\n")))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "message/rfc822")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ingested map[string]any
	_ = json.NewDecoder(res.Body).Decode(&ingested)
	_ = res.Body.Close()
	convID := ingested["conversation_id"].(string)

	// Add Contact B to the same conversation so the conversation survives Alice's deletion.
	bobID := ada.contact(`{"email":"bob@example.com","name":"Bob"}`)
	ada.want(200, "POST", "/conversations/"+convID+"/customers",
		`{"admin_id":"1","customer":{"intercom_user_id":"`+bobID+`"}}`)

	// Ada replies (queued & delivered to Alice, putting Alice's address in email_outbox & outbound email_messages).
	ada.want(200, "POST", "/conversations/"+convID+"/reply",
		`{"message_type":"comment","type":"admin","admin_id":"1","body":"Reply to Alice"}`)
	smtpSrv := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtpSrv.Addr, From: "Greetwell <noreply@example.com>", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := (mailbox.Worker{DB: s.db, Mail: sender, Now: func() time.Time { return time.Now().Add(time.Second) }}).SendDue(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Delete Alice.
	var aliceID string
	if err := s.db.QueryRow(t.Context(), `SELECT id FROM contacts WHERE email = 'alice-secret@example.com'`).Scan(&aliceID); err != nil {
		t.Fatal(err)
	}
	ada.want(200, "DELETE", "/contacts/"+aliceID, "")

	// Conversation survives because Bob is still in it.
	ada.want(200, "GET", "/conversations/"+convID, "")

	// ZERO trace of Alice's address, subject, or quoted text may remain in email tables.
	var dump string
	if err := s.db.QueryRow(t.Context(), `SELECT
		coalesce((SELECT string_agg(m::text, ' ') FROM email_messages m), '') || ' ' ||
		coalesce((SELECT string_agg(o::text, ' ') FROM email_outbox o), '') || ' ' ||
		coalesce((SELECT string_agg(i::text, ' ') FROM ignored_emails i), '')`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"alice-secret@example.com", "Alice Private Subject", "Alice secret quote"} {
		if strings.Contains(dump, forbidden) {
			t.Fatalf("deleted contact data %q remained in email tables: %s", forbidden, dump)
		}
	}
}
