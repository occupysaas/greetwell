package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/api"
)

const repliesPath = "/api/greetwell/1/saved-replies"

func replyBody(name, text string, shared bool) string {
	return fmt.Sprintf(`{"name":%q,"text":%q,"shared":%t}`, name, text, shared)
}

// saved adds a reply and returns its id.
func (c *client) saved(name, text string, shared bool) string {
	c.site.t.Helper()
	return as[api.SavedReply](c.want(201, "POST", repliesPath, replyBody(name, text, shared))).at("id").(string)
}

// filled returns a reply for a conversation, and the fields that are empty.
func (c *client) filled(conversation, reply string) string {
	c.site.t.Helper()
	r := as[api.FilledReply](c.want(200, "GET", inboxPath+"/"+conversation+"/saved-replies/"+reply, ""))
	return fmt.Sprint(r.at("text"), r.at("missing"))
}

func TestSavedReplies(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	talk := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	hers, shared := ada.saved("Secret plan", "SECRET", false), ada.saved("opening hours", "From 9 to 5", true)
	mine := mei.saved("Thanks", "Thank you 100%", false)

	// Private ones are nobody else's, whoever asks.
	same(t, "of Mei", mei.want(200, "GET", repliesPath, "").ids("replies"), shared, mine)
	same(t, "of Ada", ada.want(200, "GET", repliesPath, "").ids("replies"), shared, hers)
	for reader, id := range map[*client]string{mei: hers, ada: mine} {
		reader.want(404, "PUT", repliesPath+"/"+id, replyBody("x", "x", false))
		reader.want(404, "PUT", repliesPath+"/"+id, replyBody("x", "x", true))
		reader.want(404, "DELETE", repliesPath+"/"+id, "")
		reader.want(404, "GET", inboxPath+"/"+talk+"/saved-replies/"+id, "")
	}
	same(t, "a search for a private one", mei.want(200, "GET", repliesPath+"?q=secret", "").ids("replies"))
	same(t, "kind", mei.want(200, "GET", repliesPath+"?kind=private", "").ids("replies"), mine)
	same(t, "shared", mei.want(200, "GET", repliesPath+"?kind=shared", "").ids("replies"), shared)
	same(t, "words", mei.want(200, "GET", repliesPath+"?q=9+OPEN", "").ids("replies"), shared)
	same(t, "signs", mei.want(200, "GET", repliesPath+"?q=100%25", "").ids("replies"), mine)

	// Without the permission, shared ones are only for use.
	equal(t, "used", mei.filled(talk, shared), "From 9 to 5[]")
	mei.want(403, "POST", repliesPath, replyBody("x", "x", true))
	mei.want(403, "PUT", repliesPath+"/"+shared, replyBody("x", "x", true))
	mei.want(403, "PUT", repliesPath+"/"+mine, replyBody("Thanks", "x", true))
	mei.want(403, "DELETE", repliesPath+"/"+shared, "")
	ada.want(400, "POST", rolesPath, `{"name":"x","conversations":"all","permissions":["write_shared_replies"]}`)
	s.role(ada, "all", "write_conversations", "write_shared_replies")
	mei.want(200, "PUT", repliesPath+"/"+mine, replyBody("Thanks", "Thanks!", true))
	mei.want(400, "PUT", repliesPath+"/"+mine, replyBody("Thanks", "Thanks!", false))
	mei.want(200, "PUT", repliesPath+"/"+shared, replyBody("Opening hours", "From 9 to 6", true))
	same(t, "after sharing", ada.want(200, "GET", repliesPath, "").ids("replies"), shared, hers, mine)

	// Names are unique among shared ones, and among one's own.
	mei.want(409, "POST", repliesPath, replyBody("OPENING  hours", "x", true))
	mei.want(409, "PUT", repliesPath+"/"+mine, replyBody("opening hours", "x", true))
	mei.saved("Opening hours", "Mine", false)
	mei.saved("Secret plan", "Not hers", false)
	for _, body := range []string{`{}`, replyBody(" ", "x", false), replyBody("x", " ", false), replyBody("x", "{{user.age}}", false), replyBody(strings.Repeat("x", 101), "x", false),
		replyBody("x", strings.Repeat("x", 10_001), false), `{"name":"x","text":"x","shared":false,"owner":1}`, `{"name":"x","text":"\u0000","shared":false}`} {
		mei.want(400, "POST", repliesPath, body)
	}
	mei.want(204, "DELETE", repliesPath+"/"+shared, "")
	mei.want(404, "DELETE", repliesPath+"/"+shared, "")
	for _, query := range []string{"kind=all", "cursor=x", "owner=1", "q=%00"} {
		mei.want(400, "GET", repliesPath+"?"+query, "")
	}

	s.role(ada, "all", "see_contacts")
	mei.want(403, "GET", repliesPath, "")
	mei.want(403, "GET", inboxPath+"/"+talk+"/saved-replies/"+mine, "")
}

func TestManySavedReplies(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	s.exec("INSERT INTO saved_replies (owner, name, body) SELECT 2, 'Reply ' || n, 'x' FROM generate_series(1, 190) n")
	known := map[string]bool{}
	for address := repliesPath; address != ""; {
		r := mei.want(200, "GET", address, "")
		for _, id := range r.ids("replies") {
			known[id] = true
		}
		address, _ = r.at("next").(string)
	}
	equal(t, "over all pages", len(known), 190)
	made := atOnce(20, func() int { return mei.status("POST", repliesPath, replyBody("New "+tick(), "x", false)) })
	equal(t, "at most 200", made[201], 10)
}

func TestFillingInReplies(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa <b>Maria</b>  Almeida","phone":"+1 555 0100"}`)
	noa := ada.contact(`{"email":"noa@example.com","name":"{{user.email}}"}`)
	ada.attach(rosa, ada.company("hill"))
	talk := ada.begin(rosa, "Hello")
	all := ada.saved("All", `{{user.first_name}}, {{user.name}}, {{user.email}}, {{user.phone|fallback:"none"}}, {{company.name}}, {{teammate.first_name}} {{teammate.name}}`, true)
	short := ada.saved("Short", "Hi {{user.name}}", true)

	equal(t, "without a name", ada.filled(talk, all), "Rosa, Rosa <b>Maria</b> Almeida, rosa@example.com, +1 555 0100, {{company.name}}, Ada Ada Bello[{{company.name}}]")
	s.exec("UPDATE companies SET name = 'Hill Couriers'")
	equal(t, "company", strings.Contains(ada.filled(talk, all), "Hill Couriers, Ada"), true)
	ada.attach(rosa, ada.company("river"))
	equal(t, "several companies", strings.Contains(ada.filled(talk, all), "[{{company.name}}]"), true)
	s.exec("DELETE FROM contact_companies WHERE company_id <> (SELECT id FROM companies WHERE company_id = 'hill')")

	// Whoever wrote last counts. Their name isn't filled in again.
	ada.want(200, "POST", "/conversations/"+talk+"/customers", fmt.Sprintf(`{"admin_id":"1","customer":{"intercom_user_id":%q}}`, noa))
	equal(t, "still Rosa", ada.filled(talk, short), "Hi Rosa <b>Maria</b> Almeida[]")
	ada.talk(200, talk, "reply", `{"message_type":"comment","type":"user","email":"noa@example.com","body":"Me too"}`)
	equal(t, "now Noa", ada.filled(talk, short), "Hi {{user.email}}[]")
	ada.talk(200, talk, "reply", `{"message_type":"comment","type":"user","email":"rosa@example.com","body":"And me"}`)

	// The phone number and company are for those who see contacts.
	s.role(ada, "own", "write_conversations")
	equal(t, "without contacts", mei.filled(talk, all), "Rosa, Rosa <b>Maria</b> Almeida, rosa@example.com, none, {{company.name}}, Mei Mei Tanaka[{{company.name}}]")
	ada.assign(talk, "admin", "1")
	mei.want(404, "GET", inboxPath+"/"+talk+"/saved-replies/"+all, "")
	ada.want(404, "GET", inboxPath+"/"+talk+"/saved-replies/99", "")
	ada.want(404, "GET", inboxPath+"/99/saved-replies/"+all, "")
	equal(t, "nothing was written", len(ada.want(200, "GET", "/conversations/"+talk, "").kinds()), 4)
}
