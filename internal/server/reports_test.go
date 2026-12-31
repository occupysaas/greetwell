package server

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
)

const (
	reportsPath = "/api/greetwell/1/reports"
	week        = "?from=2026-03-23&to=2026-03-29&timeZone=Europe/Berlin"
)

// told writes a conversation with dates into the database. Each line is a time in Berlin,
// who did what, and the state after it, such as "23 16:00 customer comment open".
func (s *site) told(contact, team, assignee string, lines ...string) string {
	s.t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		s.t.Fatal(err)
	}
	var id string
	for i, line := range lines {
		words := strings.Fields(line)
		at, err := time.ParseInLocation("2006-01-02 15:04", "2026-03-"+words[0]+" "+words[1], berlin)
		if err != nil {
			s.t.Fatal(err)
		}
		who, kind, state := words[2], words[3], words[4]
		author, admin := "user", any(nil)
		if who != "customer" {
			author, admin = "admin", map[string]int{"ada": 1, "mei": 2}[who]
		}
		if i == 0 {
			delivered := "customer_initiated"
			if author == "admin" {
				delivered = "admin_initiated"
			}
			if err := s.db.QueryRow(s.t.Context(), "INSERT INTO conversations (delivered_as, state, created_at, active_at, team, assignee) VALUES ($1, 'open', $2, $2, nullif($3, '')::text::bigint, nullif($4, '')::text::bigint) RETURNING id::text",
				delivered, at, team, assignee).Scan(&id); err != nil {
				s.t.Fatal(err)
			}
			s.exec("INSERT INTO conversation_contacts (conversation_id, contact_id) VALUES ($1::text::bigint, $2)", id, contact)
		}
		s.exec(`INSERT INTO conversation_parts (conversation_id, kind, public, author_type, contact_id, admin, body, body_text, state, created_at)
			VALUES ($1::text::bigint, $2, $3, $4, $5, $6, 'x', 'x', $7, $8)`, id, kind, kind == "source" || kind == "comment", author, map[bool]any{true: contact}[author == "user"], admin, state, at)
		s.exec("UPDATE conversations SET state = $2, waiting_since = $3 WHERE id = $1::text::bigint", id, state, map[bool]any{true: at}[author == "user" && state != "closed"])
	}
	return id
}

func (c *client) behind(number, query string) []string {
	c.site.t.Helper()
	r := c.want(200, "GET", reportsPath+"/conversations"+query+"&number="+number, "")
	out := []string{}
	for i := range r.at("conversations").([]any) {
		as[api.InboxItem](reply{c.site.t, r.at("conversations", i)})
		out = append(out, r.at("conversations", i, "id").(string))
	}
	slices.Sort(out)
	return out
}

func (c *client) file(query string) (string, [][]string) {
	c.site.t.Helper()
	req, _ := http.NewRequestWithContext(c.site.t.Context(), "GET", c.site.url+reportsPath+"/export"+query, nil)
	res, err := c.http.Do(req)
	if err != nil {
		c.site.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		c.site.t.Fatal(res.StatusCode, string(data), err)
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	lines := csv.NewReader(strings.NewReader(text))
	if strings.Contains(query, "language=de") {
		lines.Comma = ';'
	}
	all, err := lines.ReadAll()
	if err != nil {
		c.site.t.Fatal(err)
	}
	return text, all
}

// spaced puts a space between all values.
func spaced(values ...any) string { return strings.TrimSpace(fmt.Sprintln(values...)) }

// work says what a row of people or teams has.
func work(r reply, list string) string {
	out := []string{}
	for _, one := range r.at(list).([]any) {
		w := one.(map[string]any)
		out = append(out, fmt.Sprint(w["name"], ":", w["open"], w["snoozed"], w["waiting"], " ", w["replies"], w["answered"], w["closed"]))
	}
	return strings.Join(out, ", ")
}

func TestReport(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa Diaz"}`)
	desk := ada.team("=Desk", `"manual"`, "2")
	hours := []string{}
	for day := 1; day < 6; day++ {
		hours = append(hours, fmt.Sprintf(`{"day":%d,"from":540,"to":1020}`, day))
	}
	ada.promise("standard", `{"zone":"Europe/Berlin","hours":[`+strings.Join(hours, ",")+`],"holidays":[],"firstReply":null,"nextReply":null,"closing":null}`)

	// Two hours of the office until the reply. Closed after three, and again after one.
	twice := s.told(rosa, desk, "1", "23 16:00 customer source open", "23 16:10 ada note open", "24 10:00 ada comment open", "24 11:00 ada close closed",
		"24 11:05 ada note closed", "25 09:00 customer comment open", "25 10:00 mei close closed", "25 10:01 mei close closed")
	// Over a weekend on which clocks change: two hours of the office, and 65 in all.
	weekend := s.told(rosa, "", "2", "27 16:00 customer source open", "30 10:00 mei comment open")
	silent := s.told(rosa, "", "", "29 12:00 customer source open")
	shutOut := s.told(rosa, "", "1", "26 10:00 customer source open", "26 12:00 ada close closed")
	ours := s.told(rosa, "", "1", "26 10:00 ada source open", "26 13:00 ada close closed")
	// The week before. The reply has an older date than the question.
	early := s.told(rosa, desk, "", "16 09:00 customer source open", "16 08:00 ada comment open")
	// One minute too early and too late.
	s.told(rosa, "", "", "15 23:59 customer source open")
	late := s.told(rosa, "", "", "30 00:00 customer source open")
	s.exec("UPDATE conversations SET state = 'snoozed', snoozed_until = now() + interval '1 day' WHERE id = $1::text::bigint", late)

	r := as[api.Report](ada.want(200, "GET", reportsPath+week, ""))
	n := func(path ...any) string { return fmt.Sprint(r.at(path...)) }
	equal(t, "numbers", spaced(n("numbers", "fromCustomers"), n("numbers", "fromTeam"), n("numbers", "closed"), n("numbers", "reopened"), n("numbers", "noReply"), n("numbers", "closedNoReply")), "4 1 4 1 1 1")
	equal(t, "first reply", n("numbers", "firstReply"), fmt.Sprint(map[string]any{"count": 2, "median": 2 * 3600, "ninety": 2 * 3600, "medianAll": 149400, "ninetyAll": 65 * 3600}))
	equal(t, "closing", n("numbers", "closing"), fmt.Sprint(map[string]any{"count": 3, "median": 2 * 3600, "ninety": 3 * 3600, "medianAll": 2 * 3600, "ninetyAll": 19 * 3600}))
	equal(t, "earlier", spaced(n("earlier", "fromCustomers"), n("earlier", "closed"), n("earlier", "firstReply", "median"), n("earlier", "closing")), "1 0 0 <nil>")
	equal(t, "flags", spaced(r.at("officeHours"), r.at("all"), r.at("everyone")), "true true true")
	equal(t, "now", spaced(n("now", "open"), n("now", "snoozed"), n("now", "waiting")), "4 1 3")
	perDay := ""
	for i := range r.at("days").([]any) {
		perDay += " " + spaced(n("days", i, "fromCustomers"), n("days", i, "fromTeam"), n("days", i, "closed"))
	}
	equal(t, "days", perDay, " 1 0 0 0 0 1 0 0 1 1 1 2 1 0 0 0 0 0 1 0 0")
	equal(t, "people", work(r, "people"), "Ada Bello:0 0 0 2 2 3, Mei Tanaka:1 0 0 0 0 1")
	equal(t, "teams", work(r, "teams"), "=Desk:1 0 0 1 1 2, <nil>:3 1 3 1 1 2")

	// What is behind the numbers.
	for number, want := range map[string][]string{
		"new": {twice, weekend, silent, shutOut, ours}, "fromCustomers": {twice, weekend, silent, shutOut}, "fromTeam": {ours}, "closed": {twice, shutOut, ours},
		"reopened": {twice}, "noReply": {silent}, "closedNoReply": {shutOut}, "snoozed": {late},
	} {
		same(t, number, ada.behind(number, week), want...)
	}
	equal(t, "open", len(ada.behind("open", week)), 4)
	equal(t, "waiting", len(ada.behind("waiting", week)), 3)

	// One team, and none.
	r = as[api.Report](ada.want(200, "GET", reportsPath+week+"&team="+desk, ""))
	equal(t, "of a team", spaced(n("numbers", "fromCustomers"), n("numbers", "closed"), n("earlier", "fromCustomers")), "1 2 1")
	equal(t, "only the team", work(r, "teams"), "=Desk:1 0 0 1 1 2")
	same(t, "closed there", ada.behind("closed", week+"&team="+desk), twice)
	r = as[api.Report](ada.want(200, "GET", reportsPath+week+"&team=none", ""))
	equal(t, "without a team", spaced(n("numbers", "fromCustomers"), n("numbers", "closed")), "3 2")

	// Files.
	text, lines := ada.file(week + "&kind=days")
	equal(t, "lines", len(lines), 8)
	equal(t, "day", strings.Join(lines[1], ","), "2026-03-23,1,0,0,0,0,120,1080,,")
	equal(t, "closed", strings.Join(lines[2], ","), "2026-03-24,0,0,1,0,0,,,180,1140")
	equal(t, "reopened", lines[3][4], "1")
	text2, lines := ada.file(week + "&kind=each&language=de")
	equal(t, "conversations", len(lines), 6)
	equal(t, "one", strings.Join(lines[1], "|"), twice+"|2026-03-23 16:00|Kunde|'=Desk|Ada Bello|Geschlossen|120|1080|180|1140|||")
	for _, secret := range []string{"Rosa", "rosa@", rosa} {
		if strings.Contains(text+text2, secret) {
			t.Errorf("%s is in a file", secret)
		}
	}

	// A teammate with the standard role sees every conversation, and only their own row.
	r = as[api.Report](mei.want(200, "GET", reportsPath+week, ""))
	equal(t, "their row", work(r, "people"), "Mei Tanaka:1 0 0 0 0 1")
	equal(t, "same totals", spaced(n("numbers", "closed"), r.at("everyone")), "4 false")
	text, _ = mei.file(week + "&kind=each")
	if strings.Contains(text, "Ada") {
		t.Error("the file has another teammate")
	}

	// Someone who sees less gets numbers of that.
	s.role(ada, "own", "see_teammate_numbers")
	r = as[api.Report](mei.want(200, "GET", reportsPath+week, ""))
	equal(t, "what they see", spaced(n("numbers", "fromCustomers"), n("numbers", "fromTeam"), n("numbers", "closed"), n("earlier", "fromCustomers"), r.at("all")), "2 0 0 1 false")
	equal(t, "people of that", work(r, "people"), "Ada Bello:0 0 0 0 0 0, Mei Tanaka:1 0 0 0 0 0")
	same(t, "new ones", mei.behind("new", week), weekend, silent)
	same(t, "closed ones", mei.behind("closed", week))
	same(t, "in the team", mei.behind("new", "?from=2026-03-16&to=2026-03-16&timeZone=Europe/Berlin&team="+desk), early)
	_, lines = mei.file(week + "&kind=each")
	equal(t, "their file", len(lines), 3)
	s.role(ada, "none")
	for _, path := range []string{"", "/conversations", "/export"} {
		mei.want(403, "GET", reportsPath+path+week+"&number=new&kind=days", "")
	}
	ada.want(400, "POST", rolesPath, `{"name":"x","conversations":"none","permissions":["see_teammate_numbers"]}`)

	// Nothing at all, and questions that make no sense.
	r = as[api.Report](ada.want(200, "GET", reportsPath+"?from=2020-01-01&to=2020-01-02&timeZone=UTC", ""))
	equal(t, "nothing", spaced(n("numbers", "fromCustomers"), r.at("numbers", "firstReply"), r.at("numbers", "closing"), r.at("officeHours")), "0 <nil> <nil> false")
	for _, bad := range []string{"?from=2026-03-23", week + "&team=x", week + "&team=mine", week + "&x=1"} {
		ada.want(400, "GET", reportsPath+bad, "")
	}
	for _, bad := range []string{"/conversations" + week, "/conversations" + week + "&number=x", "/conversations" + week + "&number=new&cursor=x", "/export" + week, "/export" + week + "&kind=days&language=xx"} {
		ada.want(400, "GET", reportsPath+bad, "")
	}
}

func TestReportTargetsAndPages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	ada.promise("standard", times("60", "60", ""))
	today := time.Now().UTC().Format(time.DateOnly)
	query := "?from=" + time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly) + "&to=" + today + "&timeZone=UTC"
	met, missed, overdue, stopped := ada.begin(rosa, "a"), ada.begin(rosa, "b"), ada.begin(rosa, "c"), ada.begin(rosa, "d")
	ada.begin(rosa, "still in time")
	ada.talk(200, met, "reply", fromUs)
	s.pass(missed, 90)
	ada.talk(200, missed, "reply", fromUs)
	s.pass(overdue, 90)
	ada.talk(200, stopped, "parts", shut)
	r := as[api.Report](ada.want(200, "GET", reportsPath+query, ""))
	equal(t, "first reply", fmt.Sprint(r.at("numbers", "targets", "firstReply")), "map[met:1 missed:2]")
	equal(t, "no target", r.at("numbers", "targets", "closing"), nil)
	// Around the clock, there is one kind of time.
	equal(t, "office", r.at("officeHours"), false)

	// Answered under one team's hours, and closed under those of another.
	moved := s.told(rosa, "", "", "24 10:00 customer source open", "24 11:00 ada comment open", "24 12:00 ada close closed")
	for kind, hours := range map[string]string{"first_reply": `[]`, "closing": `[{"day":2,"from":690,"to":1020}]`} {
		s.exec(`INSERT INTO response_clocks (conversation_id, kind, source, name, schedule, started_at, used_ms, warned, ended_at, result)
			SELECT id, $2, 'x', 'x', jsonb_build_object('zone', 'Europe/Berlin', 'hours', $3::text::jsonb, 'holidays', '[]'::jsonb), created_at, 0, false, now(), 'met' FROM conversations WHERE id = $1::text::bigint`, moved, kind, hours)
	}
	r = as[api.Report](ada.want(200, "GET", reportsPath+week, ""))
	equal(t, "hours of each", spaced(r.at("numbers", "firstReply", "median"), r.at("numbers", "closing", "median")), "3600 1800")
	one := as[api.Conversation](ada.want(200, "GET", "/conversations/"+moved, ""))
	equal(t, "in statistics", spaced(one.at("statistics", "time_to_admin_reply"), one.at("statistics", "time_to_first_close")), "3600 1800")

	for range 50 {
		ada.begin(rosa, "x")
	}
	first := ada.want(200, "GET", reportsPath+"/conversations"+query+"&number=new", "")
	equal(t, "first part", len(first.at("conversations").([]any)), 50)
	rest := ada.want(200, "GET", first.at("next").(string), "")
	equal(t, "rest", len(rest.at("conversations").([]any)), 5)
	equal(t, "end", rest.at("next"), nil)
}

func TestStatistics(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	desk := ada.team("Desk", `"manual"`, "2")
	ada.promise("standard", `{"zone":"Europe/Berlin","hours":[{"day":1,"from":540,"to":1020},{"day":2,"from":540,"to":1020}],"holidays":[],"firstReply":null,"nextReply":null,"closing":null}`)
	id := s.told(rosa, "", "", "23 16:00 customer source open", "23 16:30 ada assignment open", "24 09:00 mei comment open", "24 10:00 customer comment open", "24 10:10 customer comment open",
		"24 13:00 ada comment open", "24 14:00 ada close closed", "24 15:00 customer comment open", "24 16:00 mei close closed")
	s.exec("UPDATE conversation_parts SET assigned_team = $2::text::bigint WHERE conversation_id = $1::text::bigint AND kind = 'assignment'", id, desk)
	at := func(day, clock string) string {
		berlin, _ := time.LoadLocation("Europe/Berlin")
		found, err := time.ParseInLocation("2006-01-02 15:04", "2026-03-"+day+" "+clock, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%d", found.Unix())
	}
	r := as[api.Conversation](ada.want(200, "GET", "/conversations/"+id, ""))
	number := func(field string) string {
		if v, ok := r.at("statistics", field).(float64); ok {
			return fmt.Sprintf("%.0f", v)
		}
		return fmt.Sprint(r.at("statistics", field))
	}
	for field, want := range map[string]string{
		"time_to_assignment": "1800", "time_to_admin_reply": "3600", "time_to_first_close": "21600", "time_to_last_close": "28800",
		"median_time_to_reply":   "7200", // of one and three hours
		"first_contact_reply_at": at("23", "16:00"), "first_assignment_at": at("23", "16:30"), "first_admin_reply_at": at("24", "09:00"), "first_close_at": at("24", "14:00"),
		"last_assignment_at": at("23", "16:30"), "last_assignment_admin_reply_at": at("24", "09:00"), "last_contact_reply_at": at("24", "15:00"), "last_admin_reply_at": at("24", "13:00"),
		"last_close_at": at("24", "16:00"), "last_closed_by_id": "2", "count_reopens": "1", "count_assignments": "1", "count_conversation_parts": "8",
		"handling_time": "84600", "adjusted_handling_time": "<nil>", "type": "conversation_statistics",
	} {
		equal(t, field, number(field), want)
	}
	equal(t, "team", fmt.Sprint(r.at("statistics", "assigned_team_first_response_time")), fmt.Sprint([]any{map[string]any{"team_id": 1, "team_name": "Desk", "response_time": 59400}}))
	equal(t, "team in office hours", r.at("statistics", "assigned_team_first_response_time_in_office_hours", 0, "response_time"), float64(1800))

	// Begun by the team, and nobody answered: nothing is known about times.
	quiet := s.told(rosa, "", "", "23 10:00 ada source open")
	r = as[api.Conversation](ada.want(200, "GET", "/conversations/"+quiet, ""))
	for _, field := range []string{"time_to_admin_reply", "first_contact_reply_at", "first_admin_reply_at", "median_time_to_reply", "last_close_at"} {
		equal(t, field, number(field), "<nil>")
	}
	equal(t, "said", number("last_admin_reply_at"), at("23", "10:00"))
}
