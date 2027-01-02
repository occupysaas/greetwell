package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/retention"
)

func privateWork(t *testing.T) (*emailChat, string) {
	t.Helper()
	return addPrivateWork(t, repairChat(t))
}

func addPrivateWork(t *testing.T, c *emailChat) (*emailChat, string) {
	t.Helper()
	c.ada.want(201, "POST", typePath, `{"name":"Investigation","category":"Back-office"}`)
	r := as[api.Ticket](c.ada.want(200, "POST", "/tickets", fmt.Sprintf(`{"ticket_type_id":"2","contacts":[{"id":%q}],"conversation_to_link_id":%q,"ticket_attributes":{"_default_title_":"Hiddenwork"}}`, c.lead, c.id)))
	equal(t, "shared", r.at("is_shared"), false)
	equal(t, "channel", r.at("channel"), nil)
	return c, r.at("id").(string)
}

const privateNote = `{"type":"admin","admin_id":"1","message_type":"note","body":"Hiddennote","attachment_files":[{"name":"hidden.txt","content_type":"text/plain","data":"eA=="}]}`

func TestInternalStaysInternal(t *testing.T) {
	c := repairChat(t)
	c.exec("UPDATE contacts SET external_id='42' WHERE id=$1", c.lead)
	token := c.widgetToken(`"user_id":"42","email":"stranger@example.com"`)
	c.visit(200, "POST", token, "")
	v := c.chatter(token)
	snapshot := func() string {
		var result string
		for _, path := range []string{unreadPath, chatsPath, chatsPath + "/" + c.id} {
			w := v.ask("GET", path, "")
			equal(t, path, w.Code, 200)
			result += w.Body.String()
		}
		return result
	}
	before := snapshot()
	ctx := t.Context()
	conn, err := c.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "LISTEN greetwell"); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "UNLISTEN greetwell")
	_, id := addPrivateWork(t, c)
	a := c.ada
	path := "/tickets/" + id
	as[api.TicketReply](a.want(200, "POST", path+"/reply", privateNote))
	a.want(200, "PUT", path, `{"ticket_state_id":"2"}`)
	a.assign(id, "admin", "2")
	a.mention(201, id, "@Mei Tanaka look", "2")
	c.check("count(distinct kind)=2 FROM notifications WHERE conversation_id=$1 AND person=2 AND kind IN ('assignment','mention')", id)
	equal(t, "widget", snapshot(), before)
	same(t, "desk links", a.want(200, "GET", inboxPath+"/"+c.id, "").ids("links"), id)
	for _, list := range []reply{a.want(200, "GET", "/conversations", ""), a.want(200, "POST", "/conversations/search", `{"query":{"field":"open","operator":"=","value":true}}`)} {
		equal(t, "no linked objects", list.at("conversations", 0, "linked_objects", "total_count"), 0.0)
		equal(t, "no link data", len(list.at("conversations", 0, "linked_objects", "data").([]any)), 0)
	}
	v.chat(404, chatsPath+"/"+id, "")
	var file string
	if err = c.db.QueryRow(ctx, "SELECT id FROM conversation_files").Scan(&file); err != nil {
		t.Fatal(err)
	}
	v.chat(404, filePath+file, "")
	// The marker bounds the stream without waiting for a timeout.
	c.exec("NOTIFY greetwell,'done'")
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n.Payload == "done" {
			break
		}
		if strings.HasPrefix(n.Payload, "visitor") {
			t.Fatal("visitor stream changed")
		}
	}
	c.exec("UPDATE conversations SET created_at='2026-03-24'")
	same(t, "report", a.behind("new", week), c.id)
	for _, body := range []string{`{"type":"admin","admin_id":"1","message_type":"comment","body":"oops"}`, `{"type":"admin","admin_id":"1","message_type":"quick_reply","reply_options":[{"text":"Yes","uuid":"a"}]}`, `{"type":"user","message_type":"comment","body":"oops","intercom_user_id":"` + c.lead + `"}`} {
		a.want(400, "POST", path+"/reply", body)
		a.talk(400, id, "reply", body)
	}
	a.want(400, "PUT", path, `{"is_shared":true}`)
	a.want(400, "POST", "/tickets", `{"ticket_type_id":"2","channel":"email","contacts":[{"id":"`+c.lead+`"}]}`)
	a.talk(400, id, "customers", `{"admin_id":"1","customer":{"intercom_user_id":"`+c.lead+`"}}`)
	a.want(400, "POST", own+"/inbox/"+id+"/replies", `{"text":"oops","goes":null}`)
	same(t, "list", a.want(200, "GET", "/conversations", "").ids("conversations"), c.id)
	same(t, "search", a.want(200, "POST", "/conversations/search", `{"query":{"field":"open","operator":"=","value":true}}`).ids("conversations"), c.id)
	equal(t, "links", a.want(200, "GET", "/conversations/"+c.id, "").at("linked_objects", "total_count"), 0.0)
	equal(t, "last", a.talk(200, "last", "reply", `{"message_type":"comment","type":"user","intercom_user_id":"`+c.lead+`","body":"Back"}`).at("id"), c.id)
	c.check("internal AND NOT from_widget AND waiting_since IS NULL AND due_at IS NULL FROM conversations WHERE id=$1", id)
	for _, table := range []string{"customer_parts", "email_outbox", "response_clocks"} {
		c.check("count(*)=0 FROM "+table+" WHERE conversation_id=$1", id)
	}
	var secret []byte
	if err = c.db.QueryRow(ctx, "SELECT reply_secret FROM mailboxes").Scan(&secret); err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	c.check("email='stranger@example.com' FROM contacts WHERE id=$1", c.lead)
	c.exec("INSERT INTO email_messages(mailbox_id,conversation_id,part_id,direction,message_id) SELECT $1,conversation_id,id,'outbound','old@example.com' FROM conversation_parts WHERE conversation_id=$2 AND kind='source'", c.box, n)
	for _, to := range []string{mailbox.FormatReplyAddress(n, c.box, secret, "example.com"), "support@example.com\r\nIn-Reply-To: <old@example.com>"} {
		got, err := c.ingest(to)
		if err != nil || got.Status != "created" || got.ConversationID == id {
			t.Fatalf("mail %+v %v", got, err)
		}
	}
	c.check("count(*)=2 FROM email_messages WHERE direction='inbound'")
}

func TestTicketLinks(t *testing.T) {
	c, id := privateWork(t)
	a := c.ada
	link := own + "/inbox/" + c.id + "/links/" + id
	hidden := a.begin(c.lead, "Hidden")
	a.assign(hidden, "admin", "1")
	a.want(400, "PUT", own+"/inbox/"+c.id+"/links/"+hidden, "")
	a.want(204, "PUT", own+"/inbox/"+id+"/links/"+hidden, "")
	c.role(a, "own", "write_conversations")
	mei := c.signIn("mei@example.com")
	mei.want(404, "DELETE", own+"/inbox/"+id+"/links/"+hidden, "")
	mei.want(404, "POST", "/tickets", `{"ticket_type_id":"2","contacts":[{"id":"`+c.lead+`"}],"conversation_to_link_id":"`+hidden+`"}`)
	a.want(204, "DELETE", link, "")
	a.want(204, "PUT", link, "")
	a.want(400, "PUT", own+"/inbox/"+id+"/links/"+id, "")
	visible := as[api.Ticket](mei.want(200, "GET", "/tickets/"+id, ""))
	equal(t, "links", visible.at("linked_objects", "total_count"), 1.0)
	equal(t, "link data", len(visible.at("linked_objects", "data").([]any)), 1)
	equal(t, "visible", visible.at("linked_objects", "data", 0, "id"), c.id)
	mei.want(404, "PUT", inboxPath+"/"+hidden+"/links/"+id, "")
	mei.want(404, "POST", own+"/tickets", `{"type":"2","fields":{"_default_title_":"Check"},"contact":"`+c.lead+`","link":"`+hidden+`"}`)
	cross := strings.Replace(privateNote, "{", `{"cross_post":true,`, 1)
	mei.want(200, "POST", "/tickets/"+id+"/reply", strings.Replace(cross, `"admin_id":"1"`, `"admin_id":"2"`, 1))
	same(t, "visible", as[api.DeskTicket](mei.want(200, "GET", inboxPath+"/"+id+"/ticket", "")).ids("links"), c.id)
	c.check("count(*)=0 FROM conversation_parts WHERE conversation_id=$1 AND kind='note'", hidden)
	c.convertRepair()
	a.want(400, "POST", "/tickets/"+c.id+"/reply", cross)
	a.want(201, "POST", typePath, `{"name":"Outage","category":"Tracker"}`)
	tracker := a.want(200, "POST", own+"/tickets", `{"type":"3","contact":"`+c.lead+`","fields":{"_default_title_":"Outage"}}`).at("id").(string)
	a.want(400, "POST", "/tickets/"+tracker+"/reply", cross)
	a.want(400, "PUT", inboxPath+"/"+tracker+"/links/"+id, "")
	equal(t, "reverse", a.want(200, "GET", "/tickets/"+c.id, "").at("linked_objects", "data", 0, "id"), id)
	c.check("count(*)=2 AND bool_and(NOT public) FROM conversation_parts WHERE kind='note'")
	c.check("count(*)=1 AND bool_and(p.conversation_id=$1) FROM conversation_files f JOIN conversation_parts p ON p.id=f.part_id", id)
	c.check("count(*)=1 FROM conversation_parts WHERE conversation_id=$1 AND kind='note' AND body_text='Hiddennote' AND NOT public", c.id)
	a.want(200, "PUT", "/tickets/"+id, `{"ticket_state_id":"4"}`)
	c.check("state='open' FROM conversations WHERE id=$1", c.id)
	c.exec(`WITH added AS (INSERT INTO conversations(delivered_as,state) SELECT 'customer_initiated','open' FROM generate_series(1,998) RETURNING id)
 INSERT INTO ticket_links(ticket,conversation) SELECT $1,id FROM added`, id)
	a.want(204, "PUT", link, "")
	a.want(400, "PUT", inboxPath+"/"+id+"/links/"+a.begin(c.lead, "More"), "")
}

func TestTicketAccessInternal(t *testing.T) {
	c, id := privateWork(t)
	a := c.ada
	path := "/tickets/" + id
	a.want(200, "POST", "/tags", `{"name":"Follow"}`)
	as[api.Tag](a.want(200, "POST", path+"/tags", `{"id":"1","admin_id":"1"}`))
	as[api.Tag](a.want(200, "DELETE", path+"/tags/1", ""))
	for key, code := range map[string]string{id: "tag_not_found", c.id: "ticket_not_found"} {
		equal(t, "attach", a.want(404, "POST", "/tickets/"+key+"/tags", `{"admin_id":"1","id":"99"}`).at("errors", 0, "code"), code)
		equal(t, "code", a.want(404, "DELETE", "/tickets/"+key+"/tags/99", "").at("errors", 0, "code"), code)
	}
	a.assign(id, "admin", "1")
	c.role(a, "own", "write_conversations", "delete_conversations")
	mei := c.signIn("mei@example.com")
	mei.want(404, "GET", path, "")
	mei.want(404, "DELETE", path, "")
	mei.want(404, "PUT", own+"/inbox/"+c.id+"/links/"+id, "")
	token := c.withToken("mei@example.com", mei.want(201, "POST", tokensPath, `{"name":"Read"}`).at("token").(string))
	desk := inboxPath + "/" + id + "/ticket"
	search := `{"query":{"field":"category","operator":"=","value":"task"}}`
	for _, scope := range []string{"own", "all", "none"} {
		if scope != "own" {
			c.role(a, scope)
		}
		for _, u := range []*client{mei, token} {
			status := 403
			if scope == "own" {
				status = 404
			}
			for _, op := range [][3]string{
				{"POST", path + "/reply", strings.Replace(privateNote, `"admin_id":"1"`, `"admin_id":"2"`, 1)},
				{"POST", path + "/tags", `{"admin_id":"2","id":"1"}`},
				{"DELETE", path + "/tags/1", ""},
				{"DELETE", path, ""},
				{"PUT", desk, "{}"},
				{"POST", desk, `{"type":"1","fields":{}}`},
				{"PUT", inboxPath + "/" + id + "/links/" + c.id, ""},
				{"DELETE", inboxPath + "/" + id + "/links/" + c.id, ""},
			} {
				u.want(status, op[0], op[1], op[2])
			}
			if scope == "own" {
				u.want(404, "POST", own+"/tickets", `{"type":"2","fields":{"_default_title_":"Private"},"contact":"`+c.lead+`","link":"`+id+`"}`)
				u.want(404, "POST", "/tickets", `{"ticket_type_id":"2","contacts":[{"id":"`+c.lead+`"}],"conversation_to_link_id":"`+id+`"}`)
			}
			if scope != "own" {
				u.want(403, "POST", own+"/tickets", "{}")
				u.want(403, "POST", "/tickets", "{}")
			}
			if scope == "none" {
				for _, url := range []string{inboxPath + "?ticket=internal", own + "/conversation-search?q=Hiddenwork", viewsPath} {
					u.want(403, "GET", url, "")
				}
				u.want(403, "POST", "/tickets/search", search)
				u.want(403, "GET", desk, "")
				continue
			}
			if scope == "all" {
				status = 200
			}
			u.want(status, "GET", desk, "")
			for _, url := range []string{inboxPath + "?ticket=internal", own + "/conversation-search?q=Hiddenwork&ticket=internal"} {
				equal(t, url, len(u.want(200, "GET", url, "").ids("conversations")), map[string]int{"own": 0, "all": 1}[scope])
			}
			equal(t, "search access", u.want(200, "POST", "/tickets/search", search).at("total_count"), map[string]float64{"own": 0, "all": 1}[scope])
		}
	}
	as[api.TicketDeleted](a.want(200, "DELETE", path, ""))
}

func TestTicketSearch(t *testing.T) {
	c, id := privateWork(t)
	a := c.ada
	team := a.team("Repairers", `"manual"`, "1")
	a.assign(id, "team", team)
	a.assign(id, "admin", "1")
	for _, field := range []string{"integer", "decimal", "boolean", "datetime", "string"} {
		a.want(200, "POST", "/ticket_types/2/attributes", fmt.Sprintf(`{"name":%q,"description":"","data_type":%q}`, field, field))
	}
	current := a.want(200, "PUT", "/tickets/"+id, `{"ticket_attributes":{"_default_description_":"Detailword","integer":7,"decimal":2.5,"boolean":true,"datetime":1234,"string":"Wheelword"}}`)
	test := func(field, value, operators string) {
		t.Helper()
		for _, op := range strings.Fields(operators) {
			val := value
			if op == "IN" || op == "NIN" {
				val = "[" + value + "]"
			}
			r := as[api.TicketList](a.want(200, "POST", "/tickets/search", fmt.Sprintf(`{"query":{"field":%q,"operator":%q,"value":%s}}`, field, op, val)))
			want := 1.0
			switch op {
			case "!=", "NIN", "!~", "<", ">":
				want = 0
			}
			equal(t, field+" "+op, r.at("total_count"), want)
		}
	}
	const all = "= != IN NIN"
	for field, value := range map[string]string{"category": "task", "title": "Hiddenwork", "description": "Detailword", "id": id, "ticket_attribute.3": "Hiddenwork", "ticket_attribute.9": "Wheelword", "contact_ids": c.lead, "teammate_ids": "1", "ticket_type_id": "2", "state": "submitted", "admin_assignee_id": "1", "team_assignee_id": team} {
		test(field, strconv.Quote(value), all+" ~ !~ ^ $")
	}
	for _, field := range []string{"created_at", "updated_at"} {
		test(field, fmt.Sprintf("%.0f", current.at(field)), all+" < > <= >=")
	}
	test("open", "true", all)
	same(t, "empty IN", a.want(200, "POST", "/tickets/search", `{"query":{"field":"ticket_attribute.3","operator":"IN","value":[]}}`).ids("tickets"))
	same(t, "combined", a.want(200, "POST", "/tickets/search", `{"query":{"operator":"AND","value":[{"field":"ticket_attribute.5","operator":">","value":6},{"field":"category","operator":"=","value":"task"}]}}`).ids("tickets"), id)
	same(t, "any ticket", a.inbox("ticket=any"), id)
	test("ticket_attribute.5", "7", all+" < > <= >=")
	test("ticket_attribute.6", "2.5", all+" < > <= >=")
	test("ticket_attribute.7", "true", all)
	test("ticket_attribute.8", "1234", all+" < > <= >=")
	a.want(400, "POST", "/tickets/search", `{"query":{"field":"ticket_attribute.3 OR true","operator":"=","value":"x"}}`)
	a.want(400, "POST", "/tickets/search", `{"query":{"field":"title","operator":">","value":1}}`)
	same(t, "type and state", a.inbox("ticket=internal&ticketType=2&ticketState=1"), id)
	same(t, "customers", a.inbox("ticket=customer"))
	body := `{"name":"Follow","state":"open","assignee":"any","team":"any","sort":"newest","ticket":"internal","ticketType":"2","ticketState":"1"}`
	saved := a.want(201, "POST", viewsPath, body)
	equal(t, "saved", saved.at("open"), 1.0)
	equal(t, "view", a.want(200, "GET", viewsPath, "").at("saved", 0, "ticketType"), "2")
	equal(t, "changed", a.want(200, "PUT", viewsPath+"/"+saved.at("id").(string), strings.Replace(body, "internal", "customer", 1)).at("open"), 0.0)
	for _, word := range []string{"Wheelword", "Detailword", current.at("ticket_id").(string)} {
		same(t, "word", a.want(200, "GET", own+"/conversation-search?q="+word, "").ids("conversations"), id)
	}
	q := own + "/conversation-search?q=Hiddenwork&ticket=internal&ticketType=2&ticketState=1"
	equal(t, "title", a.want(200, "GET", q, "").at("conversations", 0, "ticket", "title"), "Hiddenwork")
	company := a.company("bikes")
	edited := as[api.DeskTicket](a.want(200, "PUT", own+"/inbox/"+id+"/ticket", `{"state":"2","company":"`+company+`","fields":{"_default_title_":"Replaced"}}`))
	equal(t, "company", edited.at("company"), company)
	equal(t, "state", edited.at("state"), "2")
	equal(t, "removed", a.want(200, "PUT", inboxPath+"/"+id+"/ticket", `{"company":null}`).at("company"), nil)
	same(t, "replaced title", a.want(200, "GET", own+"/conversation-search?q=Hiddenwork", "").ids("conversations"))
	a.want(400, "PUT", own+"/inbox/"+id+"/ticket", `{"fields":{"_default_title_":null}}`)
	equal(t, "gone", len(a.want(200, "GET", q, "").ids("conversations")), 0)
	a.want(200, "PUT", "/tickets/"+id, `{"snoozed_until":4102444800,"ticket_attributes":{"_default_description_":"Otherword","string":null}}`)
	test("snoozed_until", "4102444800", all+" < > <= >=")
	same(t, "cleared text", a.want(200, "GET", own+"/conversation-search?q=Wheelword", "").ids("conversations"))
	same(t, "old text", a.want(200, "GET", own+"/conversation-search?q=Detailword", "").ids("conversations"))
	a.want(400, "POST", inboxPath+"/"+c.id+"/ticket", `{"type":"1","fields":{}}`)
	as[api.DeskTicket](a.want(200, "POST", inboxPath+"/"+c.id+"/ticket", `{"type":"1","fields":{"_default_title_":"Repair"}}`))
	a.want(201, "POST", typePath, `{"name":"Incident","category":"Tracker"}`)
	tracker := a.want(200, "POST", "/tickets", `{"ticket_type_id":"3","contacts":[{"id":"`+c.lead+`"}]}`).at("id").(string)
	for category, want := range map[string]string{"request": c.id, "task": id, "tracker": tracker} {
		same(t, category, a.want(200, "POST", "/tickets/search", `{"query":{"field":"category","operator":"=","value":"`+category+`"}}`).ids("tickets"), want)
	}
	after := ""
	for _, want := range []string{tracker, id, c.id} {
		r := as[api.TicketList](a.want(200, "POST", "/tickets/search", `{"query":{"field":"id","operator":"!=","value":null},"pagination":{"per_page":1,"starting_after":"`+after+`"}}`))
		same(t, "page", r.ids("tickets"), want)
		equal(t, "total", r.at("total_count"), 3.0)
		if want != c.id {
			after = r.at("pages", "next", "starting_after").(string)
		}
	}
}

func TestTicketRedaction(t *testing.T) {
	c, id := privateWork(t)
	a := c.ada
	path := inboxPath + "/" + id + "/ticket"
	r := a.want(200, "PUT", path, `{"fields":{"_default_title_":"Newword"}}`)
	equal(t, "from", r.at("changes", 2, "field", "from"), "Hiddenwork")
	equal(t, "to", r.at("changes", 2, "field", "to"), "Newword")
	for _, i := range []int{1, 2} {
		part := r.at("changes", i, "part").(string)
		a.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, part))
	}
	c.check("bool_and(ticket_value IS NULL AND ticket_value_before IS NULL AND redacted) FROM conversation_parts WHERE kind='ticket_field'")
	equal(t, "history", len(a.want(200, "GET", path, "").at("changes").([]any)), 1)
	same(t, "old text", a.want(200, "GET", own+"/conversation-search?q=Hiddenwork", "").ids("conversations"))
	if strings.Contains(everything(a.export(c.lead, "notes=true")), "Hiddenwork") {
		t.Fatal("redacted field in export")
	}
}

func TestTicketCustomerReply(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	c.ticketState(4)
	r := as[api.TicketReply](c.ada.want(200, "POST", "/tickets/"+c.id+"/reply", `{"type":"user","message_type":"comment","intercom_user_id":"`+c.lead+`","body":"More"}`))
	equal(t, "reply", r.at("part_type"), "comment")
	equal(t, "reply", r.at("body"), "<p>More</p>")
	as[api.TicketReply](c.ada.want(200, "POST", "/tickets/"+c.id+"/reply", `{"type":"admin","admin_id":"1","message_type":"comment","body":"Silent","skip_notifications":true}`))
	c.check("NOT may_email FROM conversation_parts WHERE body_text='Silent'")
}

func TestTicketExportDialog(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	path := own + "/contacts/" + c.lead
	equal(t, "ordinary", a.want(200, "GET", path, "").at("privateTickets"), false)
	company := a.company("shop")
	a.want(200, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"`+c.lead+`"}],"company_id":"`+company+`"}`)
	equal(t, "private company", a.want(200, "GET", path, "").at("privateTickets"), true)
}

func TestTicketExport(t *testing.T) {
	c, id := privateWork(t)
	c.convertRepair()
	c.ada.want(200, "POST", "/tickets/"+id+"/reply", privateNote)
	equal(t, "more", c.ada.want(200, "GET", own+"/contacts/"+c.lead, "").at("privateTickets"), true)
	public := everything(c.ada.export(c.lead, ""))
	if strings.Contains(public, "Hidden") || strings.Contains(public, "Private repair") || !strings.Contains(public, "Repair") || !strings.Contains(public, "submitted") || !strings.Contains(public, `"privateNotesLeftOut": 0`) {
		t.Fatal(public)
	}
	files := c.ada.export(c.lead, "notes=true")
	for name, content := range files {
		if !strings.HasPrefix(name, "private/") && (strings.Contains(content, "Hidden") || strings.Contains(content, "Private repair") || strings.Contains(content, "Investigation")) {
			t.Fatal(name)
		}
	}
	all := everything(files)
	for _, word := range []string{"Hiddenwork", "Hiddennote", "Private repair"} {
		if !strings.Contains(all, word) {
			t.Error(word)
		}
	}
}

func TestTicketForgotten(t *testing.T) {
	c, id := privateWork(t)
	a := c.ada
	a.want(201, "POST", typePath, `{"name":"Incident","category":"Tracker"}`)
	tracker := a.want(200, "POST", "/tickets", `{"ticket_type_id":"3","contacts":[{"id":"`+c.lead+`"}]}`).at("id").(string)
	other := a.contact(`{"email":"other@example.com"}`)
	chat := a.begin(other, "Somebody else")
	kept := a.want(200, "POST", own+"/tickets", `{"type":"2","contact":"`+c.lead+`","fields":{"_default_title_":"Keep"},"link":"`+chat+`"}`).at("id").(string)
	user := a.contact(`{"email":"new@example.com"}`)
	a.want(200, "POST", "/contacts/merge", `{"from":"`+c.lead+`","into":"`+user+`"}`)
	equal(t, "merged", a.want(200, "GET", "/tickets/"+kept, "").at("contacts", "contacts", 0, "id"), user)
	equal(t, "stays", a.want(200, "GET", own+"/contacts/"+user+"/deletion", "").at("keptTickets"), 2.0)
	a.want(200, "DELETE", "/contacts/"+user, "")
	for _, saved := range []string{kept, tracker} {
		equal(t, "nobody", len(a.want(200, "GET", "/tickets/"+saved, "").at("contacts", "contacts").([]any)), 0)
		a.want(200, "GET", "/conversations/"+saved, "")
		a.want(200, "GET", inboxPath+"/"+saved, "")
		a.want(200, "GET", inboxPath+"/"+saved+"/ticket", "")
	}
	same(t, "kept in inbox", a.inbox("ticket=internal"), kept, tracker)
	same(t, "kept in search", as[api.TicketList](a.want(200, "POST", "/tickets/search", `{"query":{"field":"contact_ids","operator":"=","value":null}}`)).ids("tickets"), kept, tracker)
	a.want(404, "GET", "/tickets/"+id, "")
	a.want(200, "GET", "/tickets/"+tracker, "")
	a.want(200, "GET", own+"/inbox/"+tracker+"/ticket", "")
}

func TestTicketRetention(t *testing.T) {
	c, id := privateWork(t)
	c.ada.talk(200, id, "parts", `{"message_type":"close","admin_id":1}`)
	c.exec("UPDATE tickets SET changed_at=now()-interval '90 days'")
	c.ada.want(200, "PUT", "/tickets/"+id, `{"ticket_state_id":"4"}`)
	c.exec("UPDATE conversations SET active_at=now()-interval '90 days'")
	c.convertRepair()
	c.ada.talk(200, c.id, "parts", `{"message_type":"close","admin_id":1}`)
	c.exec("UPDATE tickets SET changed_at=now()-interval '90 days' WHERE conversation_id=$1", c.id)
	c.changeTicket(`{"ticket_attributes":{"_default_title_":"Yesterday"}}`)
	c.check("changed_at>now()-interval '30 days' FROM tickets WHERE conversation_id=$1", c.id)
	c.exec("UPDATE tickets SET changed_at=now()-interval '1 day' WHERE conversation_id=$1", c.id)
	c.ada.want(200, "PUT", retentionPath, `{"days":30}`)
	c.exec("UPDATE retention SET changed_at=now()-interval '2 days'")
	if err := retention.Clean(t.Context(), c.db); err != nil {
		t.Fatal(err)
	}
	c.check("count(*)=2 FROM tickets")
	equal(t, "recent", c.ada.want(200, "GET", retentionPath+"/preview?days=30", "").at("conversations"), 0.0)
}

func TestTicketDeletionPreview(t *testing.T) {
	c, internal := privateWork(t)
	a := c.ada
	c.convertRepair()
	ordinary := a.begin(c.lead, "Other chat")
	c.role(a, "own", "see_contacts", "write_contacts", "delete_contacts")
	mei := c.signIn("mei@example.com")
	for _, id := range []string{c.id, ordinary, internal} {
		a.assign(id, "admin", "1")
		mei.want(404, "GET", "/conversations/"+id, "")
	}
	path := own + "/contacts/" + c.lead + "/deletion"
	equal(t, "hidden customer work", mei.want(200, "GET", path, "").at("conversations"), 2.0)
	equal(t, "including internal", a.want(200, "GET", path, "").at("conversations"), 3.0)
}

func TestTicketExportState(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	a.want(201, "POST", statePath, `{"category":"resolved","name":"Fixed","customerName":"Ready for pickup"}`)
	a.want(200, "PUT", typePath+"/1", `{"states":["1","2","3","4","5"]}`)
	c.convertRepair()
	for i, tc := range []struct{ category, label string }{
		{"submitted", "Eingereicht"},
		{"in_progress", "In Bearbeitung"},
		{"waiting_on_customer", "Wir warten auf Ihre Antwort"},
		{"resolved", "Gelöst"},
		{"resolved", "Ready for pickup"},
	} {
		if i > 0 {
			c.ticketState(i + 1)
		}
		files := a.export(c.lead, "language=de")
		if !strings.Contains(files["conversations.html"], "<bdi>"+tc.label+"</bdi>") {
			t.Errorf("missing %q in German page", tc.label)
		}
		var conversations []struct {
			Ticket struct {
				Type  string
				State map[string]any
			}
		}
		if err := json.Unmarshal([]byte(files["conversations.json"]), &conversations); err != nil {
			t.Fatal(err)
		}
		ticket := conversations[0].Ticket
		equal(t, "type", ticket.Type, "Repair")
		equal(t, "category", ticket.State["category"], tc.category)
		var name any
		if i == 4 {
			name = tc.label
		}
		got, ok := ticket.State["name"]
		equal(t, "name present", ok, true)
		equal(t, "customer name", got, name)
	}
}

func TestTicketRequiredFields(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	a.want(200, "POST", "/ticket_types/1/attributes", `{"name":"Size","description":"","data_type":"string","required_to_create":true}`)
	path := inboxPath + "/" + c.id + "/ticket"
	check := func(method, url, body string) {
		t.Helper()
		r := a.want(400, method, url, body)
		fields, _ := r.at("error", "fields").(map[string]any)
		if len(fields) != 2 || fields["1"] == nil || fields["3"] == nil {
			t.Errorf("%s %s missing field errors %v", method, url, r.body)
		}
	}
	check("POST", own+"/tickets", `{"type":"1","contact":"`+c.lead+`","fields":{}}`)
	check("POST", path, `{"type":"1","fields":{}}`)
	a.want(200, "POST", path, `{"type":"1","fields":{"_default_title_":"Repair","Size":"Small"}}`)
	check("PUT", path, `{"fields":{"_default_title_":null,"Size":""}}`)
	equal(t, "unchanged", a.want(200, "GET", path, "").at("fields", "Size"), "Small")
}

func TestConversationInboxLinks(t *testing.T) {
	c, hidden := privateWork(t)
	a := c.ada
	a.assign(hidden, "admin", "1")
	c.role(a, "own", "write_conversations")
	member := c.signIn("mei@example.com")
	path := inboxPath + "/" + c.id
	equal(t, "ordinary", a.want(200, "GET", path, "").at("ticket"), nil)
	same(t, "visible", as[api.InboxItem](a.want(200, "GET", path, "")).ids("links"), hidden)
	before := member.want(200, "GET", path, "")
	equal(t, "hidden", before.at("links"), nil)
	a.want(204, "DELETE", path+"/links/"+hidden, "")
	equal(t, "no trace", member.want(200, "GET", path, "").at("links"), before.at("links"))
}

func TestTicketRetentionLink(t *testing.T) {
	c, id := privateWork(t)
	other := c.ada.begin(c.lead, "Another")
	c.ada.talk(200, id, "parts", `{"message_type":"close","admin_id":1}`)
	c.exec(`UPDATE tickets SET changed_at=now()-interval '90 days';
 UPDATE conversations SET active_at=now()-interval '90 days';
 UPDATE retention SET days=30,changed_at=now()-interval '2 days';
 ALTER TABLE tickets RENAME TO stored_tickets;
 CREATE FUNCTION pause_scan() RETURNS boolean LANGUAGE plpgsql AS $$
 BEGIN PERFORM pg_advisory_xact_lock(42); RETURN true; END $$;
 CREATE VIEW tickets AS SELECT * FROM stored_tickets WHERE pause_scan()`)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := c.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(42)"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- retention.Clean(ctx, c.db) }()
	// Let retention take its snapshot before committing the link.
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
	}
	if _, err = tx.Exec(ctx, "INSERT INTO ticket_links VALUES($1,$2)", id, other); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "UPDATE stored_tickets SET changed_at=now() WHERE conversation_id=$1", id); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	c.check("count(*)=2 FROM ticket_links")
}

func TestTicketRestoreSet(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		c, id := privateWork(t)
		a := c.ada
		b := a.contact(`{"email":"other@example.com"}`)
		third := a.contact(`{"email":"third@example.com"}`)
		c.exec("INSERT INTO ticket_links VALUES($1,$2)", id, a.begin(b, "Other"))
		kept := a.want(200, "POST", "/tickets", `{"ticket_type_id":"2","contacts":[{"id":"`+c.lead+`"}],"conversation_to_link_id":"`+a.begin(third, "Stays")+`"}`).at("id").(string)
		ids := []string{c.lead, b}
		if reverse {
			ids[0], ids[1] = ids[1], ids[0]
		}
		if _, _, err := contacts.DeleteAll(t.Context(), c.db, strings.NewReader(strings.Join(ids, "\n"))); err != nil {
			t.Fatal(err)
		}
		a.want(404, "GET", "/tickets/"+id, "")
		a.want(200, "GET", "/tickets/"+kept, "")
	}
}

func TestTicketCompanyLock(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	ctx := t.Context()
	tx, err := c.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "UPDATE tickets SET company_id=NULL; SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(ctx, "SELECT FROM conversations FOR NO KEY UPDATE NOWAIT"); err != nil {
		t.Fatal(err)
	}
}

func TestTicketAddressLock(t *testing.T) {
	c := repairChat(t)
	c.exec(`CREATE FUNCTION require_address_lock() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF NOT EXISTS (SELECT FROM pg_locks WHERE pid=pg_backend_pid() AND locktype='advisory'
 AND classid=hashtext('mailbox_contact')::oid AND objid=hashtext('new@example.com')::oid)
 THEN RAISE EXCEPTION 'missing address lock'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER check_address BEFORE INSERT ON contacts FOR EACH ROW EXECUTE FUNCTION require_address_lock()`)
	c.ada.want(200, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"email":"New@example.com"}]}`)
}

func TestTicketMigrationConstraints(t *testing.T) {
	c := repairChat(t)
	c.check(`count(*)=10 AND NOT bool_or(convalidated) FROM pg_constraint WHERE conrelid IN
 ('conversations'::regclass,'conversation_parts'::regclass,'email_outbox'::regclass,'inbox_views'::regclass)
 AND (conname IN ('internal_without_widget_or_mailbox','only_customer_kinds_public','conversation_parts_kind_check','email_outbox_kind_check')
 OR contype='f' AND (conname LIKE '%ticket%' OR conname='email_outbox_state_part_fkey'))`)
}
func TestTicketStateIndex(t *testing.T) {
	c := repairChat(t)
	c.check("EXISTS(SELECT FROM pg_indexes WHERE tablename='email_outbox' AND indexdef LIKE '%(state_part) WHERE (state_part IS NOT NULL)%')")
}
func TestTicketHistoryWindow(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	c.ticketState(3)
	c.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state)
 SELECT 1,'note',false,'admin','open' FROM generate_series(1,500)`)
	r := c.ada.want(200, "GET", inboxPath+"/"+c.id+"/ticket", "")
	equal(t, "old changes", len(r.at("changes").([]any)), 0)
}
func TestTicketSameText(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	for range 2 {
		c.changeTicket(`{"ticket_attributes":{"_default_title_":"R&D"}}`)
	}
	c.check("count(*)=1 FROM conversation_parts WHERE kind='ticket_field' AND ticket_value='\"R&D\"'::jsonb")
}
func TestTicketPreciseDecimal(t *testing.T) {
	c := repairChat(t)
	f := c.ada.want(200, "POST", "/ticket_types/1/attributes", `{"name":"Amount","description":"","data_type":"decimal"}`)
	c.convertRepair()
	c.changeTicket(`{"ticket_attributes":{"Amount":1.00000000000000001}}`)
	c.ada.want(200, "POST", "/tickets/search", `{"query":{"field":"ticket_attribute.`+f.at("id").(string)+`","operator":">","value":1e-400000}}`)
	c.ada.want(400, "POST", "/tickets/search", `{"query":{"field":"ticket_attribute.`+f.at("id").(string)+`","operator":">","value":1e400000}}`)
	for i, v := range []string{"1.00000000000000002", "1.00000000000000001"} {
		r := c.ada.want(200, "POST", "/tickets/search", `{"query":{"field":"ticket_attribute.`+f.at("id").(string)+`","operator":"=","value":`+v+`}}`)
		equal(t, v, r.at("total_count"), float64(i))
	}
}

func TestTicketSearchLoadsTypeOnce(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	c.standalone(c.lead, "messenger")
	// Only the definitions read visible_on_create. The history reads the names.
	c.exec(`ALTER TABLE ticket_fields RENAME TO stored_fields;
 CREATE FUNCTION first_read(k bigint) RETURNS boolean STABLE LANGUAGE plpgsql AS $$
 BEGIN IF current_setting('test.field_'||k,true)='read' THEN RAISE EXCEPTION 'field read twice'; END IF;
 PERFORM set_config('test.field_'||k,'read',true); RETURN true; END $$;
 CREATE VIEW ticket_fields AS SELECT id,type,position,name,description,kind,multiline,items,required,required_for_contacts,
 visible_on_create AND first_read(id) AS visible_on_create,visible_to_contacts,built_in,archived,created_at,updated_at FROM stored_fields`)
	r := c.ada.want(200, "POST", "/tickets/search", `{"query":{"field":"ticket_type_id","operator":"=","value":"1"}}`)
	equal(t, "both", r.at("total_count"), 2.0)
}
