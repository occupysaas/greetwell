package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
)

// tick is different each time.
func tick() string { return fmt.Sprint(time.Now().UnixNano()) }

// mention writes a note that names people.
func (c *client) mention(status int, id, text string, people ...string) reply {
	c.site.t.Helper()
	list := ""
	if len(people) > 0 {
		list = `"` + strings.Join(people, `","`) + `"`
	}
	return c.want(status, "POST", inboxPath+"/"+id+"/notes", fmt.Sprintf(`{"text":%q,"mentions":[%s]}`, text, list))
}

func (c *client) unseen() string {
	c.site.t.Helper()
	n := as[api.InboxViews](c.want(200, "GET", viewsPath, ""))
	return fmt.Sprint(n.at("mentions", "open"), n.at("mentions", "snoozed"), n.at("mentions", "closed"))
}

func TestMentions(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	first, second := ada.begin(rosa, "One"), ada.begin(rosa, "Two")
	part := ada.mention(201, first, "@Mei Tanaka <b>look</b> & tell\n\n&amp;", "2", "2").at("id").(string)

	c := ada.want(200, "GET", "/conversations/"+first, "")
	equal(t, "note", c.part(0, "part_type"), "note")
	equal(t, "text", c.part(0, "body"), "<p>@Mei Tanaka &lt;b&gt;look&lt;/b&gt; &amp; tell</p><p>&amp;amp;</p>")
	equal(t, "seen by the customer", strings.Contains(s.seen(), "look"), false)
	same(t, "view", mei.inbox("mentioned=true"), first)
	same(t, "of Ada", ada.inbox("mentioned=true"))
	same(t, "everything", mei.inbox("mentioned=false"), first, second)
	equal(t, "unseen", mei.unseen(), "1 0 0")
	r := as[api.InboxItem](mei.want(200, "GET", inboxPath+"/"+first, ""))
	equal(t, "mentioned", r.at("mentioned"), true)
	equal(t, "name", r.at("mentions", 0, "name"), "Mei Tanaka")
	equal(t, "part", r.at("mentions", 0, "part"), part)
	equal(t, "Ada isn't mentioned", ada.want(200, "GET", inboxPath+"/"+first, "").at("mentioned"), false)

	// Looking is for each person, and keeps the conversation in the view.
	ada.want(204, "PUT", inboxPath+"/"+first+"/mentions-seen", "")
	equal(t, "after Ada looked", mei.unseen(), "1 0 0")
	mei.want(204, "PUT", inboxPath+"/"+first+"/mentions-seen", "")
	equal(t, "after Mei looked", mei.unseen(), "0 0 0")
	same(t, "still in the view", mei.inbox("mentioned=true"), first)
	ada.mention(201, first, "@Mei Tanaka again", "2")
	ada.talk(200, first, "parts", `{"message_type":"close","type":"admin","admin_id":"1"}`)
	equal(t, "closed", mei.unseen(), "0 0 1")

	// What is redacted mentions nobody.
	ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, first, part))
	equal(t, "mentions left", len(mei.want(200, "GET", inboxPath+"/"+first, "").at("mentions").([]any)), 1)

	// Nothing is written if something is wrong.
	for _, body := range []string{`{}`, `{"text":" "}`, `{"text":"x","mentions":["1"]}`, `{"text":"x","mentions":["99"]}`, `{"text":"x","mentions":["x"]}`, `{"text":"x","body":"x"}`,
		`{"text":"x","files":[{"name":"a","content_type":"text/plain","data":"!"}]}`, `{"text":"x","mentions":["2"` + strings.Repeat(`,"2"`, 20) + `]}`} {
		ada.want(400, "POST", inboxPath+"/"+second+"/notes", body)
	}
	equal(t, "field", ada.want(400, "POST", inboxPath+"/"+second+"/notes", `{"text":"x","files":[{"name":"a","content_type":"text/plain","data":"!"}]}`).at("error", "fields", "files"), "The data must be base64.")
	equal(t, "nothing", len(ada.want(200, "GET", "/conversations/"+second, "").kinds()), 0)
	ada.want(201, "POST", inboxPath+"/"+second+"/notes", `{"text":"","files":[{"name":"a.txt","content_type":"text/plain","data":"eA=="}]}`)
	ada.mention(404, "99", "x")
}

func TestOnlyThoseWhoSeeAConversationAreMentioned(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.addUser("jonas@example.com", "Jonas Weber", false)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	colleagues := func(c *client) []string {
		return as[struct {
			Colleagues []api.Colleague `json:"colleagues"`
		}](c.want(200, "GET", inboxPath+"/"+id+"/colleagues", "")).ids("colleagues")
	}
	same(t, "by name", colleagues(ada), "3", "2")
	same(t, "without oneself", colleagues(mei), "1", "3")

	ada.assign(id, "admin", "1")
	desk := ada.team("Desk", `"manual"`, "2")
	for _, role := range []string{"own", "none"} {
		s.role(ada, role)
		same(t, role, colleagues(ada), "3")
		ada.mention(400, id, "@Mei Tanaka", "3", "2")
	}
	s.role(ada, "team", "write_conversations")
	same(t, "in no team of hers", colleagues(ada), "3")
	mei.want(404, "GET", inboxPath+"/"+id+"/colleagues", "")
	mei.mention(404, id, "x")
	mei.want(404, "PUT", inboxPath+"/"+id+"/mentions-seen", "")
	equal(t, "nothing was written", strings.Contains(fmt.Sprint(ada.want(200, "GET", "/conversations/"+id, "").kinds()), "note"), false)

	ada.assign(id, "team", desk)
	same(t, "in her team", colleagues(ada), "3", "2")
	ada.mention(201, id, "@Mei Tanaka", "2")
	equal(t, "unseen", mei.unseen(), "1 0 0")

	// It is gone with the access, and back with it.
	ada.assign(id, "team", "0")
	ada.assign(id, "admin", "1")
	same(t, "view after losing access", mei.inbox("mentioned=true"))
	equal(t, "number after losing access", mei.unseen(), "0 0 0")
	mei.want(404, "GET", inboxPath+"/"+id, "")
	ada.assign(id, "admin", "2")
	equal(t, "back", mei.unseen(), "1 0 0")

	s.exec("UPDATE users SET active = false WHERE number = 3")
	same(t, "without former colleagues", colleagues(ada), "2")
	ada.mention(400, id, "@Jonas Weber", "3")
}
