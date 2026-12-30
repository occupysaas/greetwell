package server

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/conversations"
)

const timesPath = "/api/greetwell/1/response-times"

// times are targets in minutes, around the clock. Empty text is none.
func times(first, next, closing string) string {
	for _, one := range []*string{&first, &next, &closing} {
		if *one == "" {
			*one = "null"
		}
	}
	return fmt.Sprintf(`{"zone":"UTC","hours":[],"holidays":[],"firstReply":%s,"nextReply":%s,"closing":%s}`, first, next, closing)
}

func (c *client) promise(team, body string) {
	c.site.t.Helper()
	as[api.ResponseTimes](c.want(200, "PUT", timesPath+"/"+team, body))
}

// clocks says how the clocks of a conversation are, such as "first_reply 60, closing paused",
// with the minutes that are left.
func (c *client) clocks(id string) string {
	c.site.t.Helper()
	r := as[api.InboxItem](c.want(200, "GET", inboxPath+"/"+id, ""))
	out := []string{}
	for i := range r.at("clocks").([]any) {
		state := ""
		switch due := r.at("clocks", i, "dueAt"); {
		case r.at("clocks", i, "result") != nil:
			state = r.at("clocks", i, "result").(string)
		case r.at("clocks", i, "missed") == true:
			state = "late"
		case r.at("clocks", i, "paused") == true:
			state = "paused"
		default:
			state = fmt.Sprint(int(time.Until(time.Unix(int64(due.(float64)), 0)).Minutes() + 0.99))
		}
		out = append(out, fmt.Sprint(r.at("clocks", i, "kind"), " ", state))
	}
	return strings.Join(out, ", ")
}

// pass lets time go by for the clocks of a conversation.
func (s *site) pass(id string, minutes int) {
	s.t.Helper()
	s.exec(`UPDATE response_clocks SET started_at = started_at - $2 * interval '1 minute', since = since - $2 * interval '1 minute', warns_at = warns_at - $2 * interval '1 minute',
		ends_at = ends_at - $2 * interval '1 minute', missed_at = missed_at - $2 * interval '1 minute' WHERE conversation_id = $1::text::bigint AND ended_at IS NULL`, id, minutes)
	s.exec("UPDATE conversations SET due_at = due_at - $2 * interval '1 minute' WHERE id = $1::text::bigint", id, minutes)
}

func (s *site) warn() {
	s.t.Helper()
	if err := conversations.Warn(s.t.Context(), s.db, time.Now()); err != nil {
		s.t.Fatal(err)
	}
}

func (c *client) applied(id string) any {
	c.site.t.Helper()
	r := as[api.Conversation](c.want(200, "GET", "/conversations/"+id, ""))
	if r.at("sla_applied") == nil {
		return nil
	}
	return fmt.Sprint(r.at("sla_applied", "sla_name"), " ", r.at("sla_applied", "sla_status"))
}

const (
	fromUs     = `{"message_type":"comment","type":"admin","admin_id":"1","body":"Hi"}`
	noteFromUs = `{"message_type":"note","type":"admin","admin_id":"1","body":"Hm"}`
	shut       = `{"message_type":"close","type":"admin","admin_id":"1"}`
)

func TestResponseTimes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	desk := ada.team("Desk", `"manual"`, "2")
	type list struct {
		Standard *api.ResponseTimes `json:"standard"`
		Teams    []struct {
			ID    string             `json:"id"`
			Name  string             `json:"name"`
			Times *api.ResponseTimes `json:"times"`
		} `json:"teams"`
	}
	r := as[list](mei.want(200, "GET", timesPath, ""))
	equal(t, "at first", r.at("standard"), nil)
	equal(t, "team", r.at("teams", 0, "times"), nil)

	week := `{"zone":"Europe/Berlin","hours":[{"day":5,"from":540,"to":1020},{"day":1,"from":540,"to":1020}],"holidays":[{"date":"2026-12-25","name":"Christmas","annual":true}],"firstReply":240,"nextReply":null,"closing":960%s}`
	ada.promise("standard", times("60", "", ""))
	ada.promise(desk, fmt.Sprintf(week, ""))
	r = as[list](mei.want(200, "GET", timesPath, ""))
	equal(t, "standard", r.at("standard", "firstReply"), 60.0)
	equal(t, "zone", r.at("teams", 0, "times", "zone"), "Europe/Berlin")
	equal(t, "hours", r.at("teams", 0, "times", "hours", 0, "day"), 5.0)
	equal(t, "holiday", r.at("teams", 0, "times", "holidays", 0, "name"), "Christmas")
	equal(t, "none", r.at("teams", 0, "times", "nextReply"), nil)

	// Friday at 16:00: one hour is left, and three are on Monday.
	r = ada.want(200, "POST", timesPath+"/example", fmt.Sprintf(week, `,"at":"2026-03-06T16:00"`))
	monday := time.Date(2026, 3, 9, 11, 0, 0, 0, time.UTC)
	equal(t, "example", r.at("firstReply"), float64(monday.Unix()))
	equal(t, "without a target", r.at("nextReply"), nil)

	for _, body := range []string{times("0", "", ""), times("60001", "", ""), strings.Replace(times("1", "", ""), "UTC", "Mars/Base", 1), strings.Replace(times("1", "", ""), "UTC", "../x", 1),
		strings.Replace(times("60000", "", ""), `"hours":[]`, `"hours":[{"day":1,"from":0,"to":1}]`, 1), strings.Replace(times("1", "", ""), `"hours":[]`, `"hours":[{"day":7,"from":0,"to":1}]`, 1),
		strings.Replace(times("1", "", ""), `"holidays":[]`, `"holidays":[{"date":"2026-02-30","name":"","annual":false}]`, 1)} {
		ada.want(400, "PUT", timesPath+"/standard", body)
	}
	ada.want(400, "POST", timesPath+"/example", fmt.Sprintf(week, `,"at":"Friday"`))
	ada.want(404, "PUT", timesPath+"/99", times("1", "", ""))
	ada.want(404, "PUT", timesPath+"/x", times("1", "", ""))
	mei.want(403, "PUT", timesPath+"/standard", times("1", "", ""))
	mei.want(403, "DELETE", timesPath+"/standard", "")
	mei.want(403, "POST", timesPath+"/example", "{}")
	ada.want(204, "DELETE", timesPath+"/"+desk, "")
	ada.want(404, "DELETE", timesPath+"/"+desk, "")
	ada.promise(desk, times("1", "", ""))
	ada.want(204, "DELETE", teamsPath+"/"+desk, "")
	equal(t, "without the team", len(as[list](ada.want(200, "GET", timesPath, "")).at("teams").([]any)), 0)
}

func TestResponseClocks(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	before := ada.begin(rosa, "Before")
	equal(t, "nothing is set", ada.clocks(before), "")
	equal(t, "nothing applied", ada.applied(before), nil)
	ada.promise("standard", times("60", "30", "240"))
	equal(t, "the old one has none", ada.clocks(before), "")

	id := ada.begin(rosa, "Hello")
	equal(t, "begun", ada.clocks(id), "first_reply 60, closing 240")
	equal(t, "status", ada.applied(id), "Standard active")
	s.pass(id, 20)
	ada.writes(id, rosa, "Hello?")
	ada.talk(200, id, "reply", noteFromUs)
	ada.assign(id, "admin", "2")
	equal(t, "only an answer counts", ada.clocks(id), "first_reply 40, closing 220")
	ada.promise("standard", times("5", "5", "5"))
	ada.writes(id, rosa, "Hello?")
	equal(t, "new settings change nothing", ada.clocks(id), "first_reply 40, closing 220")

	ada.talk(200, id, "reply", fromUs)
	equal(t, "answered", ada.clocks(id), "first_reply met, closing paused")
	equal(t, "status", ada.applied(id), "Standard hit")
	ada.promise("standard", times("60", "30", "240"))
	s.pass(id, 500)
	ada.writes(id, rosa, "Thanks, but")
	equal(t, "the next one", ada.clocks(id), "first_reply met, next_reply 30, closing 220")

	// Snoozing pauses closing, but the customer still waits.
	ada.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"1","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	equal(t, "snoozed", ada.clocks(id), "first_reply met, next_reply 30, closing paused")
	ada.talk(200, id, "parts", `{"message_type":"open","type":"admin","admin_id":"1"}`)
	equal(t, "open again", ada.clocks(id), "first_reply met, next_reply 30, closing 220")
	s.pass(id, 31)
	equal(t, "late", ada.clocks(id), "first_reply met, next_reply late, closing 189")
	ada.talk(200, id, "reply", fromUs)
	equal(t, "stays missed", ada.clocks(id), "first_reply met, next_reply missed, closing paused")
	equal(t, "status", ada.applied(id), "Standard missed")
	ada.talk(200, id, "parts", shut)
	equal(t, "closed", ada.clocks(id), "first_reply met, next_reply missed, closing met")
	ada.writes(id, rosa, "One more thing")
	equal(t, "a new round", ada.clocks(id), "next_reply 30, closing 240")

	other := ada.begin(rosa, "Spam")
	ada.talk(200, other, "parts", shut)
	equal(t, "closed without an answer", ada.clocks(other), "first_reply cancelled, closing met")
	bye := ada.begin(rosa, "Bye")
	ada.talk(200, bye, "parts", strings.Replace(shut, `}`, `,"body":"Bye"}`, 1))
	equal(t, "closed with an answer", ada.clocks(bye), "first_reply met, closing met")

	// A teammate begins: nothing is due until the customer writes.
	ours := ada.want(200, "POST", "/messages", fmt.Sprintf(`{"message_type":"in_app","body":"News","from":{"type":"admin","id":1},"to":{"type":"user","id":%q}}`, rosa)).at("conversation_id").(string)
	equal(t, "ours", ada.clocks(ours), "")
	ada.writes(ours, rosa, "x")
	equal(t, "an answer to us", ada.clocks(ours), "next_reply 30, closing 240")

	old := ada.begin(rosa, "x")
	ada.talk(200, old, "parts", shut)
	ada.talk(200, old, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"body":"x","created_at":%d}`, rosa, time.Now().Add(-25*time.Hour).Unix()))
	equal(t, "an old message", ada.clocks(old), "first_reply cancelled, closing met")
	recent := ada.begin(rosa, "x")
	ada.talk(200, recent, "reply", fromUs)
	ada.talk(200, recent, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"body":"x","created_at":%d}`, rosa, time.Now().Add(-10*time.Minute).Unix()))
	equal(t, "ten minutes ago", ada.clocks(recent), "first_reply met, next_reply 20, closing 240")
}

func TestResponseClocksOfTeams(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	desk, shop, plain := ada.team("Desk", `"manual"`, "2"), ada.team("Shop", `"manual"`), ada.team("Plain", `"manual"`)
	ada.promise(desk, times("60", "", ""))

	// The first team gives it a target, and the time until then counts.
	id := ada.begin(rosa, "Hello")
	s.pass(id, 15)
	equal(t, "no team", ada.clocks(id), "")
	ada.assign(id, "team", desk)
	equal(t, "Desk", ada.clocks(id), "first_reply 45")
	equal(t, "status", ada.applied(id), "Desk active")
	ada.assign(id, "team", plain)
	equal(t, "a team without any", ada.clocks(id), "")
	ada.promise(shop, times("20", "", "100"))
	ada.promise("standard", times("90", "", ""))
	ada.assign(id, "team", shop)
	equal(t, "Shop", ada.clocks(id), "first_reply 5, closing 85")
	ada.assign(id, "team", plain)
	equal(t, "the standard", ada.clocks(id), "first_reply 75")
	ada.promise("standard", times("30", "", ""))
	ada.assign(id, "team", "0")
	equal(t, "still the standard", ada.clocks(id), "first_reply 75")
	ada.assign(id, "team", desk)
	ada.want(204, "DELETE", teamsPath+"/"+desk, "")
	equal(t, "without the team", ada.clocks(id), "first_reply 45")

	// The order.
	soon, none := ada.begin(rosa, "Soon"), ada.begin(rosa, "None")
	s.pass(soon, 40)
	ada.talk(200, none, "reply", fromUs)
	same(t, "due first", ada.inbox("sort=due"), soon, id, none)
	view := ada.want(201, "POST", viewsPath, `{"name":"Due","state":"open","assignee":"any","team":"any","sort":"due"}`)
	equal(t, "saved", view.at("sort"), "due")

	// Only those who see the conversation see its clocks.
	s.role(ada, "own")
	ada.assign(id, "admin", "1")
	mei.want(404, "GET", inboxPath+"/"+id, "")
}

func TestDueIsPaged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	ada.promise("standard", times("60", "", ""))
	first := ada.begin(rosa, "x")
	s.exec(`INSERT INTO conversations (delivered_as, state, due_at) SELECT 'customer_initiated', 'open', CASE WHEN n < 60 THEN now() + n * interval '1 day' END FROM generate_series(1, 120) n`)
	got := ada.inbox("sort=due")
	equal(t, "all", len(got), 121)
	equal(t, "first", got[0], first)
	known := map[string]bool{}
	for _, id := range got {
		known[id] = true
	}
	equal(t, "each once", len(known), 121)
}

func TestWarnings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa"}`)
	desk := ada.team("Desk", `"manual"`, "1", "2")
	ada.promise("standard", times("60", "60", ""))
	begin := func(kind, to string) string {
		id := ada.begin(rosa, "SECRET")
		if to != "" {
			ada.assign(id, kind, to)
		}
		for _, c := range []*client{ada, mei} {
			c.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
		}
		return id
	}

	id := begin("admin", "2")
	s.pass(id, 44)
	s.warn()
	equal(t, "too early", mei.notices(), "")
	s.pass(id, 2)
	// Several servers warn once.
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if err := conversations.Warn(t.Context(), s.db, time.Now()); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	s.warn()
	equal(t, "Mei", mei.notices(), "due "+id+" 1")
	equal(t, "nobody else", ada.notices(), "")
	r := as[noticeList](mei.want(200, "GET", noticesPath, ""))
	equal(t, "customer", r.at("notifications", 0, "customer"), "Rosa")
	equal(t, "by", r.at("notifications", 0, "by"), nil)
	p := s.post()
	p.later = 6 * time.Minute
	if got := p.sent(); len(got) != 1 || !strings.Contains(got[0], "Rosa") {
		t.Errorf("the email is %q", got)
	}

	// An answer from someone else settles it, before the email.
	mei.want(204, "PUT", inboxPath+"/"+id+"/seen", "")
	answered := begin("admin", "2")
	s.pass(answered, 50)
	s.warn()
	equal(t, "due", mei.notices(), "due "+answered+" 1")
	ada.talk(200, answered, "reply", fromUs)
	equal(t, "answered", mei.notices(), "")
	equal(t, "no email", len(p.sent()), 0)

	// Without an assignee the team hears it, and without a team nobody.
	team, nobody := begin("team", desk), begin("", "")
	s.pass(team, 50)
	s.pass(nobody, 50)
	s.warn()
	equal(t, "team, Ada", ada.notices(), "due "+team+" 1")
	equal(t, "team, Mei", mei.notices(), "due "+team+" 1")
	ada.want(204, "PUT", inboxPath+"/"+team+"/seen", "")
	mei.want(204, "PUT", inboxPath+"/"+team+"/seen", "")

	// What is missed already warns nobody, and says so in the inbox.
	late := begin("admin", "2")
	s.pass(late, 70)
	s.warn()
	equal(t, "late", mei.notices(), "")
	equal(t, "in the inbox", ada.clocks(late), "first_reply late")

	// Away, off, and without the right.
	mei.away("2", true, false)
	away := begin("admin", "2")
	s.pass(away, 50)
	s.warn()
	equal(t, "only in the list", as[noticeList](mei.want(200, "GET", noticesPath, "")).at("notifications", 0, "alert"), false)
	mei.want(204, "PUT", inboxPath+"/"+away+"/seen", "")
	mei.away("2", false, false)
	mei.choose(`"due":"off"`)
	off := begin("admin", "2")
	s.pass(off, 50)
	s.warn()
	equal(t, "off", mei.notices(), "")
	mei.choose(`"due":"all"`)
	hidden := begin("team", desk)
	s.role(ada, "own")
	s.exec("UPDATE conversations SET assignee = NULL WHERE id = $1::text::bigint", hidden)
	s.role(ada, "none")
	s.pass(hidden, 50)
	s.warn()
	s.role(ada, "all")
	equal(t, "without the right", mei.notices(), "")
	equal(t, "with it", ada.notices(), "due "+hidden+" 1")
}
