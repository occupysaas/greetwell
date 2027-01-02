package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/mailbox"
)

type emailChat struct {
	*site
	ada               *client
	lead, id, to      string
	box, conversation int64
}

func newEmailChat(t *testing.T) *emailChat {
	s := newEmailSite(t)
	a := s.signIn("ada@example.com")
	a.want(201, "POST", own+"/mailboxes", `{"name":"Support","address":"support@example.com","is_default":true,"handoff_delay_seconds":60}`)
	c := &emailChat{site: s, ada: a, lead: a.contact(`{"role":"lead"}`)}
	c.id = a.begin(c.lead, "Hello")
	c.conversation, _ = strconv.ParseInt(c.id, 10, 64)
	s.exec("UPDATE conversations SET from_widget=true WHERE id=$1", c.conversation)
	var secret []byte
	if err := s.db.QueryRow(t.Context(), "SELECT id,reply_secret FROM mailboxes").Scan(&c.box, &secret); err != nil {
		t.Fatal(err)
	}
	c.to = mailbox.FormatReplyAddress(c.conversation, c.box, secret, "example.com")
	return c
}

func (c *emailChat) check(condition string, args ...any) {
	c.t.Helper()
	var ok bool
	if err := c.db.QueryRow(c.t.Context(), "SELECT "+condition, args...).Scan(&ok); err != nil {
		c.t.Fatal(err)
	}
	if !ok {
		c.t.Fatalf("expected %s", condition)
	}
}

func (c *emailChat) ingest(to string) (mailbox.IngestResult, error) {
	return (&mailbox.Service{DB: c.db}).Ingest(c.t.Context(), c.box, []byte("From: stranger@example.com\r\nTo: "+to+"\r\n\r\nEmail only\r\n"))
}

func (c *emailChat) incoming() {
	c.t.Helper()
	got, err := c.ingest(c.to)
	if err != nil || got.Status != "replied" || got.ConversationID != c.id {
		c.t.Fatalf("reply: %+v, %v", got, err)
	}
}

func (c *emailChat) answer() int64 {
	c.ada.talk(200, c.id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Answer"}`)
	var id int64
	if err := c.db.QueryRow(c.t.Context(), "SELECT max(id) FROM conversation_parts WHERE conversation_id=$1", c.conversation).Scan(&id); err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *emailChat) write() {
	c.ada.talk(200, c.id, "reply", `{"message_type":"comment","type":"user","intercom_user_id":"`+c.lead+`","body":"Back"}`)
}

func TestChatEmailDefaults(t *testing.T) {
	c := newEmailChat(t)
	c.exec("INSERT INTO presence (account, id, kind, subject, doing) VALUES (1, 'tab', 'conversation', $1, 'writing')", c.id)
	c.check("NOT to_customer FROM presence WHERE id = 'tab'")
	c.check("seen_part IS NULL AND seen_at IS NULL FROM conversation_contacts")
	c.check("NOT by_email FROM customer_parts WHERE kind = 'source'")
	c.check("may_email FROM conversation_parts WHERE kind='source'")
	for _, view := range []string{"customer_parts", "visitor_parts", "emailable_parts"} {
		c.check("string_agg(column_name,',' ORDER BY ordinal_position)='id,conversation_id,kind,author_type,contact_id,admin_name,body,body_text,options,choice,redacted,created_at,by_email,state_category,customer_name' FROM information_schema.columns WHERE table_name=$1", view)
	}
	for _, view := range []string{"customer_files", "visitor_files"} {
		c.check("string_agg(column_name,',' ORDER BY ordinal_position)='id,part_id,position,name,content_type,width,height,data,created_at' FROM information_schema.columns WHERE table_name=$1", view)
	}
	c.check("NOT goes_by_email(-1)")
	id := c.answer()
	c.exec("INSERT INTO widget_messages VALUES ($1, 'sent', $2)", c.lead, id)
	c.exec("DELETE FROM conversation_parts WHERE id = $1", id)
	c.check("NOT EXISTS (SELECT FROM widget_messages)")
}

func TestEmailSideOfAChat(t *testing.T) {
	c := newEmailChat(t)
	c.check("NOT goes_by_email($1)", c.conversation)
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	first := c.answer()
	c.check("by_email AND e.kind='reply' AND send_at=e.created_at FROM email_outbox e JOIN customer_parts p ON p.id=e.part_id WHERE p.id=$1", first)
	c.ada.talk(200, c.id, "reply", `{"message_type":"quick_reply","type":"admin","admin_id":"1","reply_options":[{"text":"Hidden","uuid":"a"}]}`)
	c.ada.talk(400, c.id, "reply", `{"message_type":"quick_reply","type":"user","intercom_user_id":"`+c.lead+`","reply_options":[{"text":"x","uuid":"a"}]}`)
	c.check("count(*)=4 FROM conversation_parts")
	c.write()
	last := c.answer()
	c.check("NOT p.by_email AND e.kind='handoff' AND send_at>e.created_at FROM email_outbox e JOIN customer_parts p ON p.id=e.part_id WHERE p.id=$1", last)
	c.exec(`INSERT INTO conversation_files(id,part_id,position,name,content_type,data) SELECT lpad(id::text,24,'0'),id,1,'a.txt','text/plain','a' FROM customer_parts`)
	c.check("count(*)=3 AND bool_and(body IS NULL AND body_text IS NULL AND options IS NULL AND choice IS NULL) FROM visitor_parts WHERE by_email")
	c.check("count(*)=3 AND bool_and(NOT p.by_email) FROM visitor_files f JOIN visitor_parts p ON p.id=f.part_id")
	c.exec("UPDATE conversation_parts SET redacted=true WHERE id=$1", last)
	c.check("count(*)=2 FROM visitor_files")
	if _, err := c.db.Exec(t.Context(), "UPDATE conversation_parts SET by_email=false WHERE id=$1", first); err == nil {
		t.Fatal("changed email side")
	}
}

func (c *emailChat) add(id string) {
	c.ada.talk(200, c.id, "customers", `{"admin_id":"1","customer":{"intercom_user_id":"`+id+`"}}`)
}

func TestVisitorSignals(t *testing.T) {
	c := newEmailChat(t)
	ctx := t.Context()
	other := c.ada.contact(`{"role":"lead"}`)
	conn, err := c.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "LISTEN greetwell"); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "UNLISTEN greetwell")
	// A marker after each change also bounds the checks for silence.
	seenOnly := false
	check := func(want ...string) {
		t.Helper()
		c.exec("NOTIFY greetwell,'done'")
		var got []string
		for {
			n, err := conn.Conn().WaitForNotification(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if n.Payload == "done" {
				break
			}
			if id, ok := strings.CutPrefix(n.Payload, "visitor:"); ok {
				got = append(got, id)
			} else if seenOnly {
				t.Fatalf("unexpected inbox signal %q", n.Payload)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		same(t, "signals", got, want...)
	}
	c.add(other)
	check(other)
	seenOnly = true
	c.exec("UPDATE conversation_contacts SET seen_part=1, seen_at=now() WHERE contact_id=$1", c.lead)
	check(c.lead)
	seenOnly = false
	c.exec("INSERT INTO tags(name) VALUES ('New')")
	for _, widget := range []bool{true, false} {
		var both []string
		if widget {
			both = []string{c.lead, other}
		} else {
			c.id = c.ada.begin(c.lead, "Again")
			c.conversation, _ = strconv.ParseInt(c.id, 10, 64)
			c.add(other)
			check()
		}
		c.ada.talk(200, c.id, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"Private"}`)
		check()
		c.check("NOT EXISTS (SELECT FROM visitor_parts WHERE kind='note')")
		c.exec("UPDATE conversation_parts SET redacted=true WHERE kind='note'")
		check()
		c.exec("DELETE FROM conversation_parts WHERE kind='note'")
		check()
		c.exec("UPDATE conversations SET assignee=1,title='Changed',state='snoozed',snoozed_until=now()")
		c.exec("INSERT INTO conversation_tags SELECT c.id,t.id FROM conversations c,tags t")
		check()
		id := c.answer()
		check(both...)
		c.exec("UPDATE conversation_parts SET redacted=true WHERE id=$1", id)
		check(both...)
		c.exec("DELETE FROM conversation_parts WHERE id=$1", id)
		check(both...)
		c.exec("UPDATE conversations SET state='closed',snoozed_until=NULL")
		check(both...)
		c.exec("UPDATE conversations SET state='open'")
		check(both...)
		c.exec("DELETE FROM conversations")
		check(both...)
	}
}

func (c *emailChat) typeAddress(address string) error {
	ctx := c.t.Context()
	return pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		if err := contacts.TypeAddress(ctx, tx, c.lead, address); err != nil {
			return err
		}
		return mailbox.AddressTyped(ctx, tx, c.lead)
	})
}

func (c *emailChat) typeOK(address string) {
	c.t.Helper()
	if err := c.typeAddress(address); err != nil {
		c.t.Fatal(err)
	}
}

func (c *emailChat) saw(contact string, part int64) {
	ctx := c.t.Context()
	if err := pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE conversation_contacts SET seen_part=$3,seen_at=now() WHERE conversation_id=$1 AND contact_id=$2", c.conversation, contact, part); err != nil {
			return err
		}
		return mailbox.SawAnswers(ctx, tx, c.conversation, contact, part)
	}); err != nil {
		c.t.Fatal(err)
	}
}

func TestLateAddress(t *testing.T) {
	c := newEmailChat(t)
	first := c.answer()
	second := c.answer()
	c.saw(c.lead, first)
	c.typeOK("first@example.com")
	c.typeOK("first@example.com")
	c.check("count(*)=1 AND min(part_id)=$1 AND min(to_address)='first@example.com' FROM email_outbox", second)
	c.typeOK("second@example.com")
	c.check("to_address='second@example.com' AND cancelled_at IS NULL FROM email_outbox")
}

func checkNoDelivery(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	smtp := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtp.Addr, From: "noreply@example.com", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := (mailbox.Worker{DB: db, Mail: sender}).SendDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	equal(t, "sent", len(smtp.Messages()), 0)
}

func TestFinishedDuringEmailDelivery(t *testing.T) {
	for _, tc := range []struct {
		name            string
		readError, sent bool
		attempts        int
	}{
		{"recipient check", false, false, 0},
		{"retry", true, false, 0},
		{"final retry", true, false, 7},
		{"sent before retry", true, true, 0},
		{"sent before final retry", true, true, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newEmailChat(t)
			c.typeOK("visitor@example.com")
			part := c.answer()
			c.exec("UPDATE email_outbox SET send_at = now(), attempts = $1", tc.attempts)
			if tc.readError {
				// Fail the worker's first read so it takes the retry path.
				c.exec("ALTER VIEW emailable_parts RENAME TO unavailable_parts")
			}

			// The worker releases the claim transaction before reading the part.
			// Finish the job in that gap without depending on scheduling.
			cfg := c.db.Config()
			acquired := 0
			cfg.PrepareConn = func(context.Context, *pgx.Conn) (bool, error) {
				acquired++
				if acquired == 2 {
					if tc.sent {
						c.exec("UPDATE email_outbox SET sent_at = now() WHERE part_id = $1", part)
					} else {
						c.saw(c.lead, part)
					}
				}
				return true, nil
			}
			db, err := pgxpool.NewWithConfig(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			checkNoDelivery(t, db)
			if tc.sent {
				c.check("attempts = $1 AND sent_at IS NOT NULL AND cancelled_at IS NULL AND last_error = '' FROM email_outbox WHERE part_id = $2", tc.attempts+1, part)
				return
			}
			c.check("attempts = $1 AND cancelled_at IS NOT NULL AND sent_at IS NULL AND last_error = '' FROM email_outbox WHERE part_id = $2", tc.attempts+1, part)
		})
	}
}

func TestSeenAnswersArentEmailed(t *testing.T) {
	c := newEmailChat(t)
	c.typeOK("stranger@example.com")
	other := c.ada.contact(`{"role":"lead"}`)
	c.add(other)
	c.answer()
	second := c.answer()
	third := c.answer()
	c.write()
	c.incoming()
	c.saw(other, third)
	c.check("count(*)=3 FROM email_outbox WHERE cancelled_at IS NULL")
	c.saw(c.lead, second)
	c.check("count(*)=1 AND min(part_id)=$1 FROM email_outbox WHERE cancelled_at IS NULL", third)
	c.exec("UPDATE conversations SET from_widget=false, mailbox_id=NULL")
	c.write()
	c.check("count(*)=0 FROM email_outbox WHERE cancelled_at IS NULL")
	c.answer()
	c.check("count(*)=1 FROM email_outbox WHERE cancelled_at IS NULL")
	c.incoming()
	c.check("count(*)=0 FROM email_outbox WHERE cancelled_at IS NULL")
}

func TestMergeKeepsSeen(t *testing.T) {
	c := newEmailChat(t)
	c.typeOK("stranger@example.com")
	user := c.ada.contact(`{"external_id":"user"}`)
	c.add(user)
	a, b := c.answer(), c.answer()
	c.saw(user, a)
	c.saw(c.lead, b)
	c.exec("UPDATE conversation_contacts SET seen_at='2026-01-01T12:00:00Z' WHERE contact_id=$1", c.lead)
	c.exec("INSERT INTO widget_messages VALUES ($1,'same',$3),($2,'same',$4),($1,'other',$3)", c.lead, user, a, b)
	c.answer()
	c.ada.want(200, "POST", "/contacts/merge", `{"from":"`+c.lead+`","into":"`+user+`"}`)
	c.check("seen_part=$1 FROM conversation_contacts WHERE contact_id=$2", b, user)
	c.check("count(*)=2 AND bool_and(contact_id=$1 AND part_id=CASE WHEN sent_id='same' THEN $2::bigint ELSE $3::bigint END) FROM widget_messages", user, b, a)
	c.check("contact_id=$1 FROM email_outbox WHERE cancelled_at IS NULL", user)
	c.check("email_typed FROM contacts WHERE id=$1", user)
	email := "stranger@example.com"
	if err := pgx.BeginFunc(t.Context(), c.db, func(tx pgx.Tx) error {
		_, err := contacts.SignedIn(t.Context(), tx, "user", &email, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.check("NOT email_typed FROM contacts WHERE id=$1", user)
	var chats []struct{ SeenAt time.Time }
	if err := json.Unmarshal([]byte(c.ada.export(user, "")["conversations.json"]), &chats); err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || !chats[0].SeenAt.Equal(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("seenAt: %+v", chats)
	}
}

func TestChatRecipient(t *testing.T) {
	c := newEmailChat(t)
	other := c.ada.contact(`{"role":"lead","email":"same@example.com"}`)
	c.add(other)
	id := c.answer()
	c.check("count(*)=0 FROM email_outbox")
	c.typeOK("same@example.com")
	c.check("contact_id=$1 AND part_id=$2 FROM email_outbox", c.lead, id)
	c.ada.talk(200, c.id, "reply", `{"message_type":"comment","type":"user","intercom_user_id":"`+other+`","body":"Me too"}`)
	second := c.answer()
	c.typeOK("new@example.com")
	c.check("to_address='same@example.com' FROM email_outbox WHERE part_id=$1", second)
	c.typeOK("same@example.com")
	user := c.ada.contact(`{"external_id":"user","email":"new@example.com"}`)
	c.ada.want(200, "POST", "/contacts/merge", `{"from":"`+c.lead+`","into":"`+user+`"}`)
	c.check("to_address='same@example.com' AND contact_id=$1 FROM email_outbox WHERE part_id=$2", other, second)
	c.check("to_address='new@example.com' AND contact_id=$1 FROM email_outbox WHERE part_id=$2", user, id)
	c.ada.want(200, "PUT", "/contacts/"+user, `{"email":"same@example.com"}`)
	c.ada.want(200, "DELETE", "/conversations/"+c.id+"/customers/"+other, `{"admin_id":"1"}`)
	c.answer()
	c.check("count(*)=2 FROM email_outbox")
	c.exec("UPDATE email_outbox SET send_at=now()")
	checkNoDelivery(t, c.db)
	c.check("count(*)=2 FROM email_outbox WHERE cancelled_at IS NOT NULL")
}

func TestEmailLocks(t *testing.T) {
	c := newEmailChat(t)
	c.typeOK("stranger@example.com")
	user := c.ada.contact(`{"external_id":"user"}`)
	ctx := t.Context()
	done := make(chan error, 3)
	go func() {
		done <- pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error { return contacts.Merge(ctx, tx, c.lead, user, true, audit.Server) })
	}()
	go func() { _, err := c.ingest(c.to); done <- err }()
	go func() {
		err := c.typeAddress("other@example.com")
		var problem *httpapi.Error
		if errors.As(err, &problem) && problem.Status == 404 {
			err = nil
		}
		done <- err
	}()
	for range 3 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestTypedAddress(t *testing.T) {
	c := newEmailChat(t)
	c.check("NOT email_typed FROM contacts WHERE id=$1", c.lead)
	c.exec("UPDATE contacts SET has_hard_bounced=true")
	c.typeOK("stranger@example.com")
	c.ada.want(200, "PUT", "/contacts/"+c.lead, `{"email":"stranger@example.com"}`)
	c.check("email_typed AND NOT has_hard_bounced FROM contacts WHERE id=$1", c.lead)
	search := func(field, value string) []string {
		return c.ada.want(200, "POST", "/contacts/search", `{"query":{"field":"`+field+`","operator":"=","value":"`+value+`"}}`).ids("data")
	}
	same(t, "typed", search("email", "stranger@example.com"))
	same(t, "id", search("id", c.lead), c.lead)
	same(t, "app", c.ada.want(200, "GET", own+"/contacts?q=stranger", "").ids("contacts"), c.lead)
	c.ada.talk(404, "last", "reply", `{"type":"user","message_type":"comment","email":"stranger@example.com","body":"Hello"}`)
	c.ada.talk(200, "last", "reply", `{"type":"user","message_type":"comment","intercom_user_id":"`+c.lead+`","body":"Hello"}`)
	got, err := c.ingest("support@example.com")
	if err != nil || got.Status != "created" {
		t.Fatalf("new mail: %+v %v", got, err)
	}
	c.check("contact_id<>$1 FROM conversation_parts WHERE id=$2::text::bigint", c.lead, got.PartID)
	c.ada.talk(200, got.ConversationID, "reply", `{"type":"admin","admin_id":"1","message_type":"comment","body":"Outside"}`)
	c.incoming()
	c.typeOK("next@example.com")
	c.check("to_address='stranger@example.com' FROM email_outbox WHERE conversation_id=$1::text::bigint", got.ConversationID)
	other := c.ada.begin(c.ada.contact(`{"role":"lead"}`), "Other")
	add := func(key string) string {
		return c.ada.talk(200, other, "customers", `{"admin_id":"1","customer":{`+key+`}}`).at("contacts", "contacts", 1, "id").(string)
	}
	if add(`"email":"next@example.com"`) == c.lead {
		t.Fatal("added typed lead")
	}
	c.ada.talk(200, other, "customers", `{"admin_id":"1","customer":{"intercom_user_id":"`+c.lead+`"}}`)
	c.check("count(*)=3 FROM conversation_contacts WHERE conversation_id=$1::text::bigint", other)
	c.ada.want(200, "PUT", "/contacts/"+c.lead, `{"email":"known@example.com"}`)
	same(t, "set", search("email", "known@example.com"), c.lead)
	c.ada.talk(200, "last", "reply", `{"type":"user","message_type":"comment","email":"known@example.com","body":"Hello"}`)
	other = c.ada.begin(c.ada.contact(`{"role":"lead"}`), "Third")
	equal(t, "added", add(`"email":"known@example.com"`), c.lead)
	var problem *httpapi.Error
	if err := c.typeAddress("no@example.com"); !errors.As(err, &problem) || problem.Status != 409 || problem.Code != "address_set" {
		t.Fatalf("expected address_set, got %v", err)
	}
}
