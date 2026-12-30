package server

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/conversations"
)

const teamsPath = "/api/greetwell/1/teams"

func (c *client) team(name, how string, members ...string) string {
	c.site.t.Helper()
	list := ""
	if len(members) > 0 {
		list = `"` + strings.Join(members, `","`) + `"`
	}
	return as[api.Team](c.want(201, "POST", teamsPath, fmt.Sprintf(`{"name":%q,"distribution":%s,"members":[%s]}`, name, how, list))).at("id").(string)
}

func (c *client) assign(id, kind, to string) reply {
	c.site.t.Helper()
	return c.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"assignment","type":%q,"admin_id":%s,"assignee_id":%q}`, kind, c.want(200, "GET", "/me", "").at("id"), to))
}

func (c *client) away(number string, away, handsOver bool) {
	c.site.t.Helper()
	as[api.Admin](c.want(200, "PUT", "/admins/"+number+"/away", fmt.Sprintf(`{"away_mode_enabled":%t,"away_mode_reassign":%t}`, away, handsOver)))
}

func (s *site) shareOut() {
	s.t.Helper()
	if err := conversations.ShareOut(s.t.Context(), s.db); err != nil {
		s.t.Fatal(err)
	}
}

const again = `{"message_type":"comment","type":"user","email":"rosa@example.com","body":"x"}`

func TestTeams(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	id := ada.team("Support", `"load_balanced","most":2`, "1", "2", "2")
	r := as[api.TeamList](mei.want(200, "GET", "/teams", ""))
	same(t, "teams", r.ids("teams"), id)
	equal(t, "limit", r.at("teams", 0, "assignment_limit"), 2.0)
	equal(t, "team of Mei", as[api.Admin](mei.want(200, "GET", "/admins/2", "")).at("team_ids", 0), mustNumber(t, id))
	equal(t, "members once", len(as[api.Team](mei.want(200, "GET", "/teams/"+id, "")).at("admin_ids").([]any)), 2)
	equal(t, "code", mei.want(404, "GET", "/teams/99", "").at("errors", 0, "code"), "team_not_found")
	mei.want(403, "POST", teamsPath, "{}")
	for _, body := range []string{`{}`, `{"name":"x","distribution":"luck","members":[]}`, `{"name":"x","distribution":"manual","members":["99"]}`, `{"name":"x","distribution":"manual","members":["x"]}`,
		`{"name":"x","distribution":"manual","most":3,"members":[]}`, `{"name":"x","distribution":"load_balanced","most":0,"members":[]}`} {
		ada.want(400, "POST", teamsPath, body)
	}
	ada.want(409, "POST", teamsPath, `{"name":"support","distribution":"manual","members":[]}`)
	r = as[api.Team](ada.want(200, "PUT", teamsPath+"/"+id, `{"name":"Helpers","distribution":"manual","members":["1"]}`))
	equal(t, "members", len(r.at("admin_ids").([]any)), 1)
	ada.want(404, "PUT", teamsPath+"/99", `{"name":"x","distribution":"manual","members":[]}`)

	talk := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	equal(t, "team", ada.assign(talk, "team", id).at("team_assignee_id"), mustNumber(t, id))
	ada.want(204, "DELETE", teamsPath+"/"+id, "")
	ada.want(404, "DELETE", teamsPath+"/"+id, "")
	c := as[api.Conversation](ada.want(200, "GET", "/conversations/"+talk, ""))
	equal(t, "team after deleting it", c.at("team_assignee_id"), nil)
	equal(t, "assigned to a team that is gone", c.part(0, "assigned_to"), nil)
}

func mustNumber(t *testing.T, id string) float64 {
	t.Helper()
	n, err := strconv.ParseFloat(id, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSharingOut(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.addUser("kim@example.com", "Kim Park", false)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	begin := func(n int) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = ada.begin(rosa, "Hello")
		}
		return ids
	}
	has := func(who string) float64 {
		t.Helper()
		return ada.want(200, "POST", "/conversations/search", `{"query":{"operator":"AND","value":[{"field":"admin_assignee_id","operator":"=","value":`+who+`},{"field":"open","operator":"=","value":true}]}}`).at("total_count").(float64)
	}

	// In turn, with all of them at once.
	turns := ada.team("Turns", `"round_robin"`, "1", "2", "3")
	todo := make(chan string, 30)
	for _, id := range begin(30) {
		todo <- id
	}
	got := atOnce(30, func() int {
		return ada.status("POST", "/conversations/"+<-todo+"/parts", fmt.Sprintf(`{"message_type":"assignment","type":"team","admin_id":"1","assignee_id":%q}`, turns))
	})
	equal(t, "assigned", got[200], 30)
	for _, who := range []string{"1", "2", "3"} {
		equal(t, "share of "+who, has(who), 10.0)
	}
	s.exec("DELETE FROM conversations")

	// By workload, up to a limit. The rest waits.
	mei.away("2", true, false)
	mei.want(403, "PUT", "/admins/3/away", `{"away_mode_enabled":true,"away_mode_reassign":false}`)
	mei.want(400, "PUT", "/admins/2/away", `{"away_mode_enabled":true}`)
	load := ada.team("Load", `"load_balanced","most":2`, "2", "3")
	ids := begin(4)
	c := ada.assign(ids[0], "team", load)
	same(t, "parts", c.kinds(), "assignment", "assignment")
	equal(t, "to the team", c.part(0, "assigned_to", "type"), "team")
	equal(t, "by itself", c.part(1, "author", "type"), "bot")
	for _, id := range ids[1:] {
		ada.assign(id, "team", load)
	}
	equal(t, "Kim has", has("3"), 2.0)
	equal(t, "Mei is away", has("2"), 0.0)
	s.shareOut()
	equal(t, "nobody is free", ada.want(200, "GET", "/conversations/"+ids[2], "").at("admin_assignee_id"), nil)
	ada.talk(200, ids[0], "parts", `{"message_type":"close","type":"admin","admin_id":"1"}`)
	s.shareOut()
	equal(t, "the oldest is next", ada.want(200, "GET", "/conversations/"+ids[2], "").at("admin_assignee_id"), 3.0)
	mei.away("2", false, false)
	atOnce(4, func() int { s.shareOut(); return 0 })
	c = ada.want(200, "GET", "/conversations/"+ids[3], "")
	equal(t, "Mei is back", c.at("admin_assignee_id"), 2.0)
	same(t, "given once", c.kinds(), "assignment", "assignment")

	// Nobody gets one whose role doesn't let them answer.
	s.role(ada, "all")
	only := ada.team("Only Mei", `"round_robin"`, "2")
	id := begin(1)[0]
	equal(t, "assignee", ada.assign(id, "team", only).at("admin_assignee_id"), nil)
	// What waits in a team that goes doesn't stop the others.
	ada.want(204, "DELETE", teamsPath+"/"+only, "")
	s.shareOut()
	s.role(ada, "none")
	ada.talk(400, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"2"}`)
	ada.talk(400, id, "parts", `{"message_type":"assignment","type":"team","admin_id":"1","assignee_id":"99"}`)
}

func TestTeamAndPerson(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.addUser("kim@example.com", "Kim Park", false)
	ada := s.signIn("ada@example.com")
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	with, without := ada.team("With", `"manual"`, "2"), ada.team("Without", `"manual"`, "1")
	ada.assign(id, "admin", "2")
	c := ada.assign(id, "team", with)
	equal(t, "stays in their team", c.at("admin_assignee_id"), 2.0)
	c = ada.assign(id, "team", without)
	equal(t, "doesn't in another", c.at("admin_assignee_id"), nil)
	c = ada.assign(id, "admin", "3")
	equal(t, "keeps the team", c.at("team_assignee_id"), mustNumber(t, without))
	c = ada.assign(id, "team", "0")
	equal(t, "no team", c.at("team_assignee_id"), nil)
	equal(t, "keeps the person", c.at("admin_assignee_id"), 3.0)
	equal(t, "unassigned", c.part(4, "assigned_to", "type"), "nobody_admin")
	if seen := s.seen(); strings.Contains(seen, "assign") {
		t.Errorf("customers see %s", seen)
	}
}

func TestHandingOver(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.addUser("kim@example.com", "Kim Park", false)
	ada := s.signIn("ada@example.com")
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	team := ada.team("Turns", `"round_robin"`, "2", "3")
	equal(t, "first", ada.assign(id, "team", team).at("admin_assignee_id"), 2.0)
	ada.away("2", true, false)
	equal(t, "stays while Mei is away", ada.talk(200, id, "reply", again).at("admin_assignee_id"), 2.0)
	ada.away("2", true, true)
	c := ada.want(200, "GET", "/conversations/"+id, "")
	equal(t, "stays until the contact writes", c.at("admin_assignee_id"), 2.0)
	equal(t, "goes to Kim", ada.talk(200, id, "reply", again).at("admin_assignee_id"), 3.0)

	// Kim leaves, and nobody is free. It opens again, and then Mei is back.
	member := ada.want(200, "GET", rolesPath, "").at("roles", 0, "id")
	ada.want(200, "PUT", peoplePath+"/3", fmt.Sprintf(`{"name":"Kim","administrator":false,"role":%q,"active":false}`, member))
	equal(t, "nobody", ada.talk(200, id, "reply", again).at("admin_assignee_id"), nil)
	ada.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"1","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	ada.away("2", false, false)
	s.shareOut()
	equal(t, "not while it is snoozed", ada.want(200, "GET", "/conversations/"+id, "").at("admin_assignee_id"), nil)
	equal(t, "opens for Mei", ada.talk(200, id, "reply", again).at("admin_assignee_id"), 2.0)
}

func TestOnlyTheirTeams(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	theirs, other := ada.team("Theirs", `"manual"`, "1", "2"), ada.team("Other", `"manual"`, "1")
	made := map[string]string{}
	for _, c := range [][3]string{{"nobody", "", ""}, {"mine", "", "2"}, {"team", theirs, ""}, {"colleague", theirs, "1"}, {"other", other, ""}, {"stranger", "", "1"}, {"mine in other", other, "2"}} {
		id := ada.begin(rosa, c[0])
		if c[1] != "" {
			ada.assign(id, "team", c[1])
		}
		if c[2] != "" {
			ada.assign(id, "admin", c[2])
		}
		made[id] = c[0]
	}
	for sees, want := range map[string]string{"team": "mine in other,colleague,team,mine,nobody", "own": "mine in other,team,mine,nobody"} {
		s.role(ada, sees, "write_conversations")
		r := mei.want(200, "GET", "/conversations", "")
		var names []string
		for _, id := range r.ids("conversations") {
			names = append(names, made[id])
		}
		equal(t, sees+" sees", strings.Join(names, ","), want)
		equal(t, sees+" count", r.at("total_count"), float64(len(names)))
		for id, name := range made {
			status := 404
			if strings.Contains(","+want+",", ","+name+",") {
				status = 200
			}
			mei.want(status, "GET", "/conversations/"+id, "")
			mei.want(status, "PUT", "/conversations/"+id, `{"read":true}`)
		}
	}
}
