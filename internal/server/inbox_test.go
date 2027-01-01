package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
)

const (
	inboxPath = "/api/greetwell/1/inbox"
	viewsPath = "/api/greetwell/1/inbox-views"
)

// inbox returns the ids in a view, over all its pages.
func (c *client) inbox(query string) []string {
	c.site.t.Helper()
	ids := []string{}
	for address := inboxPath + "?" + query; ; {
		r := c.want(200, "GET", address, "")
		ids = append(ids, r.ids("conversations")...)
		next, more := r.at("next").(string)
		if !more {
			return ids
		}
		address = next
	}
}

func TestInbox(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa"}`)
	first, second, third := ada.begin(rosa, "One"), ada.begin(rosa, "Two"), ada.begin(rosa, "Three")
	same(t, "newest first", ada.inbox(""), third, second, first)

	// Only what is written moves a conversation.
	ada.talk(200, first, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Hi"}`)
	ada.want(200, "PUT", "/conversations/"+second, `{"read":true}`)
	ada.assign(second, "admin", "2")
	same(t, "after an answer", ada.inbox(""), first, third, second)
	same(t, "waiting longest", ada.inbox("sort=waiting"), second, third, first)
	ada.talk(200, second, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"<p>Old\nparts</p>"}`)
	same(t, "after a note", ada.inbox(""), second, first, third)

	r := as[api.InboxItem](ada.want(200, "GET", inboxPath+"/"+second, ""))
	equal(t, "last", r.at("last", "text"), "Old parts")
	equal(t, "note", r.at("last", "note"), true)
	equal(t, "from", r.at("last", "from"), "teammate")
	equal(t, "assignee", r.at("assignee", "name"), "Mei Tanaka")
	equal(t, "team", r.at("team"), nil)
	equal(t, "contact", r.at("contacts", 0, "name"), "Rosa")

	// What was redacted is nowhere in the list.
	part := ada.want(200, "GET", "/conversations/"+second, "").part(1, "id")
	ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, second, part))
	equal(t, "after redacting", ada.want(200, "GET", inboxPath+"/"+second, "").at("last", "text"), "Two")

	team := ada.team("Desk", `"manual"`, "1")
	ada.assign(third, "team", team)
	same(t, "mine", mei.inbox("assignee=me"), second)
	same(t, "of Mei", ada.inbox("assignee=2"), second)
	same(t, "unassigned", mei.inbox("assignee=none"), first, third)
	same(t, "my teams", ada.inbox("team=mine"), third)
	same(t, "teams of Mei", mei.inbox("team=mine"))
	same(t, "one team", mei.inbox("team="+team), third)
	same(t, "no team", mei.inbox("team=none"), second, first)
	ada.talk(200, first, "parts", `{"message_type":"close","type":"admin","admin_id":"1"}`)
	ada.talk(200, third, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"1","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	same(t, "closed", ada.inbox("state=closed"), first)
	same(t, "snoozed", ada.inbox("state=snoozed"), third)
	for _, query := range []string{"state=lost", "assignee=x", "team=me", "sort=oldest", "cursor=x", "mine=1", "cursor=eyJzIjoibmV3ZXN0IiwidiI6IngiLCJpIjoxfQ"} {
		ada.want(400, "GET", inboxPath+"?"+query, "")
	}
	ada.want(404, "GET", inboxPath+"/99", "")
	ada.want(404, "GET", inboxPath+"/x", "")
}

func TestInboxPages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "One")
	// Many at the same moment, and half of them without anyone who waits.
	s.exec(`INSERT INTO conversations (delivered_as, state, active_at, waiting_since)
		SELECT 'customer_initiated', 'open', now() - n / 7 * interval '1 microsecond', CASE WHEN n % 2 = 0 THEN now() - n / 9 * interval '1 second' END FROM generate_series(1, 120) n`)
	for _, sort := range []string{"newest", "waiting"} {
		ids := ada.inbox("sort=" + sort)
		known := map[string]bool{}
		for _, id := range ids {
			known[id] = true
		}
		equal(t, sort, len(ids), 121)
		equal(t, sort+", each once", len(known), 121)
	}
	equal(t, "page", len(ada.want(200, "GET", inboxPath, "").ids("conversations")), 50)
}

func TestInboxShowsOnlyWhatOneMaySee(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	hers, other := ada.begin(rosa, "For Mei"), ada.begin(rosa, "SECRET")
	ada.assign(hers, "admin", "2")
	ada.assign(other, "admin", "1")
	s.role(ada, "own")
	for _, query := range []string{"", "assignee=1", "sort=waiting"} {
		if body := fmt.Sprint(mei.want(200, "GET", inboxPath+"?"+query, "").body); strings.Contains(body, "SECRET") {
			t.Errorf("%q shows %s", query, body)
		}
	}
	mei.want(404, "GET", inboxPath+"/"+other, "")
	mei.want(200, "GET", inboxPath+"/"+hers, "")
	r := as[api.InboxViews](mei.want(200, "GET", viewsPath, ""))
	equal(t, "all", r.at("all"), 1.0)
	equal(t, "mine", r.at("mine"), 1.0)
	equal(t, "count of a saved view", as[api.InboxView](mei.want(201, "POST", viewsPath, `{"name":"Of Ada","state":"open","assignee":"1","team":"any","sort":"newest"}`)).at("open"), 0.0)
	s.role(ada, "none")
	mei.want(403, "GET", inboxPath, "")
	mei.want(403, "GET", viewsPath, "")
}

func TestInboxViews(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	team := ada.team("Desk", `"manual"`, "1")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	ada.assign(ada.begin(rosa, "One"), "team", team)
	ada.begin(rosa, "Two")
	body := func(name, state, assignee string) string {
		return fmt.Sprintf(`{"name":%q,"state":%q,"assignee":%q,"team":"any","sort":"waiting"}`, name, state, assignee)
	}
	id := as[api.InboxView](ada.want(201, "POST", viewsPath, body("Later", "open", "none"))).at("id").(string)
	r := as[api.InboxViews](ada.want(200, "GET", viewsPath, ""))
	equal(t, "unassigned", r.at("unassigned"), 2.0)
	equal(t, "my teams", r.at("myTeams"), 1.0)
	equal(t, "team", r.at("teams", 0, "open"), 1.0)
	equal(t, "saved", r.at("saved", 0, "open"), 2.0)
	ada.want(409, "POST", viewsPath, body("later", "open", "none"))
	for _, wrong := range []string{`{}`, body(" ", "open", "me"), body("x", "lost", "me"), body("x", "open", "you")} {
		ada.want(400, "POST", viewsPath, wrong)
	}
	r = as[api.InboxView](ada.want(200, "PUT", viewsPath+"/"+id, body("Done", "closed", "me")))
	equal(t, "name", r.at("name"), "Done")
	equal(t, "closed", r.at("open"), 0.0)

	// Others neither see nor change it.
	equal(t, "views of Mei", len(mei.want(200, "GET", viewsPath, "").at("saved").([]any)), 0)
	mei.want(404, "PUT", viewsPath+"/"+id, body("Mine", "open", "me"))
	mei.want(404, "DELETE", viewsPath+"/"+id, "")
	mei.want(201, "POST", viewsPath, body("Done", "closed", "me"))

	made := atOnce(30, func() int {
		return ada.status("POST", viewsPath, body(fmt.Sprint("View ", time.Now().UnixNano()), "open", "me"))
	})
	equal(t, "at most 20", made[201], 19)
	ada.want(204, "DELETE", viewsPath+"/"+id, "")
	ada.want(404, "DELETE", viewsPath+"/"+id, "")
}

func TestInboxReply(t *testing.T) {
	c := newEmailChat(t)
	path := inboxPath + "/" + c.id
	goes := func(want any) {
		t.Helper()
		equal(t, "destination", c.ada.want(200, "GET", path, "").at("goes"), want)
	}
	plain := inboxPath + "/" + c.ada.begin(c.lead, "Other")
	equal(t, "ordinary", c.ada.want(200, "GET", plain, "").at("goes"), nil)
	c.ada.want(201, "POST", plain+"/replies", `{"text":"Hi","goes":null}`)
	goes("chat")
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	goes("email")
	const email = `{"text":"Email only","goes":"email","files":[{"name":"a.txt","content_type":"text/plain","data":"eA=="}]}`
	send := func(status int, body string) {
		t.Helper()
		r := c.ada.want(status, "POST", path+"/replies", body)
		if status == 409 {
			equal(t, "conflict", r.at("error", "code"), "goes_elsewhere")
		}
	}
	send(400, `{"text":"No destination"}`)
	send(400, `{"text":"Hi","goes":"other"}`)
	send(409, `{"text":"Hi","goes":"chat"}`)
	send(201, email)
	c.check("p.by_email AND e.kind='reply' AND e.send_at=e.created_at FROM email_outbox e JOIN customer_parts p ON p.id=e.part_id JOIN conversation_files f ON f.part_id=p.id WHERE p.conversation_id=$1", c.conversation)
	c.write()
	goes("chat")
	send(409, email)
	c.check("count(*)=1 FROM conversation_parts WHERE conversation_id=$1 AND author_type='admin'", c.conversation)
	send(201, `{"text":"Hello","goes":"chat"}`)
	c.check("NOT p.by_email AND e.kind='handoff' AND e.send_at>e.created_at FROM email_outbox e JOIN customer_parts p ON p.id=e.part_id WHERE p.body_text='Hello' AND p.author_type='admin'")
	c.check("read AND waiting_since IS NULL FROM conversations WHERE id=$1", c.conversation)
	mei := c.signIn("mei@example.com")
	c.role(c.ada, "own", "write_conversations")
	c.ada.assign(c.id, "admin", "1")
	mei.want(404, "POST", path+"/replies", email)

	incoming, err := c.ingest("support@example.com")
	if err != nil || incoming.Status != "created" {
		t.Fatalf("new mail: %+v %v", incoming, err)
	}
	mail := inboxPath + "/" + incoming.ConversationID
	equal(t, "started by email", c.ada.want(200, "GET", mail, "").at("goes"), "email")
	c.ada.want(201, "POST", mail+"/replies", email)
}
