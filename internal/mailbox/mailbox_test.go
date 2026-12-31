package mailbox_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/conversations"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/retention"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func TestReplyAddressFormatAndVerify(t *testing.T) {
	t.Parallel()
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)

	for _, convID := range []int64{1, 42, 999999, math.MaxInt64} {
		addr := mailbox.FormatReplyAddress(convID, 7, secret, "mail.example.com")
		local, domain, ok := strings.Cut(addr, "@")
		if !ok || domain != "mail.example.com" {
			t.Fatalf("unexpected address %q", addr)
		}
		// RFC 5321 local-part limit is 64 octets.
		if len(local) > 64 {
			t.Fatalf("local-part too long (%d > 64): %q", len(local), local)
		}
		// Must include 128-bit base32 tag (26 chars).
		_, tag, ok := strings.Cut(strings.TrimPrefix(local, "reply+"), "-")
		if !ok || len(tag) != 26 {
			t.Fatalf("expected 26-char (128-bit) base32 tag, got %q", tag)
		}
		gotID, ok := mailbox.ParseReplyAddress(addr, 7, secret)
		if !ok || gotID != convID {
			t.Fatalf("ParseReplyAddress(%q) = (%d, %v), want (%d, true)", addr, gotID, ok, convID)
		}
		// Case-insensitive across mail relays.
		gotID, ok = mailbox.ParseReplyAddress(strings.ToUpper(addr), 7, secret)
		if !ok || gotID != convID {
			t.Fatalf("uppercase ParseReplyAddress failed: (%d, %v)", gotID, ok)
		}
		// Wrong mailbox ID rejected.
		if _, ok := mailbox.ParseReplyAddress(addr, 8, secret); ok {
			t.Fatal("accepted address with wrong mailbox ID")
		}
		// Wrong secret rejected.
		otherSecret := make([]byte, 32)
		_, _ = rand.Read(otherSecret)
		if _, ok := mailbox.ParseReplyAddress(addr, 7, otherSecret); ok {
			t.Fatal("accepted address with wrong secret")
		}
		// Tampered tag rejected.
		tampered := addr[:len(local)-1] + toggleChar(addr[len(local)-1]) + "@" + domain
		if _, ok := mailbox.ParseReplyAddress(tampered, 7, secret); ok {
			t.Fatalf("accepted tampered address %q", tampered)
		}
	}
}

func toggleChar(b byte) string {
	if b == 'a' {
		return "b"
	}
	return "a"
}

func TestParseRawSanitizesHTMLStripsQuotesAndAttachments(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	altPart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type": {`text/html; charset="utf-8"`},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = altPart.Write([]byte(`<div><p>Hello <script>alert(1)</script><a href="javascript:evil()">bad</a> <a href="https://example.com">good</a></p></div>
<div class="gmail_signature">-- <br>Ada</div>
<div class="gmail_quote"><blockquote>Previous thread <script>xss()</script></blockquote></div>`))

	// Attachment with right-to-left override bidi character in filename.
	attPart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain"},
		"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": "invoice\u202etxt.pdf"})},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = attPart.Write([]byte(base64.StdEncoding.EncodeToString([]byte("receipt data"))))
	_ = mw.Close()

	raw := "From: Rosa Diaz <rosa@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: =?utf-8?Q?Order_#42?=\r\n" +
		"Message-ID: <msg-1@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		`Content-Type: multipart/mixed; boundary="` + mw.Boundary() + "\"\r\n\r\n" +
		buf.String()

	parsed, err := mailbox.ParseRaw([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Subject != "Order #42" {
		t.Fatalf("Subject = %q, want Order #42", parsed.Subject)
	}
	if strings.Contains(parsed.BodyHTML, "script") || strings.Contains(parsed.BodyHTML, "javascript:") {
		t.Fatalf("XSS leaked into BodyHTML: %s", parsed.BodyHTML)
	}
	if strings.Contains(parsed.BodyHTML, "Previous thread") {
		t.Fatalf("quoted block was not stripped from BodyHTML: %s", parsed.BodyHTML)
	}
	if strings.Contains(parsed.BodyHTML, "Ada") {
		t.Fatalf("signature was not stripped from BodyHTML: %s", parsed.BodyHTML)
	}
	if !strings.Contains(parsed.QuotedHTML, "Previous thread") || strings.Contains(parsed.QuotedHTML, "xss") {
		t.Fatalf("QuotedHTML not preserved cleanly: %s", parsed.QuotedHTML)
	}
	if len(parsed.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(parsed.Attachments))
	}
	if strings.ContainsRune(parsed.Attachments[0].Name, '\u202e') {
		t.Fatalf("bidi override not stripped from attachment name: %q", parsed.Attachments[0].Name)
	}
}

func setupMailbox(t *testing.T, db *pgxpool.Pool, address string, isDefault bool, delay int) (int64, []byte) {
	t.Helper()
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	var id int64
	err := db.QueryRow(t.Context(), `INSERT INTO mailboxes
		(name, address, reply_domain, reply_secret, enabled, is_default, handoff_delay_seconds)
		VALUES ('Support', $1, 'mail.example.com', $2, true, $3, $4) RETURNING id`,
		address, secret, isDefault, delay).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, secret
}

func TestIngestStartsClocksAndNotifications(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	// Add an administrator opted into unassigned notifications so N1 fires on new inbound emails.
	if _, err := auth.AddUser(ctx, db, auth.User{Email: "ada@example.com", Name: "Ada", Administrator: true}, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO notification_settings (person, kind, choice) VALUES (1, 'unassigned', 'all')`); err != nil {
		t.Fatal(err)
	}
	// Configure a standard V7 first-reply SLA of 30 minutes.
	if _, err := db.Exec(ctx, `INSERT INTO response_times (team, zone, hours, holidays, first_reply) VALUES (NULL, 'UTC', '[]', '[]', 30)`); err != nil {
		t.Fatal(err)
	}
	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	raw := "From: Rosa Diaz <rosa@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: Flat tyre\r\n" +
		"Message-ID: <rosa-1@example.com>\r\n\r\n" +
		"My rear tyre went flat on the way to work.\r\n"

	res, err := svc.Ingest(ctx, mbID, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "created" || res.ConversationID == "" {
		t.Fatalf("unexpected ingest result: %+v", res)
	}
	convID, _ := strconv.ParseInt(res.ConversationID, 10, 64)

	// V7 response-target clock must be running (due_at set + response_clocks row).
	var dueAt *time.Time
	var clockCount int
	if err := db.QueryRow(ctx, `SELECT due_at, (SELECT count(*) FROM response_clocks WHERE conversation_id = $1) FROM conversations WHERE id = $1`, convID).
		Scan(&dueAt, &clockCount); err != nil {
		t.Fatal(err)
	}
	if dueAt == nil || clockCount == 0 {
		t.Fatalf("V7 SLA clock did not start: dueAt=%v clockCount=%d", dueAt, clockCount)
	}

	// N1 notification must be recorded for Ada.
	var notifCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE conversation_id = $1`, convID).Scan(&notifCount); err != nil {
		t.Fatal(err)
	}
	if notifCount == 0 {
		t.Fatal("N1 notification was not created for inbound email")
	}

	// Duplicate Message-ID must be idempotent.
	dup, err := svc.Ingest(ctx, mbID, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if dup.Status != "duplicate" || dup.ConversationID != res.ConversationID {
		t.Fatalf("duplicate result = %+v, want duplicate of %s", dup, res.ConversationID)
	}
}

func TestStrictThreadingNoSubjectFallbackAndStrangerIsolation(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	mbID, secret := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	// 1. Original customer email starts conversation A.
	first, err := svc.Ingest(ctx, mbID, []byte(
		"From: Rosa Diaz <rosa@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Broken chain\r\n"+
			"Message-ID: <rosa-orig@example.com>\r\n\r\n"+
			"My bike chain snapped.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "created" {
		t.Fatalf("first = %+v, want created", first)
	}
	convA, _ := strconv.ParseInt(first.ConversationID, 10, 64)

	// 2. Same customer, exact same subject, NO In-Reply-To / References / reply-address ->
	// MUST start a brand new conversation (no sender+subject fallback).
	noHeader, err := svc.Ingest(ctx, mbID, []byte(
		"From: Rosa Diaz <rosa@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Re: Broken chain\r\n"+
			"Message-ID: <rosa-no-ref@example.com>\r\n\r\n"+
			"Separate email with matching subject only.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if noHeader.Status != "created" || noHeader.ConversationID == first.ConversationID {
		t.Fatalf("subject-only email threaded into %s (status=%s); must start a new conversation", noHeader.ConversationID, noHeader.Status)
	}

	// 3. Stranger forwarding/replying with valid In-Reply-To & References of Rosa's conversation ->
	// MUST start a brand new conversation (sender participation check).
	strangerByRef, err := svc.Ingest(ctx, mbID, []byte(
		"From: Stranger <stranger@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Fwd: Broken chain\r\n"+
			"Message-ID: <stranger-ref@example.com>\r\n"+
			"In-Reply-To: <rosa-orig@example.com>\r\n"+
			"References: <rosa-orig@example.com>\r\n\r\n"+
			"I got this forwarded email and am replying.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strangerByRef.Status != "created" || strangerByRef.ConversationID == first.ConversationID {
		t.Fatalf("stranger with valid In-Reply-To threaded into %s; must start a new conversation", strangerByRef.ConversationID)
	}

	// 4. Stranger sending to the valid signed Reply-To address of Rosa's conversation ->
	// MUST ALSO start a brand new conversation (sender participation check).
	signedReplyTo := mailbox.FormatReplyAddress(convA, mbID, secret, "mail.example.com")
	strangerByAddr, err := svc.Ingest(ctx, mbID, []byte(
		"From: Stranger Two <stranger2@example.com>\r\n"+
			"To: "+signedReplyTo+"\r\n"+
			"Subject: Re: Broken chain\r\n"+
			"Message-ID: <stranger-addr@example.com>\r\n\r\n"+
			"Replying to a forwarded reply-to address.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strangerByAddr.Status != "created" || strangerByAddr.ConversationID == first.ConversationID {
		t.Fatalf("stranger with valid signed reply-address threaded into %s; must start a new conversation", strangerByAddr.ConversationID)
	}

	// 5. Original participant replying to signed reply-address -> DOES thread into convA.
	rosaByAddr, err := svc.Ingest(ctx, mbID, []byte(
		"From: Rosa Diaz <rosa@example.com>\r\n"+
			"To: "+signedReplyTo+"\r\n"+
			"Subject: Re: Broken chain\r\n"+
			"Message-ID: <rosa-reply-addr@example.com>\r\n\r\n"+
			"Here is a photo description.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if rosaByAddr.Status != "replied" || rosaByAddr.ConversationID != first.ConversationID {
		t.Fatalf("participant reply via signed address = %+v, want replied to %s", rosaByAddr, first.ConversationID)
	}

	// 6. Original participant replying via In-Reply-To -> DOES thread into convA.
	rosaByRef, err := svc.Ingest(ctx, mbID, []byte(
		"From: Rosa Diaz <rosa@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Re: Broken chain\r\n"+
			"Message-ID: <rosa-reply-ref@example.com>\r\n"+
			"In-Reply-To: <rosa-orig@example.com>\r\n\r\n"+
			"Follow-up via In-Reply-To.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if rosaByRef.Status != "replied" || rosaByRef.ConversationID != first.ConversationID {
		t.Fatalf("participant reply via In-Reply-To = %+v, want replied to %s", rosaByRef, first.ConversationID)
	}
}

func TestSuppressionRecordsAllIgnoredReasons(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	// Insert a blocked contact.
	if _, err := db.Exec(ctx, `INSERT INTO contacts (id, role, email, blocked) VALUES ('000000000000000000000001', 'lead', 'blocked@example.com', true)`); err != nil {
		t.Fatal(err)
	}
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	cases := []struct {
		name   string
		reason string
		raw    string
	}{
		{
			name:   "N1 notification reply",
			reason: mailbox.ReasonNotificationReply,
			raw: "From: Ada <ada@example.com>\r\nTo: support@example.com\r\nSubject: Re: New message\r\n" +
				"Message-ID: <n1-reply@example.com>\r\nIn-Reply-To: <notification-99@help.example.com>\r\n\r\nThanks!\r\n",
		},
		{
			name:   "Auto-Submitted out-of-office",
			reason: mailbox.ReasonAutoSubmitted,
			raw: "From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Out of office\r\n" +
				"Message-ID: <ooo-1@example.com>\r\nAuto-Submitted: auto-replied\r\n\r\nI am away.\r\n",
		},
		{
			name:   "Precedence bulk",
			reason: mailbox.ReasonPrecedence,
			raw: "From: News <news@example.com>\r\nTo: support@example.com\r\nSubject: Weekly update\r\n" +
				"Message-ID: <bulk-1@example.com>\r\nPrecedence: bulk\r\n\r\nNewsletter.\r\n",
		},
		{
			name:   "Bounce DSN",
			reason: mailbox.ReasonBounce,
			raw: "Return-Path: <>\r\nFrom: MAILER-DAEMON@example.com\r\nTo: support@example.com\r\n" +
				"Subject: Undelivered Mail\r\nMessage-ID: <dsn-1@example.com>\r\n\r\n550 User unknown.\r\n",
		},
		{
			name:   "Self sender",
			reason: mailbox.ReasonSelfSender,
			raw: "From: support@example.com\r\nTo: support@example.com\r\nSubject: Loop\r\n" +
				"Message-ID: <self-1@example.com>\r\n\r\nLoop test.\r\n",
		},
		{
			name:   "Blocked contact",
			reason: mailbox.ReasonBlockedContact,
			raw: "From: blocked@example.com\r\nTo: support@example.com\r\nSubject: Spam\r\n" +
				"Message-ID: <blocked-1@example.com>\r\n\r\nBuy now.\r\n",
		},
		{
			name:   "Empty body",
			reason: mailbox.ReasonEmptyBody,
			raw: "From: empty@example.com\r\nTo: support@example.com\r\nSubject: Empty\r\n" +
				"Message-ID: <empty-1@example.com>\r\n\r\n   \r\n\r\n",
		},
		{
			name:   "Unparseable too many MIME parts",
			reason: mailbox.ReasonParseError,
			raw:    buildManyPartsEmail(55),
		},
	}

	for _, tc := range cases {
		res, err := svc.Ingest(ctx, mbID, []byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.Status != "ignored" || res.Reason != tc.reason || res.IgnoredID == "" {
			t.Fatalf("%s: got %+v, want ignored reason=%q", tc.name, res, tc.reason)
		}
	}

	// Zero conversations must have been created.
	var convCount, ignoredCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM conversations`).Scan(&convCount); err != nil {
		t.Fatal(err)
	}
	if convCount != 0 {
		t.Fatalf("conversations = %d, want 0", convCount)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM ignored_emails`).Scan(&ignoredCount); err != nil {
		t.Fatal(err)
	}
	if ignoredCount != len(cases) {
		t.Fatalf("ignored_emails = %d, want %d", ignoredCount, len(cases))
	}

	// Deleting the blocked contact must also purge their ignored_emails row.
	if _, err := db.Exec(ctx, `DELETE FROM contacts WHERE id = '000000000000000000000001'`); err != nil {
		t.Fatal(err)
	}
	var remainingBlocked int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM ignored_emails WHERE from_address = 'blocked@example.com'`).Scan(&remainingBlocked); err != nil {
		t.Fatal(err)
	}
	if remainingBlocked != 0 {
		t.Fatalf("ignored_emails still contains deleted contact's address (%d rows)", remainingBlocked)
	}
}

func TestOutboundRepliesPrivateNotesNeverSentAndWidgetHandoff(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	if _, err := auth.AddUser(ctx, db, auth.User{Email: "ada@example.com", Name: "Ada Bello", Administrator: true}, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	smtpSrv := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtpSrv.Addr, From: "Greetwell <noreply@example.com>", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}

	mbID, secret := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	// 1. Ingest customer email -> conversation created.
	res, err := svc.Ingest(ctx, mbID, []byte(
		"From: Rosa Diaz <rosa@example.com>\r\n"+
			"To: support@example.com\r\n"+
			"Subject: Brake squeak\r\n"+
			"Message-ID: <rosa-brake@example.com>\r\n\r\n"+
			"My front brake squeaks.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	convID, _ := strconv.ParseInt(res.ConversationID, 10, 64)

	// 2. Write a private note AND forcibly attempt both EnqueueReply and a direct
	// email_outbox row pointing at the note part — private notes MUST NEVER be sent!
	var notePartID int64
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'note', false, 'admin', 1, '<p>SECRET PRIVATE NOTE</p>', 'SECRET PRIVATE NOTE', 'open')
			RETURNING id`, convID).Scan(&notePartID); err != nil {
			return err
		}
		if err := mailbox.EnqueueReply(ctx, tx, convID, notePartID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var outboxCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM email_outbox WHERE part_id = $1`, notePartID).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 0 {
		t.Fatal("EnqueueReply queued a private note!")
	}
	// Even if a rogue outbox row points at a private note, Worker must cancel it and never send it.
	if _, err := db.Exec(ctx, `INSERT INTO email_outbox (mailbox_id, conversation_id, part_id, to_address, subject, kind, send_at)
		VALUES ($1, $2, $3, 'rosa@example.com', 'Brake squeak', 'reply', now() - interval '1 minute')`,
		mbID, convID, notePartID); err != nil {
		t.Fatal(err)
	}

	// 3. Write a public teammate reply + attachment, enqueue it, and run Worker.SendDue.
	var pubPartID int64
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>Bring it in tomorrow!</p>', 'Bring it in tomorrow!', 'open')
			RETURNING id`, convID).Scan(&pubPartID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_files (id, part_id, position, name, content_type, data)
			VALUES ('abcdef0123456789abcdef01', $1, 0, 'checklist.txt', 'text/plain', $2)`, pubPartID, []byte("check pads")); err != nil {
			return err
		}
		return mailbox.EnqueueReply(ctx, tx, convID, pubPartID)
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().Add(time.Second)
	worker := mailbox.Worker{DB: db, Mail: sender, Now: func() time.Time { return now }}
	if err := worker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}

	msgs := smtpSrv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("SMTP received %d messages, want 1 (only public reply, never private note)", len(msgs))
	}
	if strings.Contains(msgs[0].Data, "SECRET PRIVATE NOTE") {
		t.Fatal("private note leaked into outbound email!")
	}
	parsedOut, err := netmail.ReadMessage(strings.NewReader(msgs[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if parsedOut.Header.Get("Auto-Submitted") != "" {
		t.Fatalf("customer reply must not carry Auto-Submitted header, got %q", parsedOut.Header.Get("Auto-Submitted"))
	}
	if got := parsedOut.Header.Get("In-Reply-To"); got != "<rosa-brake@example.com>" {
		t.Fatalf("In-Reply-To = %q, want <rosa-brake@example.com>", got)
	}
	gotConvID, ok := mailbox.ParseReplyAddress(parsedOut.Header.Get("Reply-To"), mbID, secret)
	if !ok || gotConvID != convID {
		t.Fatalf("Reply-To %q did not verify for conv %d", parsedOut.Header.Get("Reply-To"), convID)
	}

	// 4. Widget-to-email handoff: conversation without mailbox_id queues delayed handoff.
	var widgetConvID, widgetReplyID int64
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var contactID string
		if err := tx.QueryRow(ctx, `SELECT id FROM contacts WHERE email = 'rosa@example.com'`).Scan(&contactID); err != nil {
			return err
		}
		var err error
		widgetConvID, _, err = conversations.StartEmail(ctx, tx, contactID, "Widget chat", "<p>Hi from widget</p>", "Hi from widget", nil, 0, nil)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>We emailed you because you left</p>', 'We emailed you because you left', 'open')
			RETURNING id`, widgetConvID).Scan(&widgetReplyID); err != nil {
			return err
		}
		return mailbox.EnqueueReply(ctx, tx, widgetConvID, widgetReplyID)
	})
	if err != nil {
		t.Fatal(err)
	}

	// Before handoff_delay_seconds (120s), SendDue must NOT send it yet.
	if err := worker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(smtpSrv.Messages()) != 1 {
		t.Fatalf("handoff sent too early: %d messages", len(smtpSrv.Messages()))
	}

	// Advance virtual clock by 3 minutes -> handoff IS delivered!
	future := time.Now().Add(3 * time.Minute)
	futureWorker := mailbox.Worker{DB: db, Mail: sender, Now: func() time.Time { return future }}
	if err := futureWorker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	msgs = smtpSrv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("handoff not delivered after delay: got %d messages, want 2", len(msgs))
	}

	// Item 9: First handoff MUST NOT set conversations.mailbox_id permanently, so
	// a later widget reply still uses kind='handoff' with the configured delay.
	var widgetMB *int64
	if err := db.QueryRow(ctx, `SELECT mailbox_id FROM conversations WHERE id = $1`, widgetConvID).Scan(&widgetMB); err != nil {
		t.Fatal(err)
	}
	if widgetMB != nil {
		t.Fatalf("widget handoff set conversations.mailbox_id=%d; must remain NULL", *widgetMB)
	}
	var secondWidgetReplyID int64
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>Second widget answer</p>', 'Second widget answer', 'open')
			RETURNING id`, widgetConvID).Scan(&secondWidgetReplyID); err != nil {
			return err
		}
		return mailbox.EnqueueReply(ctx, tx, widgetConvID, secondWidgetReplyID)
	})
	if err != nil {
		t.Fatal(err)
	}
	var secondKind string
	if err := db.QueryRow(ctx, `SELECT kind FROM email_outbox WHERE part_id = $1`, secondWidgetReplyID).Scan(&secondKind); err != nil {
		t.Fatal(err)
	}
	if secondKind != "handoff" {
		t.Fatalf("second widget reply kind = %q, want handoff", secondKind)
	}
	// Must NOT be sent immediately before handoff_delay_seconds elapses.
	if err := worker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(smtpSrv.Messages()) != 2 {
		t.Fatalf("second widget reply sent immediately without handoff delay: %d messages", len(smtpSrv.Messages()))
	}
	// Clean up second outbox row before step 5.
	if _, err := db.Exec(ctx, `DELETE FROM email_outbox WHERE part_id = $1`, secondWidgetReplyID); err != nil {
		t.Fatal(err)
	}

	// 5. Handoff cancellation when visitor replies in widget before delay elapses.
	var cancelConvID, cancelPartID int64
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var contactID string
		if err := tx.QueryRow(ctx, `SELECT id FROM contacts WHERE email = 'rosa@example.com'`).Scan(&contactID); err != nil {
			return err
		}
		var err error
		cancelConvID, _, err = conversations.StartEmail(ctx, tx, contactID, "Active widget", "<p>Still here</p>", "Still here", nil, 0, nil)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>Still there?</p>', 'Still there?', 'open')
			RETURNING id`, cancelConvID).Scan(&cancelPartID); err != nil {
			return err
		}
		if err := mailbox.EnqueueReply(ctx, tx, cancelConvID, cancelPartID); err != nil {
			return err
		}
		// Customer interacts before timer fires -> cancels handoff.
		return mailbox.CancelHandoff(ctx, tx, cancelConvID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := futureWorker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(smtpSrv.Messages()) != 2 {
		t.Fatalf("cancelled handoff was sent anyway: %d messages", len(smtpSrv.Messages()))
	}
	_ = fmt.Sprintf("verified %d", cancelConvID)
}

func TestUntrustedDateIgnoredConcurrentDedupMultiContactAndRetention(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	// 1. Untrusted old Date: header must NOT backdate created_at or waiting_since.
	before := time.Now().Add(-time.Minute)
	oldDateMsg := "From: Backdater <backdate@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: Old date test\r\n" +
		"Date: Wed, 01 Jan 2020 00:00:00 +0000\r\n" +
		"Message-ID: <old-date-1@example.com>\r\n\r\n" +
		"Trying to backdate SLA clock.\r\n"
	res, err := svc.Ingest(ctx, mbID, []byte(oldDateMsg))
	if err != nil {
		t.Fatal(err)
	}
	convID, _ := strconv.ParseInt(res.ConversationID, 10, 64)
	var createdAt, waitingSince time.Time
	if err := db.QueryRow(ctx, `SELECT created_at, waiting_since FROM conversations WHERE id = $1`, convID).
		Scan(&createdAt, &waitingSince); err != nil {
		t.Fatal(err)
	}
	if createdAt.Before(before) || waitingSince.Before(before) {
		t.Fatalf("untrusted Date header backdated timestamps: created_at=%v waiting_since=%v", createdAt, waitingSince)
	}

	// 2. Concurrent duplicate delivery of the same Message-ID from a brand-new address:
	// must yield 1 created + 1 duplicate, 0 errors, and strictly 1 contact row.
	dupRaw := []byte("From: Concurrent <race@example.com>\r\n" +
		"To: support@example.com\r\n" +
		"Subject: Concurrent delivery\r\n" +
		"Message-ID: <race-dup-1@example.com>\r\n\r\n" +
		"Delivered twice simultaneously.\r\n")
	var wg sync.WaitGroup
	results := make([]mailbox.IngestResult, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.Ingest(ctx, mbID, dupRaw)
		}(i)
	}
	wg.Wait()
	createdN, dupN := 0, 0
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent ingest %d failed: %v", i, errs[i])
		}
		switch results[i].Status {
		case "created":
			createdN++
		case "duplicate":
			dupN++
		}
	}
	if createdN != 1 || dupN != 1 {
		t.Fatalf("concurrent ingest statuses = %+v, want 1 created + 1 duplicate", results)
	}
	var raceContacts int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM contacts WHERE email = 'race@example.com'`).Scan(&raceContacts); err != nil {
		t.Fatal(err)
	}
	if raceContacts != 1 {
		t.Fatalf("concurrent ingest created %d contacts, want 1", raceContacts)
	}

	// 3. Multi-contact same-email threading: lead starts conversation, then a
	// user contact row with the same email is added; reply must still thread.
	firstLead, err := svc.Ingest(ctx, mbID, []byte(
		"From: Upgraded <upgraded@example.com>\r\nTo: support@example.com\r\nSubject: Upgrade thread\r\n"+
			"Message-ID: <upg-1@example.com>\r\n\r\nStarted as lead.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO contacts (id, role, email) VALUES ('111111111111111111111111', 'user', 'upgraded@example.com')`); err != nil {
		t.Fatal(err)
	}
	replyAfterUpgrade, err := svc.Ingest(ctx, mbID, []byte(
		"From: Upgraded <upgraded@example.com>\r\nTo: support@example.com\r\nSubject: Re: Upgrade thread\r\n"+
			"Message-ID: <upg-2@example.com>\r\nIn-Reply-To: <upg-1@example.com>\r\n\r\nReplying after user row exists.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if replyAfterUpgrade.Status != "replied" || replyAfterUpgrade.ConversationID != firstLead.ConversationID {
		t.Fatalf("reply after user row = %+v, want replied to %s", replyAfterUpgrade, firstLead.ConversationID)
	}

	// 4. retention.Clean deletes ignored_emails older than 90 days, and contact
	// deletion deletes ignored_emails matching either from_address or to_address.
	if _, err := db.Exec(ctx, `INSERT INTO ignored_emails (mailbox_id, message_id, from_address, to_address, subject, reason, detail, created_at)
		VALUES ($1, 'old-ignored', 'old@example.com', 'support@example.com', 'Old', 'precedence', 'bulk', now() - interval '91 days'),
		       ($1, 'to-ignored', 'other@example.com', 'upgraded@example.com', 'Recent', 'precedence', 'bulk', now())`, mbID); err != nil {
		t.Fatal(err)
	}
	if err := retention.Clean(ctx, db); err != nil {
		t.Fatal(err)
	}
	var oldLeft int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM ignored_emails WHERE message_id = 'old-ignored'`).Scan(&oldLeft); err != nil {
		t.Fatal(err)
	}
	if oldLeft != 0 {
		t.Fatalf("retention.Clean left %d old ignored_emails", oldLeft)
	}
	if _, err := db.Exec(ctx, `DELETE FROM contacts WHERE id = '111111111111111111111111'`); err != nil {
		t.Fatal(err)
	}
	var toLeft int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM ignored_emails WHERE message_id = 'to-ignored'`).Scan(&toLeft); err != nil {
		t.Fatal(err)
	}
	if toLeft != 0 {
		t.Fatalf("deleting contact left %d ignored_emails matching to_address", toLeft)
	}
}

func buildManyPartsEmail(count int) string {
	var b strings.Builder
	b.WriteString("From: Many <many@example.com>\r\n")
	b.WriteString("To: support@example.com\r\n")
	b.WriteString("Subject: Too many parts\r\n")
	b.WriteString("Message-ID: <many-parts@example.com>\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=\"manyb\"\r\n\r\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&b, "--manyb\r\nContent-Type: text/plain\r\n\r\npart %d\r\n", i)
	}
	b.WriteString("--manyb--\r\n")
	return b.String()
}

func TestQuoteStrippingPreservesCustomerTextAndAllowsListHeaders(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db, NotificationFrom: "noreply@example.com", SiteHost: "help.example.com"}

	// 1. Plain text bottom-posted answer below quoted lines must be kept.
	p1, err := mailbox.ParseRaw([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Re: Size\r\n\r\n" +
			"On Mon, Ada wrote:\r\n> Which frame size?\r\n\r\nMedium please!\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p1.BodyText, "Medium please!") {
		t.Fatalf("bottom-posted answer lost: BodyText=%q QuotedHTML=%q", p1.BodyText, p1.QuotedHTML)
	}

	// 2. Plain text inline answers between quoted lines must be kept.
	p2, err := mailbox.ParseRaw([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Re: Questions\r\n\r\n" +
			"> Frame size?\r\nMedium.\r\n> Color?\r\nBlue.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p2.BodyText, "Medium.") || !strings.Contains(p2.BodyText, "Blue.") {
		t.Fatalf("inline answers lost: BodyText=%q", p2.BodyText)
	}

	// 3. Gmail forwarded email without a top comment must NOT become empty.
	p3, err := mailbox.ParseRaw([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Fwd: Receipt\r\n" +
			"MIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
			`<div class="gmail_quote"><div class="gmail_attr">---------- Forwarded message ---------</div><p>Order #991 receipt</p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p3.BodyText, "Order #991 receipt") {
		t.Fatalf("Gmail forwarded email lost: BodyText=%q QuotedHTML=%q", p3.BodyText, p3.QuotedHTML)
	}

	// 4. Gmail HTML answer placed below a gmail_quote must be kept.
	p4, err := mailbox.ParseRaw([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Re: Brake\r\n" +
			"MIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
			`<div class="gmail_quote"><blockquote>Which wheel?</blockquote></div><div><p>The rear wheel.</p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p4.BodyText, "The rear wheel.") {
		t.Fatalf("Gmail bottom-posted HTML reply lost: BodyText=%q", p4.BodyText)
	}

	// 5. Bare "--" line (without trailing space) must NOT discard following text.
	p5, err := mailbox.ParseRaw([]byte(
		"From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Notes\r\n\r\n" +
			"First part\r\n--\r\nSecond part must stay\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p5.BodyText, "Second part must stay") {
		t.Fatalf("text after bare '--' was dropped: BodyText=%q", p5.BodyText)
	}

	// 6. Spec update: X-Auto-Response-Suppress and Precedence: list alone are NOT ignored.
	xarsRes, err := svc.Ingest(ctx, mbID, []byte(
		"From: Customer <cust1@example.com>\r\nTo: support@example.com\r\nSubject: Exchange mail\r\n"+
			"Message-ID: <allow-xars@example.com>\r\nX-Auto-Response-Suppress: All\r\n\r\nNeed invoice copy.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if xarsRes.Status != "created" {
		t.Fatalf("X-Auto-Response-Suppress email = %+v, want created", xarsRes)
	}

	listRes, err := svc.Ingest(ctx, mbID, []byte(
		"From: Customer <cust2@example.com>\r\nTo: support@example.com\r\nSubject: Via support group\r\n"+
			"Message-ID: <allow-list@example.com>\r\nPrecedence: list\r\n\r\nSent through support alias.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if listRes.Status != "created" {
		t.Fatalf("Precedence: list email = %+v, want created", listRes)
	}
}

func TestDroppedAttachmentsRecordedInEmailMessages(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db}

	// Build an email with an oversized (>10 MiB) attachment and no body text.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	attPart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/octet-stream"},
		"Content-Disposition": {`attachment; filename="huge-video.mp4"`},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := attPart.Write(bytes.Repeat([]byte("A"), (10<<20)+64)); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	raw := "From: Rosa <rosa@example.com>\r\nTo: support@example.com\r\nSubject: Video\r\n" +
		"Message-ID: <oversized-1@example.com>\r\nMIME-Version: 1.0\r\n" +
		`Content-Type: multipart/mixed; boundary="` + mw.Boundary() + "\"\r\n\r\n" + buf.String()

	res, err := svc.Ingest(ctx, mbID, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "created" {
		t.Fatalf("oversized-only email = %+v, want created (not dropped as empty_body)", res)
	}
	var dropped []string
	if err := db.QueryRow(ctx, `SELECT dropped_files FROM email_messages WHERE part_id = $1`, res.PartID).Scan(&dropped); err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0] != "huge-video.mp4" {
		t.Fatalf("dropped_files = %v, want [huge-video.mp4]", dropped)
	}
}

func TestUnsubscribedSecondContactAndExpiredOutbox(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	ctx := t.Context()

	if _, err := auth.AddUser(ctx, db, auth.User{Email: "ada@example.com", Name: "Ada Bello", Administrator: true}, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	smtpSrv := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtpSrv.Addr, From: "Greetwell <noreply@example.com>", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}
	mbID, _ := setupMailbox(t, db, "support@example.com", true, 120)
	svc := &mailbox.Service{DB: db}

	// Item 6: Unsubscribed contact writes by email -> MUST still receive reply!
	if _, err := db.Exec(ctx, `INSERT INTO contacts (id, role, email, unsubscribed_from_emails)
		VALUES ('aaaaaaaaaaaaaaaaaaaaaaaa', 'user', 'unsub@example.com', true)`); err != nil {
		t.Fatal(err)
	}
	res1, err := svc.Ingest(ctx, mbID, []byte(
		"From: Unsub <unsub@example.com>\r\nTo: support@example.com\r\nSubject: Help me\r\n"+
			"Message-ID: <unsub-1@example.com>\r\n\r\nI unsubscribed from newsletters but need support.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	conv1, _ := strconv.ParseInt(res1.ConversationID, 10, 64)
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var pid int64
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>Happy to help!</p>', 'Happy to help!', 'open') RETURNING id`, conv1).Scan(&pid); err != nil {
			return err
		}
		return mailbox.EnqueueReply(ctx, tx, conv1, pid)
	})
	if err != nil {
		t.Fatal(err)
	}

	// Item 7: Second contact added to conversation asks by email -> reply goes to SECOND contact!
	if _, err := db.Exec(ctx, `INSERT INTO contacts (id, role, email) VALUES ('bbbbbbbbbbbbbbbbbbbbbbbb', 'user', 'second@example.com')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO conversation_contacts (conversation_id, contact_id) VALUES ($1, 'bbbbbbbbbbbbbbbbbbbbbbbb')`, conv1); err != nil {
		t.Fatal(err)
	}
	res2, err := svc.Ingest(ctx, mbID, []byte(
		"From: Second <second@example.com>\r\nTo: support@example.com\r\nSubject: Re: Help me\r\n"+
			"Message-ID: <second-1@example.com>\r\nIn-Reply-To: <unsub-1@example.com>\r\n\r\nFollow-up from second contact.\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Status != "replied" || res2.ConversationID != res1.ConversationID {
		t.Fatalf("second contact reply = %+v, want replied to %s", res2, res1.ConversationID)
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var pid int64
		if err := tx.QueryRow(ctx, `INSERT INTO conversation_parts
			(conversation_id, kind, public, author_type, admin, body, body_text, state)
			VALUES ($1, 'comment', true, 'admin', 1, '<p>Answering second contact!</p>', 'Answering second contact!', 'open') RETURNING id`, conv1).Scan(&pid); err != nil {
			return err
		}
		return mailbox.EnqueueReply(ctx, tx, conv1, pid)
	})
	if err != nil {
		t.Fatal(err)
	}

	// Item 10 (defense-in-depth): An ancient 90-day-old outbox row must be expired, not sent.
	var stalePartID int64
	if err := db.QueryRow(ctx, `INSERT INTO conversation_parts
		(conversation_id, kind, public, author_type, admin, body, body_text, state)
		VALUES ($1, 'comment', true, 'admin', 1, '<p>90 days old</p>', '90 days old', 'open') RETURNING id`, conv1).Scan(&stalePartID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO email_outbox
		(mailbox_id, conversation_id, part_id, to_address, subject, kind, send_at, created_at)
		VALUES ($1, $2, $3, 'unsub@example.com', 'Old', 'reply', now() - interval '90 days', now() - interval '90 days')`,
		mbID, conv1, stalePartID); err != nil {
		t.Fatal(err)
	}

	worker := mailbox.Worker{DB: db, Mail: sender, Now: func() time.Time { return time.Now().Add(time.Second) }}
	if err := worker.SendDue(ctx); err != nil {
		t.Fatal(err)
	}

	msgs := smtpSrv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("SMTP received %d messages, want 2 (unsub + second contact; 90-day-old expired)", len(msgs))
	}
	if msgs[0].To != "unsub@example.com" {
		t.Fatalf("msg[0].To = %q, want unsub@example.com", msgs[0].To)
	}
	if msgs[1].To != "second@example.com" {
		t.Fatalf("msg[1].To = %q, want second@example.com", msgs[1].To)
	}
}
