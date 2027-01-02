package server

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/mailbox"
)

func TestVisitorTicket(t *testing.T) {
	c := repairChat(t)
	v := c.chatter(c.visitor(c.lead))
	path := chatsPath + "/" + c.id
	c.convertRepair()
	c.ada.talk(200, c.id, "reply", `{"type":"admin","admin_id":"1","message_type":"note","body":"Private note"}`)
	c.ticketState(3)
	keys := func(x any, want string) {
		t.Helper()
		obj, ok := x.(map[string]any)
		if !ok {
			t.Fatalf("expected an object, got %v", x)
		}
		equal(t, "public fields", strings.Join(slices.Sorted(maps.Keys(obj)), " "), want)
	}
	check := func(x any) {
		t.Helper()
		keys(x, "at closed id preview ticket unread")
		chat := reply{t, x}
		equal(t, "preview", chat.at("preview"), "Hello")
		equal(t, "unread", chat.at("unread"), true)
		keys(chat.at("ticket"), "name state")
		equal(t, "type", chat.at("ticket", "name"), "Repair")
		keys(chat.at("ticket", "state"), "category name")
		equal(t, "state", chat.at("ticket", "state", "category"), "waiting_on_customer")
	}
	list := v.chat(200, chatsPath, "")
	keys(list.body, "address chats more")
	check(list.at("chats", 0))
	page := v.chat(200, path, "")
	keys(page.body, "away chat firstUnread messages newer older")
	check(page.at("chat"))
	equal(t, "lines", len(page.at("messages").([]any)), 3)
	for i, category := range []string{"submitted", "waiting_on_customer"} {
		keys(page.at("messages", i+1), "at files from id kind state")
		equal(t, "kind", page.at("messages", i+1, "kind"), "state")
		keys(page.at("messages", i+1, "state"), "category name")
		equal(t, "category", page.at("messages", i+1, "state", "category"), category)
		equal(t, "translated", page.at("messages", i+1, "state", "name"), nil)
	}
	last := page.at("messages", 2, "id").(string)
	v.chat(204, path+"/seen", `{"message":"`+last+`"}`)
	sent := v.chat(201, path+"/messages", firstBody)
	keys(sent.body, "chat message")
	keys(sent.at("chat"), "at closed id preview ticket unread")
	keys(sent.at("chat", "ticket"), "name state")
	keys(sent.at("chat", "ticket", "state"), "category name")
	equal(t, "bot unread", v.chat(200, unreadPath, "").at("unread"), false)
	equal(t, "bot", v.chat(200, path+"?after="+last, "").at("messages", 1, "state", "category"), "in_progress")
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	c.answer()
	c.ticketState(4)
	page = v.chat(200, path+"?after="+last, "")
	equal(t, "email hidden", page.at("messages", 3, "kind"), "email")
	equal(t, "state visible", page.at("messages", 4, "kind"), "state")
	equal(t, "unread", page.at("firstUnread"), page.at("messages", 4, "id"))
}

func (c *emailChat) standalone(contact, channel string) string {
	extra := ""
	if channel == "email" {
		extra = `,"channel":"email"`
	}
	return as[api.Ticket](c.ada.want(200, "POST", "/tickets", fmt.Sprintf(`{"ticket_type_id":"1","contacts":[{"id":%q}]%s}`, contact, extra))).at("id").(string)
}

func TestVisitorTicketOwners(t *testing.T) {
	c := repairChat(t)
	user := c.ada.contact(`{"external_id":"sky","email":"sky@example.com"}`)
	signed := c.chatter(c.widgetToken(`"user_id":"sky"`))
	signedID := c.standalone(user, "messenger")
	signed.chat(200, chatsPath+"/"+signedID, "")
	signed.chat(404, chatsPath+"/"+c.standalone(user, "email"), "")
	v := c.chatter(c.visitor(c.lead))
	v.chat(204, addressPath, typedBody)
	v.chat(404, chatsPath+"/"+signedID, "")
	c.exec("UPDATE ticket_states SET customer_name='New request' WHERE id=1")
	id := c.standalone(c.lead, "messenger")
	equal(t, "preview", v.chat(200, chatsPath+"/"+id, "").at("chat", "preview"), "New request")
	signed.chat(404, chatsPath+"/"+id, "")
	c.convertRepair()
	c.ticketState(3)
	equal(t, "message order", v.chat(200, chatsPath, "").at("chats", 0, "id"), id)
}

func TestTicketInboxReply(t *testing.T) {
	c := repairChat(t)
	path := inboxPath + "/" + c.id + "/replies"
	body := `{"text":"Answer","goes":"chat","ticketState":"4"}`
	c.ada.want(400, "POST", path, body)
	c.convertRepair()
	c.ada.want(200, "PUT", typePath+"/1", `{"states":["1","2","4"]}`)
	c.ada.want(400, "POST", path, strings.Replace(body, "4", "3", 1))
	c.ada.want(400, "POST", path, strings.Replace(body, `"4"`, "null", 1))
	c.ada.want(409, "POST", path, strings.Replace(body, "chat", "email", 1))
	c.ada.want(400, "POST", path, strings.Replace(body, "Answer", "", 1))
	// Fail only the answer insert, after transition has written the state.
	c.exec("ALTER TABLE conversation_parts ADD CONSTRAINT reject_answer CHECK (kind<>'comment')")
	c.ada.want(500, "POST", path, body)
	c.exec("ALTER TABLE conversation_parts DROP CONSTRAINT reject_answer")
	c.check("state=1 FROM tickets")
	c.check("count(*)=0 FROM customer_parts WHERE kind='comment'")
	c.ada.want(201, "POST", path, body)
	c.check("state='closed' FROM conversations")
	c.check("string_agg(kind,',' ORDER BY id)='source,ticket_state,ticket_state,comment' FROM customer_parts")
}

type stateMail struct {
	*emailChat
	worker mailbox.Worker
	smtp   *mailtest.Server
	now    time.Time
}

func newStateMail(t *testing.T) *stateMail {
	c := repairChat(t)
	smtp := mailtest.New(t)
	sender, err := mail.New(mail.Config{Addr: smtp.Addr, From: "noreply@example.com", TLS: "off"}, "https://help.example.com")
	if err != nil {
		t.Fatal(err)
	}
	m := &stateMail{emailChat: c, smtp: smtp, now: time.Now().Add(2 * time.Minute)}
	m.worker = mailbox.Worker{DB: c.db, Mail: sender, Now: func() time.Time { return m.now }}
	return m
}

func (m *stateMail) send(n int) string {
	m.t.Helper()
	if err := m.worker.SendDue(m.t.Context()); err != nil {
		m.t.Fatal(err)
	}
	got := m.smtp.Messages()
	if len(got) != n {
		m.t.Fatalf("got %d letters, want %d", len(got), n)
	}
	if n == 0 {
		return ""
	}
	data := got[n-1].Data
	if strings.Contains(data, "Private") {
		m.t.Fatal("private ticket data")
	}
	return data
}

func (m *stateMail) notice() {
	m.typeOK("stranger@example.com")
	m.convertRepair()
	m.ticketState(3)
}

func TestStateEmail(t *testing.T) {
	t.Run("clock", func(t *testing.T) {
		m := newStateMail(t)
		m.notice()
		m.check("send_at-created_at=interval '60 seconds' FROM email_outbox WHERE kind='state'")
		m.now = time.Now()
		m.send(0)
		m.now = m.now.Add(2 * time.Minute)
		_, text, _ := mailtest.Read(t, m.send(1))
		equal(t, "waiting", strings.Contains(text, "Waiting on you") && strings.Contains(text, "Repair"), true)
		m.ticketState(2)
		m.ticketState(1)
		m.check("count(*)=1 FROM email_outbox")
		m.send(1)
		m.ticketState(4)
		m.ticketState(2)
		m.ticketState(4)
		_, text, _ = mailtest.Read(t, m.send(2))
		equal(t, "resolved", strings.Contains(text, "Resolved"), true)
	})
	for _, order := range []string{"before", "after", "together", "close"} {
		t.Run(order, func(t *testing.T) {
			m := newStateMail(t)
			m.typeOK("stranger@example.com")
			m.convertRepair()
			if order == "before" || order == "close" {
				m.ticketState(3)
			}
			if order == "close" {
				m.ada.talk(200, m.id, "parts", `{"message_type":"close","admin_id":1,"body":"Answer"}`)
			} else {
				state := ""
				if order == "together" {
					state = `,"ticketState":"3"`
				}
				m.ada.want(201, "POST", inboxPath+"/"+m.id+"/replies", `{"text":"Answer","goes":"chat","files":[{"name":"x.txt","content_type":"text/plain","data":"YQ=="}]`+state+`}`)
			}
			if order == "after" {
				m.ticketState(3)
			}
			data := m.send(1)
			for _, word := range []string{"Answer", "Waiting on you", "Repair", "x.txt", "YQ=="} {
				if order == "close" && (word == "x.txt" || word == "YQ==") {
					continue
				}
				if !strings.Contains(data, word) {
					t.Errorf("missing %s", word)
				}
			}
			m.check("count(*)=2 AND bool_and(sent_at IS NOT NULL) FROM email_outbox")
		})
	}
	for _, reason := range []string{"blocked", "has_hard_bounced", "disabled", "redacted", "removed", "refused", "corrected"} {
		t.Run(reason, func(t *testing.T) {
			m := newStateMail(t)
			m.notice()
			switch reason {
			case "disabled":
				m.exec("UPDATE mailboxes SET enabled=false")
			case "redacted":
				m.exec("UPDATE conversation_parts SET redacted=true WHERE ticket_state=3")
			case "removed", "refused", "corrected":
				id := m.answer()
				switch reason {
				case "removed":
					m.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":"%d"}`, m.id, id))
				case "refused":
					m.smtp.Answer("DATA", "550 refused")
				case "corrected":
					m.ticketState(2)
				}
				if reason == "refused" {
					// The next attempt is the notice alone.
					claims := 0
					m.worker.AfterClaim = func() {
						claims++
						if claims == 2 {
							m.smtp.Answer("DATA", "ok")
						}
					}
				}
				_, text, _ := mailtest.Read(t, m.send(1))
				equal(t, "notice", strings.Contains(text, "Repair"), reason != "corrected")
				equal(t, "answer", strings.Contains(text, "Answer"), reason == "corrected")
				return
			default:
				m.exec("UPDATE contacts SET " + reason + "=true")
			}
			m.send(0)
		})
	}
	t.Run("claimed with files", func(t *testing.T) {
		m := newStateMail(t)
		m.notice()
		id := m.ada.want(201, "POST", inboxPath+"/"+m.id+"/replies", `{"text":"Answer","goes":"chat","files":[{"name":"x.txt","content_type":"text/plain","data":"YQ=="}]}`).at("id").(string)
		other := m.worker
		m.worker.AfterClaim = func() {
			m.check("state_part IS NOT NULL FROM email_outbox WHERE kind='handoff'")
			if err := other.SendDue(t.Context()); err != nil {
				t.Fatal(err)
			}
			m.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, m.id, id))
		}
		data := m.send(1)
		for _, word := range []string{"Waiting on you", "Answer", "x.txt"} {
			equal(t, word, strings.Contains(data, word), true)
		}
	})
	for _, name := range []string{"retry together", "retry after correction"} {
		t.Run(name, func(t *testing.T) {
			m := newStateMail(t)
			m.notice()
			m.answer()
			// Only the first delivery fails. An early standalone notice would succeed.
			m.smtp.Answer("DATA", "451 retry")
			claims := 0
			m.worker.AfterClaim = func() {
				claims++
				if claims == 2 {
					m.smtp.Answer("DATA", "ok")
				}
			}
			m.send(0)
			m.check("count(*)=2 AND min(send_at)=max(send_at) FROM email_outbox")
			corrected := name == "retry after correction"
			if corrected {
				m.ticketState(2)
			}
			m.now = m.now.Add(time.Minute)
			_, text, _ := mailtest.Read(t, m.send(1))
			equal(t, "answer", strings.Contains(text, "Answer"), true)
			equal(t, "notice", strings.Contains(text, "Waiting on you"), !corrected)
		})
	}
	t.Run("converted recipient", func(t *testing.T) {
		m := newStateMail(t)
		contact := m.ada.contact(`{"email":"sky@example.com"}`)
		m.id = as[api.Message](m.ada.want(200, "POST", "/messages", fmt.Sprintf(`{"message_type":"in_app","body":"Welcome","from":{"type":"admin","id":1},"to":{"type":"user","id":%q},"create_conversation_without_contact_reply":true}`, contact))).at("conversation_id").(string)
		for i := range 2 {
			if i == 1 {
				m.convertRepair()
			}
			m.ada.talk(200, m.id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Answer"}`)
			m.send(i + 1)
			equal(t, "recipient", m.smtp.Messages()[i].To, "sky@example.com")
		}
	})
	t.Run("quiet supersedes", func(t *testing.T) {
		m := newStateMail(t)
		m.notice()
		m.changeTicket(`{"ticket_state_id":"4","skip_notifications":true}`)
		m.send(0)
	})
	t.Run("different channels", func(t *testing.T) {
		m := newStateMail(t)
		m.typeOK("stranger@example.com")
		m.convertRepair()
		m.answer()
		m.incoming()
		m.ticketState(3)
		m.send(2)
		for _, msg := range m.smtp.Messages() {
			if strings.Contains(msg.Data, "Waiting on you") == strings.Contains(msg.Data, "Answer") {
				t.Fatal("mixed chat and email")
			}
		}
	})
	t.Run("different recipients", func(t *testing.T) {
		m := newStateMail(t)
		m.typeOK("stranger@example.com")
		m.convertRepair()
		m.answer()
		other := m.ada.contact(`{"role":"lead","email":"other@example.com"}`)
		m.add(other)
		m.ada.talk(200, m.id, "reply", `{"message_type":"comment","type":"user","intercom_user_id":"`+other+`","body":"Back"}`)
		m.ticketState(3)
		m.send(2)
		for _, msg := range m.smtp.Messages() {
			equal(t, "right contact", strings.Contains(msg.Data, "Waiting on you"), strings.Contains(msg.To, "other@example.com"))
		}
	})
	t.Run("late", func(t *testing.T) {
		m := newStateMail(t)
		m.id = m.standalone(m.lead, "messenger")
		m.ticketState(3)
		m.changeTicket(`{"ticket_state_id":"4","skip_notifications":true}`)
		as[api.TicketReply](m.ada.want(200, "POST", "/tickets/"+m.id+"/reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Private quiet reply","skip_notifications":true}`))
		m.chatter(m.visitor(m.lead)).chat(204, addressPath, `{"email":"stranger@example.com"}`)
		m.send(0)
		m.ticketState(3)
		m.send(1)
	})
	t.Run("late answer", func(t *testing.T) {
		m := newStateMail(t)
		m.id = m.standalone(m.lead, "messenger")
		m.ada.talk(200, m.id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Answer"}`)
		m.typeOK("stranger@example.com")
		equal(t, "answer", strings.Contains(m.send(1), "Answer"), true)
	})
	t.Run("email first", func(t *testing.T) {
		m := newStateMail(t)
		m.typeOK("stranger@example.com")
		m.id = m.standalone(m.lead, "email")
		m.ticketState(3)
		m.check("send_at-created_at=interval '60 seconds' FROM email_outbox")
		m.ada.want(201, "POST", inboxPath+"/"+m.id+"/replies", `{"text":"Answer","goes":"email"}`)
		m.now = time.Now()
		header, text, _ := mailtest.Read(t, m.send(1))
		equal(t, "both", strings.Contains(text, "Answer") && strings.Contains(text, "Waiting on you"), true)
		got, err := m.ingest(header.Get("Reply-To"))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "thread", got.ConversationID, m.id)
		m.exec("DELETE FROM mailboxes")
		m.ada.want(400, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"`+m.lead+`"}],"channel":"email"}`)
		m.ticketState(4)
		m.ada.want(201, "POST", inboxPath+"/"+m.id+"/replies", `{"text":"More","goes":"email"}`)
		m.now = m.now.Add(2 * time.Minute)
		m.send(1)
		item := m.ada.want(200, "GET", inboxPath+"/"+m.id, "")
		equal(t, "only unsent", len(item.at("emailParts").([]any)), 1)
		equal(t, "send error", item.at("emailParts", 0, "sendError"), "mailbox is disabled or deleted")
	})
	t.Run("Hebrew", func(t *testing.T) {
		m := newStateMail(t)
		m.notice()
		m.exec("UPDATE widget_settings SET languages=ARRAY['he','en']")
		m.exec("UPDATE ticket_types SET name='<Repair>'")
		m.exec("UPDATE ticket_states SET customer_name='<Ready>' WHERE id=3")
		_, _, page := mailtest.Read(t, m.send(1))
		for _, word := range []string{`dir="rtl"`, "&lt;Repair&gt;", "&lt;Ready&gt;"} {
			equal(t, word, strings.Contains(page, word), true)
		}
		m.ticketState(4)
		_, text, _ := mailtest.Read(t, m.send(2))
		equal(t, "translated", strings.Contains(text, "נפתר"), true)
	})
}

func TestStateEmailClaim(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		for _, event := range []string{"correct", "seen", "answer", "worker"} {
			t.Run(when+"/"+event, func(t *testing.T) {
				m := newStateMail(t)
				m.notice()
				other := m.worker
				called := false
				once := func() {
					if called {
						return
					}
					called = true
					switch event {
					case "correct":
						m.ticketState(2)
					case "seen":
						v := m.chatter(m.visitor(m.lead))
						path := chatsPath + "/" + m.id
						id := v.chat(200, path, "").at("messages", 2, "id").(string)
						v.chat(204, path+"/seen", `{"message":"`+id+`"}`)
					case "answer":
						m.answer()
					case "worker":
						if err := other.SendDue(t.Context()); err != nil {
							t.Fatal(err)
						}
					}
				}
				if when == "before" {
					m.worker.BeforeClaim = once
				} else {
					m.worker.AfterClaim = once
				}
				m.now = time.Now()
				m.exec("UPDATE email_outbox SET send_at=now()-interval '1 minute'")
				if when == "before" && event == "answer" {
					// The notice waits for the answer's own time.
					m.send(0)
					m.now = m.now.Add(2 * time.Minute)
				}
				if when == "before" && (event == "seen" || event == "correct") {
					m.send(0)
				} else {
					data := m.send(1)
					equal(t, "included", strings.Contains(data, "Answer"), when == "before" && event == "answer")
				}
				equal(t, "hook ran", called, true)
			})
		}
	}
}

func TestStateEmailLease(t *testing.T) {
	m := newStateMail(t)
	m.notice()
	m.answer()
	other := m.worker
	m.worker.AfterClaim = func() {
		m.now = m.now.Add(3 * time.Minute)
		if err := other.SendDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	m.send(1)
	m.check("count(*)=1 FROM email_messages WHERE direction='outbound'")
}

// The answer is removed while a worker stalls, and another one sends its notice.
func TestStateEmailStalled(t *testing.T) {
	m := newStateMail(t)
	m.notice()
	id := m.answer()
	other := m.worker
	stalled := false
	m.worker.AfterClaim = func() {
		if stalled {
			return
		}
		stalled = true
		m.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":"%d"}`, m.id, id))
		m.now = m.now.Add(3 * time.Minute)
		if err := other.SendDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	data := m.send(1)
	equal(t, "answer", strings.Contains(data, "Answer"), false)
	equal(t, "notice", strings.Contains(data, "Waiting on you"), true)
}

// A retry of the answer doesn't bring the notice forward.
func TestStateEmailRetryKeepsDeadline(t *testing.T) {
	m := newStateMail(t)
	m.notice()
	id := m.answer()
	m.exec("UPDATE email_outbox SET send_at=$1 WHERE kind='state'", m.now.Add(time.Hour))
	m.smtp.Answer("DATA", "451 retry")
	m.send(0)
	m.smtp.Answer("DATA", "ok")
	m.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":"%d"}`, m.id, id))
	m.now = m.now.Add(10 * time.Minute)
	m.send(0)
	m.now = m.now.Add(time.Hour)
	equal(t, "notice", strings.Contains(m.send(1), "Waiting on you"), true)
}

func TestStateEmailLaterAnswer(t *testing.T) {
	for _, removed := range []bool{false, true} {
		m := newStateMail(t)
		m.notice()
		id := m.answer()
		m.exec("UPDATE email_outbox SET send_at=$1 WHERE kind='handoff'", m.now.Add(time.Minute))
		m.send(0)
		if removed {
			m.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":"%d"}`, m.id, id))
		}
		m.now = m.now.Add(time.Minute)
		data := m.send(1)
		equal(t, "notice", strings.Contains(data, "Waiting on you"), true)
		equal(t, "answer", strings.Contains(data, "Answer"), !removed)
	}
}
func TestStateEmailMaximumDelay(t *testing.T) {
	m := newStateMail(t)
	m.exec("UPDATE mailboxes SET handoff_delay_seconds=86400")
	m.notice()
	m.answer()
	// The answer came just before the notice was due, and the first attempt is late.
	m.exec("UPDATE email_outbox SET created_at=created_at-interval '24 hours',send_at=send_at-interval '24 hours' WHERE kind='state'")
	m.now = m.now.Add(26 * time.Hour)
	data := m.send(1)
	equal(t, "both", strings.Contains(data, "Waiting on you") && strings.Contains(data, "Answer"), true)
}
func TestTicketNoRecipient(t *testing.T) {
	c := repairChat(t)
	c.ada.want(400, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"`+c.lead+`"}],"channel":"email"}`)
	c.typeOK("reader@example.com")
	id := c.standalone(c.lead, "email")
	for _, field := range []string{"blocked", "has_hard_bounced"} {
		c.exec("UPDATE contacts SET " + field + "=true")
		c.ada.want(400, "POST", own+"/tickets", `{"type":"1","contact":"`+c.lead+`","fields":{"_default_title_":"Repair"},"channel":"email"}`)
		c.exec("UPDATE contacts SET " + field + "=false")
	}
	c.exec("UPDATE contacts SET email=NULL")
	c.ada.want(201, "POST", inboxPath+"/"+id+"/replies", `{"text":"Answer","goes":"email"}`)
	item := c.ada.want(200, "GET", inboxPath+"/"+id, "")
	equal(t, "send error", item.at("emailParts", 0, "sendError"), "no recipient")
}
