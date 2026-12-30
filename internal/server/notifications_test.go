package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/notifications"
)

const (
	noticesPath  = "/api/greetwell/1/notifications"
	settingsPath = "/api/greetwell/1/notification-settings"
)

type noticeList struct {
	Notifications []api.Notification `json:"notifications"`
	Next          *string            `json:"next"`
}

// notices returns the unread ones as kind, conversation and count, newest first.
func (c *client) notices() string {
	c.site.t.Helper()
	r := as[noticeList](c.want(200, "GET", noticesPath+"?unread=true", ""))
	out := []string{}
	for i := range r.at("notifications").([]any) {
		out = append(out, fmt.Sprint(r.at("notifications", i, "kind"), " ", r.at("notifications", i, "conversation"), " ", r.at("notifications", i, "count")))
	}
	equal(c.site.t, "number of unread", c.want(200, "GET", noticesPath+"/count", "").at("unread"), float64(len(out)))
	return strings.Join(out, ", ")
}

// writes is another message from a contact.
func (c *client) writes(id, contact, text string) {
	c.site.t.Helper()
	c.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"body":%q}`, contact, text))
}

func (c *client) choose(choices string) {
	c.site.t.Helper()
	as[api.NotificationSettings](c.want(200, "PUT", settingsPath, `{"choices":{`+choices+`}}`))
}

func TestNotifications(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa <b>"}`)
	id := ada.begin(rosa, "SECRET one")
	equal(t, "nobody asked", ada.notices()+mei.notices(), "")

	ada.assign(id, "admin", "2")
	equal(t, "assigned", mei.notices(), "assignment "+id+" 1")
	equal(t, "to someone else", ada.notices(), "")
	r := as[noticeList](mei.want(200, "GET", noticesPath, ""))
	equal(t, "customer", r.at("notifications", 0, "customer"), "Rosa <b>")
	equal(t, "by", r.at("notifications", 0, "by"), "Ada Bello")
	equal(t, "alert", r.at("notifications", 0, "alert"), true)
	equal(t, "in the inbox", as[api.InboxItem](mei.want(200, "GET", inboxPath+"/"+id, "")).at("notified"), true)

	// Several messages are one notification.
	ada.writes(id, rosa, "SECRET two")
	ada.writes(id, rosa, "SECRET three")
	equal(t, "messages", mei.notices(), "message "+id+" 2, assignment "+id+" 1")
	r = as[noticeList](mei.want(200, "GET", noticesPath, ""))
	equal(t, "nobody of us", r.at("notifications", 0, "by"), nil)
	equal(t, "no text", strings.Contains(fmt.Sprint(r.body), "SECRET"), false)

	ada.mention(201, id, "@Mei Tanaka SECRET", "2", "2")
	equal(t, "mention", mei.notices(), "mention "+id+" 1, message "+id+" 2, assignment "+id+" 1")

	// Opening it is for each person.
	ada.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	equal(t, "after opening it", mei.notices(), "")
	equal(t, "in the inbox", mei.want(200, "GET", inboxPath+"/"+id, "").at("notified"), false)

	// So does answering, and nobody hears about themselves.
	ada.writes(id, rosa, "x")
	mei.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"2","body":"x"}`)
	equal(t, "after answering", mei.notices(), "")
	mei.assign(id, "team", "0")
	mei.assign(id, "admin", "0")
	mei.assign(id, "admin", "2")
	equal(t, "taken", mei.notices(), "")

	// What a program adds from the past is no news.
	ada.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"body":"x","created_at":%d}`, rosa, time.Now().Add(-25*time.Hour).Unix()))
	equal(t, "old", mei.notices(), "")

	// Redacting takes the news with it.
	part := ada.mention(201, id, "@Mei Tanaka", "2").at("id").(string)
	ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, part))
	equal(t, "redacted", mei.notices(), "")
	ada.writes(id, rosa, "x")
	ada.want(200, "DELETE", "/conversations/"+id, "")
	equal(t, "deleted", len(as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications").([]any)), 0)
}

func TestNotificationsOfTeams(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	desk, turns := ada.team("Desk", `"manual"`, "1"), ada.team("Turns", `"round_robin"`, "2")
	ada.choose(`"unassigned":"all"`)
	mei.choose(`"unassigned":"list"`)

	id := ada.begin(rosa, "Hello")
	equal(t, "nobody has it, Ada", ada.notices(), "unassigned "+id+" 1")
	equal(t, "nobody has it, Mei", mei.notices(), "unassigned "+id+" 1")
	equal(t, "only the list", as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications", 0, "alert"), false)
	ada.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	ada.assign(id, "team", desk)
	ada.writes(id, rosa, "x")
	equal(t, "of her team", ada.notices(), "unassigned "+id+" 1")
	equal(t, "of another team", mei.notices(), "")

	// Who gets it in turn hears of that, by nobody, and not of the message as well.
	ada.assign(id, "team", turns)
	equal(t, "in turn", mei.notices(), "assignment "+id+" 1")
	equal(t, "by nobody", as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications", 0, "by"), nil)
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	s.exec("UPDATE conversations SET assignee = NULL, state = 'closed'")
	ada.writes(id, rosa, "x")
	equal(t, "opened again and given", mei.notices(), "assignment "+id+" 1")

	// Away: only the list.
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	ada.away("2", true, false)
	ada.writes(id, rosa, "x")
	equal(t, "away", mei.notices(), "message "+id+" 1")
	equal(t, "without a pop-up", as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications", 0, "alert"), false)

	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	mei.choose(`"message":"off"`)
	ada.writes(id, rosa, "x")
	equal(t, "off", mei.notices(), "")
	s.exec("UPDATE users SET active = false WHERE number = 2")
	ada.writes(id, rosa, "x")
	var n int
	if err := s.db.QueryRow(t.Context(), "SELECT count(*) FROM notifications WHERE person = 2 AND read_at IS NULL").Scan(&n); err != nil || n != 0 {
		t.Errorf("someone who left has %d, %v", n, err)
	}
}

func TestNotificationsNeedAccess(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	mei.choose(`"unassigned":"all"`)
	id := ada.begin(rosa, "Hello")
	ada.assign(id, "admin", "2")
	equal(t, "before", mei.notices(), "assignment "+id+" 1, unassigned "+id+" 1")
	first := as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications", 0, "id").(string)

	ada.want(404, "PUT", noticesPath+"/"+first, `{"read":true}`)
	ada.want(400, "POST", noticesPath+"/read", fmt.Sprintf(`{"upTo":%q}`, first))
	equal(t, "of Ada", ada.notices(), "")
	equal(t, "still unread", mei.notices(), "assignment "+id+" 1, unassigned "+id+" 1")

	for _, role := range []string{"own", "team"} {
		s.role(ada, role, "write_conversations")
		ada.assign(id, "admin", "1")
		equal(t, role+", lost", mei.notices(), "")
		mei.want(404, "PUT", noticesPath+"/"+first, `{"read":true}`)
		ada.assign(id, "admin", "2")
		equal(t, role+", back", strings.Contains(mei.notices(), "assignment "+id), true)
	}
	s.role(ada, "none")
	mei.want(403, "GET", noticesPath, "")
	mei.want(403, "GET", noticesPath+"/count", "")

	// A conversation in a team that someone can't see is no news for them.
	s.exec("UPDATE roles SET conversations = 'team' WHERE conversations = 'none'")
	desk := ada.team("Desk", `"manual"`, "1")
	other := ada.begin(rosa, "Hi")
	mei.want(204, "PUT", inboxPath+"/"+other+"/seen", "")
	ada.assign(other, "team", desk)
	ada.writes(other, rosa, "x")
	equal(t, "hidden", strings.Contains(mei.notices(), " "+other+" "), false)
}

func TestReadingNotifications(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	ids := make([]string, 53)
	for i := range ids {
		ids[i] = ada.begin(rosa, "Hello")
		ada.assign(ids[i], "admin", "2")
	}
	r := as[noticeList](mei.want(200, "GET", noticesPath, ""))
	equal(t, "a page", len(r.ids("notifications")), 50)
	equal(t, "newest first", r.at("notifications", 0, "conversation"), ids[52])
	rest := as[noticeList](mei.want(200, "GET", r.at("next").(string), ""))
	equal(t, "the rest", len(rest.ids("notifications")), 3)
	equal(t, "the end", rest.at("next"), nil)

	mei.want(204, "POST", noticesPath+"/read", fmt.Sprintf(`{"upTo":%q}`, r.ids("notifications")[2]))
	equal(t, "but newer ones", mei.notices(), "assignment "+ids[52]+" 1, assignment "+ids[51]+" 1")
	first := r.ids("notifications")[0]
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":true}`)
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":true}`)
	equal(t, "read", mei.notices(), "assignment "+ids[51]+" 1")
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":false}`)
	equal(t, "unread", mei.notices(), "assignment "+ids[52]+" 1, assignment "+ids[51]+" 1")
	// There is one unread one for each kind, even if an older one is marked again.
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":true}`)
	ada.assign(ids[52], "admin", "1")
	ada.assign(ids[52], "admin", "2")
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":false}`)
	equal(t, "one of a kind", mei.notices(), "assignment "+ids[52]+" 1, assignment "+ids[51]+" 1")

	mei.want(404, "PUT", noticesPath+"/99999", `{"read":true}`)
	mei.want(400, "PUT", noticesPath+"/"+first, `{}`)
	mei.want(400, "POST", noticesPath+"/read", `{"upTo":"x"}`)
	mei.want(400, "GET", noticesPath+"?cursor=x", "")
	mei.want(400, "GET", noticesPath+"?unread=maybe", "")

	set := as[api.NotificationSettings](mei.want(200, "GET", settingsPath, ""))
	equal(t, "usual", fmt.Sprint(set.at("choices"), set.at("emails"), set.at("language"), set.at("canEmail")), "map[assignment:all due:all mention:all message:all unassigned:off] true <nil> false")
	set = as[api.NotificationSettings](mei.want(200, "PUT", settingsPath, `{"choices":{"mention":"list"},"language":"he"}`))
	mei.want(200, "PUT", settingsPath, `{"emails":false}`)
	set = as[api.NotificationSettings](mei.want(200, "GET", settingsPath, ""))
	equal(t, "changed", fmt.Sprint(set.at("choices"), set.at("emails"), set.at("language")), "map[assignment:all due:all mention:list message:all unassigned:off] falsehe")
	equal(t, "of Ada", ada.want(200, "GET", settingsPath, "").at("emails"), true)
	for _, body := range []string{`{"language":"xx"}`, `{"choices":{"mention":"x"}}`, `{"choices":{"x":"all"}}`, `{"x":1}`} {
		mei.want(400, "PUT", settingsPath, body)
	}
}

func TestOnlyThePersonIsToldLive(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	of, her := ada.listen(), mei.listen()
	s.ready(of)
	s.ready(her)
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "SECRET")
	ada.assign(id, "admin", "2")
	her.until("notification 2")
	s.exec("SELECT pg_notify('greetwell', 'contact:last')")
	for _, change := range of.before("contact last") {
		if strings.HasPrefix(change, "notification") {
			t.Errorf("Ada was told %s", change)
		}
	}
}

// post is a mail server and the sender to it, with a clock.
type post struct {
	*mailtest.Server
	notifications.Emails
	s     *site
	later time.Duration
}

func (s *site) post() *post {
	s.t.Helper()
	p := &post{Server: mailtest.New(s.t), s: s, later: 6 * time.Minute}
	sender, err := mail.New(mail.Config{Addr: p.Addr, From: "greetwell@example.com", TLS: "off"}, "https://greetwell.example.com")
	if err != nil {
		s.t.Fatal(err)
	}
	p.Emails = notifications.Emails{DB: s.db, Mail: sender, Site: "https://greetwell.example.com", Now: func() time.Time { return time.Now().Add(p.later) }}
	return p
}

// sent sends what is due and returns the texts of the emails that arrived since.
func (p *post) sent() []string {
	p.s.t.Helper()
	before := len(p.Messages())
	if err := p.SendDue(p.s.t.Context()); err != nil {
		p.s.t.Fatal(err)
	}
	out := []string{}
	for _, m := range p.Messages()[before:] {
		if m.To != "mei@example.com" {
			p.s.t.Errorf("an email went to %s", m.To)
		}
		_, text, page := mailtest.Read(p.s.t, m.Data)
		if strings.Contains(m.Data+text+page, "SECRET") {
			p.s.t.Error("the email has the text of a message")
		}
		out = append(out, text+page)
	}
	return out
}

func TestNotificationEmails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa <b>"}`)
	id := ada.begin(rosa, "SECRET")
	ada.assign(id, "admin", "2")
	p := s.post()
	p.later = 4 * time.Minute
	equal(t, "too early", len(p.sent()), 0)
	p.later = 6 * time.Minute
	got := p.sent()
	if len(got) != 1 || !strings.Contains(got[0], "Ada Bello gave you the conversation with Rosa <b>") || !strings.Contains(got[0], "Rosa &lt;b&gt;") ||
		!strings.Contains(got[0], "https://greetwell.example.com/app/inbox?assignee=any&conversation="+id) || !strings.Contains(got[0], "/app/account") {
		t.Errorf("the first email is %q", got)
	}
	equal(t, "once", len(p.sent()), 0)

	// Ten messages are one email, and the next comes only after looking.
	for range 10 {
		ada.writes(id, rosa, "SECRET")
	}
	got = p.sent()
	if len(got) != 1 || !strings.Contains(got[0], "wrote to you 10 times") {
		t.Errorf("after ten messages: %q", got)
	}
	ada.writes(id, rosa, "SECRET")
	equal(t, "before looking", len(p.sent()), 0)
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	ada.writes(id, rosa, "SECRET")
	equal(t, "after looking", len(p.sent()), 1)
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	ada.writes(id, rosa, "SECRET")
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	equal(t, "read in time", len(p.sent()), 0)

	// Several conversations are one email, in the language that was chosen.
	mei.want(200, "PUT", settingsPath, `{"language":"he"}`)
	for range 22 {
		ada.assign(ada.begin(rosa, "SECRET"), "admin", "2")
	}
	ada.mention(201, id, "@Mei Tanaka SECRET", "2")
	got = p.sent()
	if len(got) != 1 || strings.Count(got[0], "conversation=") != 40 || !strings.Contains(got[0], "\u206823\u2069 דברים מחכים לך") || !strings.Contains(got[0], "/app/notifications") {
		t.Errorf("several: %q", got)
	}
}

func TestNoEmail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	p := s.post()
	// Each is true only after the news.
	for name, change := range map[string][2]func(id string){
		"given away":      {func(id string) { ada.assign(id, "admin", "1") }, func(string) {}},
		"no access":       {func(string) { s.role(ada, "none") }, func(string) { s.exec("UPDATE roles SET conversations = 'all'") }},
		"deactivated":     {func(string) { s.exec("UPDATE users SET active = false WHERE number = 2") }, func(string) { s.exec("UPDATE users SET active = true") }},
		"away":            {func(string) { ada.away("2", true, false) }, func(string) { ada.away("2", false, false) }},
		"emails off":      {func(string) { mei.want(200, "PUT", settingsPath, `{"emails":false}`) }, func(string) { mei.want(200, "PUT", settingsPath, `{"emails":true}`) }},
		"only the list":   {func(string) { mei.choose(`"assignment":"list"`) }, func(string) { mei.choose(`"assignment":"all"`) }},
		"deleted":         {func(id string) { ada.want(200, "DELETE", "/conversations/"+id, "") }, func(string) {}},
		"more than a day": {func(string) { p.later = 25 * time.Hour }, func(string) { p.later = 6 * time.Minute }},
	} {
		id := ada.begin(rosa, "SECRET")
		ada.assign(id, "admin", "2")
		change[0](id)
		if n := len(p.sent()); n != 0 {
			t.Errorf("%s: %d emails", name, n)
		}
		change[1](id)
		if n := len(p.sent()); n != 0 {
			t.Errorf("%s, afterwards: %d emails", name, n)
		}
	}

	// What comes after being away is worth an email, although older news is unread.
	id := ada.begin(rosa, "SECRET")
	ada.assign(id, "admin", "2")
	p.sent()
	ada.away("2", true, false)
	ada.writes(id, rosa, "SECRET")
	equal(t, "away", len(p.sent()), 0)
	ada.away("2", false, false)
	equal(t, "back", len(p.sent()), 0)
	ada.writes(id, rosa, "SECRET")
	equal(t, "new", len(p.sent()), 1)

	// Without a mail server nothing waits for one.
	ada.assign(ada.begin(rosa, "SECRET"), "admin", "2")
	without := p.Emails
	without.Mail = nil
	if err := without.SendDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	equal(t, "set up later", len(p.sent()), 0)
}

func TestEmailFailures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	p := s.post()
	news := func() { ada.assign(ada.begin(rosa, "SECRET"), "admin", "2") }

	news()
	p.Answer("RCPT", "451 later")
	equal(t, "busy", len(p.sent()), 0)
	p.Answer("RCPT", "ok")
	equal(t, "not at once", len(p.sent()), 0)
	p.later += 2 * time.Minute
	equal(t, "a minute later", len(p.sent()), 1)

	news()
	p.Answer("RCPT", "550 nobody")
	equal(t, "refused", len(p.sent()), 0)
	p.Answer("RCPT", "ok")
	p.later += 5 * time.Hour
	equal(t, "never again", len(p.sent()), 0)

	// Down: one try for everyone, and it goes out once the server is back.
	news()
	down := p.Emails
	sender, err := mail.New(mail.Config{Addr: "127.0.0.1:1", From: "greetwell@example.com", TLS: "off"}, "https://greetwell.example.com")
	if err != nil {
		t.Fatal(err)
	}
	down.Mail = sender
	if err := down.SendDue(t.Context()); err == nil {
		t.Error("a server that is down is no error")
	}
	p.later += 2 * time.Minute
	equal(t, "back", len(p.sent()), 1)

	// Several servers.
	for range 5 {
		news()
	}
	before, done := len(p.Messages()), make(chan error)
	for range 4 {
		go func() { done <- p.SendDue(t.Context()) }()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	links := 0
	for _, m := range p.Messages()[before:] {
		_, text, _ := mailtest.Read(t, m.Data)
		links += strings.Count(text, "conversation=")
	}
	equal(t, "each once", links, 5)
}
