package server

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/api"
)

const (
	peoplePath = "/api/greetwell/1/people"
	rolesPath  = "/api/greetwell/1/roles"
)

// role adds a role and gives it to Mei.
func (s *site) role(ada *client, conversations string, permissions ...string) string {
	s.t.Helper()
	list := ""
	if len(permissions) > 0 {
		list = `"` + strings.Join(permissions, `","`) + `"`
	}
	id := as[api.Role](ada.want(201, "POST", rolesPath, fmt.Sprintf(`{"name":"Role %s %s","conversations":%q,"permissions":[%s]}`, conversations, strings.Join(permissions, " "), conversations, list))).at("id").(string)
	as[api.Person](ada.want(200, "PUT", peoplePath+"/2", fmt.Sprintf(`{"name":"Mei Tanaka","administrator":false,"active":true,"role":%q}`, id)))
	return id
}

// open are the operations that need no right, only an account or not even that. Think
// twice before adding one: everything else refuses someone whose role allows nothing.
// TestVisitorAccess and TestWidgetChatAccess check the visitor routes.
var open = regexp.MustCompile(`^(GET (/api/greetwell/1/response-times|/widget/config|/widget/help/search|/articles|/articles/\{article_id\}|/articles/search|/help_center/collections|/help_center/collections/\{collection_id\}|/help_center/help_centers|/help_center/help_centers/\{help_center_id\}|/api/greetwell/1/help/(center|collections|articles|articles/\{id\}))|POST /api/greetwell/1/mailboxes/\{id\}/inbound|\w+ (/healthz|/widget/(visitor(/email)?|away|unread|live|chats(/\{id\}(/messages|/seen|/typing)?)?|files/\{id\})|/me|/admins|/admins/\{admin_id\}(/away)?|/teams|/teams/\{team_id\}|/api/greetwell/1/(session|tokens|tokens/\{id\}|sign-in|oidc/.*|live|presence/\{id\})))$`)

func TestEveryOperationAsksForRights(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	token := mei.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)
	s.role(ada, "none")
	program := s.withToken("mei@example.com", token)
	part := regexp.MustCompile(`\{\w+\}`)
	tried := 0
	for _, operation := range declared(t) {
		if open.MatchString(operation) {
			continue
		}
		method, path, _ := strings.Cut(operation, " ")
		for _, c := range []*client{mei, program} {
			c.want(403, method, part.ReplaceAllString(path, "1"), "")
		}
		tried++
	}
	if tried < 45 {
		t.Errorf("only %d operations were tried", tried)
	}
	// Presence depends on what someone is present at.
	for _, kind := range []string{"contact", "conversation"} {
		mei.want(403, "PUT", "/api/greetwell/1/presence/tab", fmt.Sprintf(`{"subject":{"kind":%q,"id":"1"},"doing":"reading"}`, kind))
	}
}

func TestOnlyWhatTheRoleAllows(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	id := ada.begin(rosa, "Hello")
	comment := `{"message_type":"comment","type":"admin","admin_id":"2","body":"x"}`

	s.role(ada, "all")
	mei.want(200, "GET", "/conversations/"+id, "")
	mei.want(403, "POST", "/conversations/"+id+"/reply", comment)
	mei.want(403, "PUT", "/conversations/"+id, `{"read":true}`)
	mei.want(403, "GET", "/contacts/"+rosa, "")

	s.role(ada, "all", "write_conversations", "see_contacts")
	mei.want(200, "POST", "/conversations/"+id+"/reply", comment)
	mei.want(200, "GET", "/contacts/"+rosa, "")
	mei.want(403, "PUT", "/contacts/"+rosa, `{"name":"x"}`)
	mei.want(403, "POST", "/contacts/"+rosa+"/notes", `{"body":"x"}`)

	s.role(ada, "all", "delete_conversations", "see_contacts", "delete_contacts")
	mei.want(403, "POST", "/conversations/"+id+"/reply", comment)
	mei.want(200, "DELETE", "/conversations/"+id, "")
	mei.want(200, "DELETE", "/contacts/"+rosa, "")
}

func TestOnlyOwnConversations(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	s.role(ada, "own", "write_conversations", "delete_conversations")
	assign := func(id, to string) {
		t.Helper()
		ada.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":%q}`, to))
	}
	mine, free, hidden := ada.begin(rosa, "Mine"), ada.begin(rosa, "Free"), ada.begin(rosa, "SECRET")
	c := ada.talk(200, hidden, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"x","attachment_files":[{"name":"a.txt","content_type":"text/plain","data":"eA=="}]}`)
	file := c.part(0, "attachments", 0, "url").(string)
	assign(mine, "2")
	assign(hidden, "1")

	r := mei.want(200, "GET", "/conversations", "")
	same(t, "list", r.ids("conversations"), free, mine)
	equal(t, "count", r.at("total_count"), 2.0)
	for _, query := range []string{`{"field":"source.body","operator":"~","value":"SECRET"}`, `{"field":"id","operator":"=","value":"` + hidden + `"}`,
		`{"operator":"OR","value":[{"field":"admin_assignee_id","operator":"=","value":1},{"field":"source.body","operator":"=","value":"secret"}]}`} {
		equal(t, "found", mei.want(200, "POST", "/conversations/search", `{"query":`+query+`}`).at("total_count"), 0.0)
	}
	comment := `{"message_type":"comment","type":"admin","admin_id":"2","body":"x"}`
	mei.want(200, "GET", "/conversations/"+mine, "")
	mei.want(200, "POST", "/conversations/"+free+"/reply", comment)
	for _, try := range [][3]string{{"GET", "", ""}, {"PUT", "", `{"read":true}`}, {"DELETE", "", ""}, {"POST", "/reply", comment},
		{"POST", "/reply", `{"message_type":"comment","type":"user","email":"rosa@example.com","body":"x"}`},
		{"POST", "/parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":"2"}`},
		{"POST", "/customers", `{"admin_id":"2","customer":{"email":"new@example.com"}}`}, {"DELETE", "/customers/" + rosa, `{"admin_id":"2"}`}} {
		equal(t, try[0]+try[1], as[api.ErrorList](mei.want(404, try[0], "/conversations/"+hidden+try[1], try[2])).at("errors", 0, "message"), "There is no such conversation.")
	}
	mei.want(404, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"source","conversation_id":%q,"source_id":%q}`, hidden, c.at("source", "id")))
	mei.want(404, "PUT", "/api/greetwell/1/presence/tab", fmt.Sprintf(`{"subject":{"kind":"conversation","id":%q},"doing":"reading"}`, hidden))
	res, _ := mei.download(file)
	equal(t, "file", res.StatusCode, 404)
	equal(t, "last is the newest that Mei sees", mei.talk(200, "last", "reply", `{"message_type":"comment","type":"user","email":"rosa@example.com","body":"x"}`).at("id"), free)

	// Whoever gives a conversation away doesn't see it any more.
	mei.talk(200, mine, "parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":"1"}`)
	mei.want(404, "GET", "/conversations/"+mine, "")
	assign(hidden, "2")
	mei.want(200, "GET", "/conversations/"+hidden, "")
}

func TestPeople(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	member := ada.want(200, "GET", rolesPath, "").at("roles", 0, "id").(string)
	add := func(status int, more string) reply {
		t.Helper()
		return ada.want(status, "POST", peoplePath, fmt.Sprintf(`{"name":"Jonas Weber","email":"Jonas@example.com","administrator":false,"role":%q,"password":%q%s}`, member, password, more))
	}
	jonas := as[api.Person](add(201, "")).at("id").(string)
	add(409, "")
	for _, more := range []string{`,"name":" "`, `,"email":"jonas"`, `,"role":null`, `,"role":"99"`, `,"administrator":true`, `,"password":"short"`, `,"colour":"red"`} {
		add(400, more)
	}
	r := ada.want(200, "GET", peoplePath+"?q=web+JON", "")
	same(t, "found", r.ids("people"), jonas)
	equal(t, "role", r.at("people", 0, "roleName"), "Member")
	ada.want(200, "GET", peoplePath+"?q=%25", "")

	// Rights and the end of an account work at once, also for tokens.
	them := s.signIn("jonas@example.com")
	token := them.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)
	change := func(status int, id, body string) { t.Helper(); ada.want(status, "PUT", peoplePath+"/"+id, body) }
	them.want(403, "GET", peoplePath, "")
	change(200, jonas, `{"name":"Jonas W","administrator":true,"role":null,"active":true}`)
	them.want(200, "GET", peoplePath, "")
	s.withToken("jonas@example.com", token).want(403, "GET", peoplePath, "")
	change(200, jonas, `{"name":"Jonas W","administrator":true,"role":null,"active":true,"password":"another good password"}`)
	equal(t, "signed out by a new password", them.who(), "")
	s.withToken("jonas@example.com", token).want(200, "GET", "/me", "")
	change(200, jonas, fmt.Sprintf(`{"name":"Jonas W","administrator":false,"role":%q,"active":false}`, member))
	s.withToken("jonas@example.com", token).want(401, "GET", "/me", "")
	equal(t, "former teammate", as[api.Admin](mei.want(200, "GET", "/admins/"+jonas, "")).at("name"), "Jonas W")
	equal(t, "code", mei.want(404, "GET", "/admins/99", "").at("errors", 0, "code"), "admin_not_found")

	change(404, "99", fmt.Sprintf(`{"name":"x","administrator":false,"role":%q,"active":true}`, member))
	change(409, "1", fmt.Sprintf(`{"name":"Ada","administrator":false,"role":%q,"active":true}`, member))
	change(409, "1", `{"name":"Ada","administrator":true,"role":null,"active":false}`)
	equal(t, "name after what was refused", mei.want(200, "GET", "/admins/1", "").at("name"), "Ada Bello")
	mei.want(403, "PUT", peoplePath+"/2", `{"name":"Mei","administrator":true,"role":null,"active":true}`)

	me := as[api.AdminWithApp](mei.want(200, "GET", "/me", ""))
	equal(t, "me", me.at("id"), "2")
	equal(t, "verified", me.at("email_verified"), false)
}

func TestLastAdministrators(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.addUser("kim@example.com", "Kim Park", true)
	ada, kim := s.signIn("ada@example.com"), s.signIn("kim@example.com")
	// Both step down at the same time.
	turn := make(chan *client, 2)
	turn <- ada
	turn <- kim
	number := map[*client]string{ada: "1", kim: "3"}
	got := atOnce(2, func() int {
		c := <-turn
		return c.status("PUT", peoplePath+"/"+number[c], `{"name":"x","administrator":true,"role":null,"active":false}`)
	})
	if got[200] != 1 || got[409]+got[401] != 1 {
		t.Errorf("got %v", got)
	}
}

func TestRoles(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	roles := ada.want(200, "GET", rolesPath, "")
	equal(t, "people", roles.at("roles", 0, "people"), 1.0)
	member := roles.at("roles", 0, "id").(string)
	ada.want(409, "DELETE", rolesPath+"/"+member, "")
	for _, body := range []string{`{}`, `{"name":"x","conversations":"some","permissions":[]}`, `{"name":"x","conversations":"all","permissions":["everything"]}`,
		`{"name":"x","conversations":"all","permissions":["write_contacts"]}`, `{"name":"x","conversations":"none","permissions":["write_conversations"]}`} {
		ada.want(400, "POST", rolesPath, body)
	}
	ada.want(409, "POST", rolesPath, `{"name":"member","conversations":"all","permissions":[]}`)
	id := s.role(ada, "own")
	as[api.Role](ada.want(200, "PUT", rolesPath+"/"+id, `{"name":"Helpers","conversations":"all","permissions":["see_contacts"]}`))
	ada.want(409, "PUT", rolesPath+"/"+id, `{"name":"Member","conversations":"all","permissions":[]}`)
	equal(t, "Mei may", fmt.Sprint(s.signIn("mei@example.com").want(200, "GET", sessionPath, "").at("user", "access")), "map[conversations:all permissions:[see_contacts]]")
	ada.want(409, "DELETE", rolesPath+"/"+id, "")
	s.role(ada, "all")
	ada.want(204, "DELETE", rolesPath+"/"+id, "")
	ada.want(404, "DELETE", rolesPath+"/"+id, "")
	ada.want(404, "PUT", rolesPath+"/"+id, `{"name":"x","conversations":"all","permissions":[]}`)
}

func TestMailboxCheckAccess(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	token := ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)
	for _, c := range []*client{s.signIn("mei@example.com"), s.withToken("ada@example.com", token)} {
		c.want(403, "GET", "/api/greetwell/1/mailboxes", "")
		c.want(403, "POST", "/api/greetwell/1/mailboxes/1/check", "")
	}
	ada.want(404, "POST", "/api/greetwell/1/mailboxes/999/check", "")
}
