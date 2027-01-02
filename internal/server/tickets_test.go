package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/conversations"
)

const convertRepair = `{"ticket_type_id":"1","attributes":{"_default_title_":"Private repair"}}`

func repairChat(t *testing.T) *emailChat {
	c := newEmailChat(t)
	c.ada.want(200, "POST", "/ticket_types", `{"name":"Repair"}`)
	return c
}

func (c *emailChat) convertRepair() reply {
	return as[api.Ticket](c.ada.want(200, "POST", "/conversations/"+c.id+"/convert", convertRepair))
}

func (c *emailChat) changeTicket(body string) reply {
	return as[api.Ticket](c.ada.want(200, "PUT", "/tickets/"+c.id, body))
}

func (c *emailChat) ticketState(id int) reply {
	return c.changeTicket(fmt.Sprintf(`{"ticket_state_id":"%d"}`, id))
}

func TestTicketState(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	a.want(201, "POST", statePath, `{"category":"resolved","name":"Fixed","customerName":"Fixed"}`)
	a.want(200, "PUT", typePath+"/1", `{"states":["1","2","3","4","5"]}`)
	c.convertRepair()
	check := func(state int, conv string) {
		t.Helper()
		c.check("k.state=$1 AND c.state=$2 FROM tickets k JOIN conversations c ON c.id=k.conversation_id", state, conv)
	}
	closeChat := func() { a.talk(200, c.id, "parts", `{"message_type":"close","admin_id":1}`) }
	closeChat()
	check(1, "closed")
	c.write()
	check(1, "open")
	c.check("NOT read AND waiting_since IS NOT NULL FROM conversations")
	c.check("count(*)=2 FROM conversation_parts WHERE contact_id IS NOT NULL")
	snooze := `{"message_type":"snoozed","admin_id":1,"snoozed_until":4102444800}`
	a.talk(200, c.id, "parts", snooze)
	c.ticketState(4)
	check(4, "closed")
	c.check("waiting_since IS NULL AND snoozed_until IS NULL FROM conversations")
	history := c.ticketState(5)
	parts := history.at("ticket_parts", "ticket_parts").([]any)
	last := len(parts) - 1
	equal(t, "state part", history.at("ticket_parts", "ticket_parts", last, "part_type"), "ticket_state_updated_by_admin")
	equal(t, "previous", history.at("ticket_parts", "ticket_parts", last, "previous_ticket_state"), "resolved")
	equal(t, "who", history.at("ticket_parts", "ticket_parts", last, "author", "id"), "1")
	check(5, "closed")
	c.check("ticket_state_before=4 AND admin=1 FROM conversation_parts WHERE ticket_state=5")
	team := a.team("Desk", `"round_robin"`, "2")
	a.assign(c.id, "team", team)
	c.check("state='closed' AND assignee IS NULL AND NOT queued FROM conversations")
	a.assign(c.id, "admin", "2")
	check(5, "closed")
	a.talk(200, c.id, "parts", `{"message_type":"open","admin_id":1}`)
	check(2, "open")
	c.ticketState(4)
	a.talk(200, c.id, "parts", snooze)
	check(2, "snoozed")
	c.ticketState(4)
	c.changeTicket(`{"ticket_state_id":"1","open":false}`)
	check(1, "closed")
	a.assign(c.id, "admin", "1")
	check(1, "open")
	c.ticketState(4)
	c.changeTicket(`{"ticket_state_id":"3","snoozed_until":4102444800}`)
	check(3, "snoozed")
	c.write()
	check(2, "open")
	c.check("count(*)=1 FROM conversation_parts WHERE ticket_state_before=3 AND ticket_state=2 AND author_type='bot'")
	c.ticketState(4)
	c.ticketState(1)
	check(1, "open")
	for _, bad := range []string{`{"ticket_state_id":"4","open":true}`, `{"ticket_state_id":"4","snoozed_until":4102444800}`, `{"open":false,"snoozed_until":4102444800}`, `{"ticket_state_id":"99"}`, `{"ticket_attributes":{"unknown":3}}`, `{"ticket_attributes":{"_default_title_":3}}`} {
		code := "bad_request"
		if strings.Contains(bad, "ticket_attributes") {
			code = "parameter_invalid"
		}
		equal(t, "invalid", a.want(400, "PUT", "/tickets/"+c.id, bad).at("errors", 0, "code"), code)
		check(1, "open")
	}
	c.ticketState(3)
	a.want(200, "PUT", typePath+"/1", `{"states":["1","2","4"]}`)
	equal(t, "kept", as[api.Ticket](a.want(200, "GET", "/tickets/"+c.id, "")).at("ticket_state", "id"), "3")
	c.ticketState(4)
	a.want(400, "PUT", "/tickets/"+c.id, `{"ticket_state_id":"3"}`)
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	check(2, "open")
	c.check("count(*)=1 FROM conversation_parts WHERE by_email AND contact_id IS NOT NULL")
	c.check("NOT read AND waiting_since IS NOT NULL FROM conversations")
}

func TestTicketVisitor(t *testing.T) {
	c := repairChat(t)
	v := c.chatter(c.visitor(c.lead))
	path := chatsPath + "/" + c.id
	c.convertRepair()
	c.ticketState(3)
	equal(t, "preview", v.chat(200, chatsPath, "").at("chats", 0, "preview"), "Hello")
	equal(t, "messages", len(v.chat(200, path, "").at("messages").([]any)), 3)
	equal(t, "unread", v.chat(200, unreadPath, "").at("unread"), true)
	v.chat(204, addressPath, typedBody)
	c.check("count(*)=0 FROM email_outbox")
	send := func() { v.chat(201, path+"/messages", fmt.Sprintf(`{"sentId":%q,"text":"Back"}`, rand.Text())) }
	send()
	c.check("state=2 FROM tickets")
	for i := range 20 {
		var wg sync.WaitGroup
		wg.Go(func() { c.ticketState(4) })
		wg.Go(send)
		wg.Wait()
		c.check("(k.state=2 AND c.state='open' AND NOT read AND waiting_since IS NOT NULL OR k.state=4 AND c.state='closed' AND waiting_since IS NULL) FROM tickets k JOIN conversations c ON c.id=k.conversation_id")
		c.check("count(*)=$1 FROM conversation_parts WHERE contact_id IS NOT NULL", i+3)
	}
	c.check("count(*)=0 FROM email_outbox WHERE kind <> 'state'")
}

func TestConvertTicket(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	path := "/conversations/" + c.id
	equal(t, "code", a.want(404, "GET", "/tickets/"+c.id, "").at("errors", 0, "code"), "ticket_not_found")
	a.want(200, "POST", "/ticket_types", `{"name":"Bug","category":"Tracker"}`)
	a.want(400, "POST", path+"/convert", `{"ticket_type_id":"2"}`)
	a.want(200, "POST", path+"/customers", `{"customer":{"email":"other@example.com"}}`)
	a.talk(200, c.id, "parts", `{"message_type":"close","admin_id":1}`)
	r := c.convertRepair()
	equal(t, "contacts", len(r.at("contacts", "contacts").([]any)), 2)
	equal(t, "closed", r.at("open"), false)
	equal(t, "title", r.at("ticket_attributes", "_default_title_"), "Private repair")
	c.check("count(*)=1 AND bool_and(title IS NULL) FROM conversations")
	c.check("count(*)=2 FROM contacts")
	c.check("count(*)=2 FROM conversation_parts WHERE kind IN ('ticket_state','ticket_field')")
	c.check("count(*)=0 FROM email_outbox")
	c.check("count(*)=0 FROM customer_parts WHERE body_text LIKE '%Private%' OR kind='ticket_field'")
	equal(t, "twice", a.want(400, "POST", path+"/convert", convertRepair).at("errors", 0, "code"), "bad_request")
	a.want(400, "PUT", "/tickets/"+c.id, `{"is_shared":false}`)
	e, err := c.ingest("support@example.com")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "email", a.want(200, "POST", "/conversations/"+e.ConversationID+"/convert", convertRepair).at("channel"), "email")
	a.want(200, "PUT", "/ticket_types/1", `{"archived":true}`)
	a.want(400, "POST", "/conversations/"+a.begin(c.lead, "Later")+"/convert", convertRepair)
	updated := c.changeTicket(`{"ticket_attributes":{"_default_title_":"Next"}}`)
	parts := updated.at("ticket_parts", "ticket_parts").([]any)
	equal(t, "field part", updated.at("ticket_parts", "ticket_parts", len(parts)-1, "part_type"), "ticket_attribute_updated_by_admin")
	equal(t, "field", updated.at("ticket_parts", "ticket_parts", len(parts)-1, "updated_attribute_data", "value", "label"), "Next")
	c.check(`ticket_value_before='"Private repair"' AND ticket_value='"Next"' AND admin=1 AND NOT public FROM conversation_parts WHERE ticket_value_before IS NOT NULL`)
}

func TestTicketNumbers(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	a.promise("standard", times("60", "30", "90"))
	c.convertRepair()
	c.ticketState(4)
	c.write()
	c.ticketState(3)
	c.check("count(*)=1 FROM response_clocks WHERE kind='first_reply' AND target_ms IS NOT NULL AND ended_at IS NULL")
	c.ticketState(4)
	c.check("count(*)=0 FROM response_clocks WHERE kind<>'closing' AND result='met'")
	r := a.want(200, "GET", "/conversations/"+c.id, "")
	equal(t, "first", r.at("statistics", "first_admin_reply_at"), nil)
	equal(t, "closed", r.at("statistics", "last_closed_by_id"), "1")
	c.exec("UPDATE conversations SET created_at='2026-03-24'; UPDATE conversation_parts SET created_at='2026-03-24'")
	same(t, "closed", a.behind("closedNoReply", week), c.id)
	report := as[api.Report](a.want(200, "GET", reportsPath+week, ""))
	equal(t, "answers", report.at("numbers", "firstReply"), nil)
	equal(t, "closed", report.at("numbers", "closedNoReply"), 1.0)
	for _, group := range []string{"teams", "people"} {
		for i := range report.at(group).([]any) {
			equal(t, "replies", report.at(group, i, "replies"), 0.0)
			equal(t, "answered", report.at(group, i, "answered"), 0.0)
		}
	}
}

func TestCreateTicket(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	id := a.contact(`{"external_id":"sky","email":"sky@example.com"}`)
	create := func(contact, extra string) reply {
		return as[api.Ticket](a.want(200, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{`+contact+`}]`+extra+`}`))
	}
	for _, key := range []string{`"id":"` + id + `"`, `"external_id":"sky"`, `"email":"sky@example.com"`} {
		r := create(key, "")
		equal(t, "contact", r.at("contacts", "contacts", 0, "id"), id)
		equal(t, "chat", r.at("channel"), "messenger")
	}
	c.exec("UPDATE contacts SET email='typed@example.com',email_typed=true WHERE id=$1", c.lead)
	create(`"email":"typed@example.com"`, "")
	c.check("count(*)=2 FROM contacts WHERE email='typed@example.com'")
	equal(t, "unknown", a.want(404, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"missing"}]}`).at("errors", 0, "code"), "not_found")
	for _, bad := range []string{`"company_id":"missing"`, `"channel":"phone"`, `"company_id":"a\u0000b"`} {
		equal(t, "bad create", a.want(400, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"email":"discard@example.com"}],`+bad+`}`).at("errors", 0, "code"), "bad_request")
		c.check("count(*)=0 FROM contacts WHERE email='discard@example.com'")
	}
	a.want(400, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"a"},{"id":"b"}]}`)
	company := a.company("factory")
	team := a.team("Desk", `"manual"`, "2")
	r := create(`"email":"new@example.com"`, `,"channel":"email","company_id":"`+company+`","created_at":1700000000,"assignment":{"team_assignee_id":"`+team+`","admin_assignee_id":"2"},"skip_notifications":true`)
	key := r.at("id").(string)
	equal(t, "created", r.at("created_at"), 1700000000.0)
	equal(t, "assigned", r.at("admin_assignee_id"), "2")
	c.check("role='lead' FROM contacts WHERE email='new@example.com'")
	c.check("mailbox_id=$1 AND NOT from_widget AND assignee=2 AND team IS NOT NULL FROM conversations WHERE id=$2::text::bigint", c.box, key)
	c.check("bool_and(NOT may_email AND (kind<>'source' OR NOT public AND body IS NULL)) FROM conversation_parts WHERE conversation_id=$1::text::bigint", key)
	c.check("count(*)=0 FROM notifications WHERE conversation_id=$1::text::bigint", key)
	path := "/tickets/" + key
	a.want(400, "PUT", path, `{"company_id":"missing"}`)
	equal(t, "teammate before team", a.want(200, "PUT", path, `{"assignee_id":"1"}`).at("admin_assignee_id"), "1")
	c.check("company_id=$1 FROM tickets WHERE conversation_id=$2::text::bigint", company, key)
	a.want(200, "PUT", path, `{"company_id":null,"assignee_id":"0"}`)
	c.check("company_id IS NULL AND assignee IS NULL FROM tickets JOIN conversations ON id=conversation_id WHERE id=$1::text::bigint", key)
	c.exec("ALTER TABLE teams ALTER COLUMN id RESTART WITH 500")
	team = a.team("Other", `"manual"`)
	equal(t, "team", a.want(200, "PUT", path, `{"assignee_id":"`+team+`"}`).at("team_assignee_id"), team)
	equal(t, "inbox", a.want(200, "GET", inboxPath+"/"+key, "").at("id"), key)
	equal(t, "inbox list", slices.Contains(a.inbox(""), key), true)
	list := as[api.ConversationList](a.want(200, "GET", "/conversations", ""))
	equal(t, "list", slices.Contains(list.ids("conversations"), key), true)
	search := as[api.ConversationList](a.want(200, "POST", "/conversations/search", `{"query":{"field":"id","operator":"=","value":"`+key+`"}}`))
	same(t, "search", search.ids("conversations"), key)
	c.check("count(*)=6 FROM conversations")
	c.check("count(*)=0 FROM email_outbox")
	a.talk(200, key, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Answer"}`)
	c.check("count(*)=1 FROM email_outbox WHERE to_address='new@example.com' AND kind='reply'")
}

func TestTicketAccess(t *testing.T) {
	c := repairChat(t)
	a := c.ada
	mei := c.signIn("mei@example.com")
	tok := c.withToken("mei@example.com", mei.want(201, "POST", tokensPath, `{"name":"Reader"}`).at("token").(string))
	a.assign(c.id, "admin", "1")
	path := "/tickets/" + c.id
	convert := "/conversations/" + c.id + "/convert"
	create := `{"ticket_type_id":"1","contacts":[{"id":"` + c.lead + `"}]}`
	c.role(a, "own", "write_conversations")
	for _, u := range []*client{mei, tok} {
		equal(t, "hidden", u.want(404, "POST", convert, convertRepair).at("errors", 0, "code"), "not_found")
	}
	c.convertRepair()
	for _, u := range []*client{mei, tok} {
		for _, method := range []string{"GET", "PUT"} {
			body := ""
			if method == "PUT" {
				body = `{"open":false}`
			}
			equal(t, "hidden", u.want(404, method, path, body).at("errors", 0, "code"), "ticket_not_found")
		}
	}
	ownID := as[api.Ticket](tok.want(200, "POST", "/tickets", create)).at("id").(string)
	tok.want(200, "PUT", "/tickets/"+ownID, `{"ticket_state_id":"3"}`)
	c.check("state=3 FROM tickets WHERE conversation_id=$1::text::bigint", ownID)
	for _, scope := range []string{"all", "none"} {
		c.role(a, scope)
		for _, u := range []*client{mei, tok} {
			for _, op := range [][3]string{{"POST", convert, convertRepair}, {"POST", "/tickets", create}, {"PUT", path, `{"open":false}`}} {
				equal(t, "denied", u.want(403, op[0], op[1], op[2]).at("errors", 0, "code"), "action_forbidden")
			}
			if scope == "none" {
				equal(t, "denied", u.want(403, "GET", path, "").at("errors", 0, "code"), "action_forbidden")
			} else {
				u.want(200, "GET", path, "")
			}
		}
	}
	c.check("count(*)=2 AND bool_and(c.state='open') FROM tickets k JOIN conversations c ON c.id=k.conversation_id")
}

func TestTicketEmptyChat(t *testing.T) {
	c := repairChat(t)
	id := c.ada.want(200, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"`+c.lead+`"}],"ticket_attributes":{"_default_title_":"Private"}}`).at("id").(string)
	v := c.chatter(c.visitor(c.lead))
	page := v.chat(200, chatsPath+"/"+id, "")
	equal(t, "initial", len(page.at("messages").([]any)), 1)
	equal(t, "preview", page.at("chat", "preview"), "Submitted")
	equal(t, "unread", page.at("chat", "unread"), true)
	c.chatter(c.visitor(c.ada.contact(`{"role":"lead"}`))).chat(404, chatsPath+"/"+id, "")
}

func TestTicketCombined(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	c.ticketState(4)
	c.changeTicket(`{"ticket_state_id":"1","assignee_id":"2","open":false}`)
	c.check("state='closed' AND assignee=2 FROM conversations")
	c.changeTicket(`{"snoozed_until":4102444800,"assignee_id":"1"}`)
	c.check("state='snoozed' AND assignee=1 FROM conversations")
	c.ticketState(4)
	c.changeTicket(`{"open":true}`)
	c.check("state=2 FROM tickets")
	c.ticketState(4)
	c.changeTicket(`{"snoozed_until":4102444800}`)
	c.check("state=2 FROM tickets")
}

func TestTicketNotices(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	mux := http.NewServeMux()
	var called []int64
	svc := conversations.Service{DB: c.db, Auth: &auth.Service{DB: c.db, Origin: func(*http.Request) string { return c.url }},
		OnTicketState: func(ctx context.Context, tx pgx.Tx, conversation, part int64) error {
			var state int64
			if err := tx.QueryRow(ctx, "SELECT ticket_state FROM conversation_parts WHERE conversation_id=$1 AND id=$2 AND public AND may_email AND admin=1", conversation, part).Scan(&state); err != nil {
				return err
			}
			called = append(called, state)
			return nil
		}}
	svc.Routes(mux)
	token := c.ada.want(201, "POST", tokensPath, `{"name":"Ticket script"}`).at("token").(string)
	put := func(body string) {
		r := httptest.NewRequest("PUT", "/tickets/"+c.id, strings.NewReader(body))
		r.SetBasicAuth("ada@example.com", token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		equal(t, "status", w.Code, 200)
	}
	put(`{"ticket_state_id":"3"}`)
	put(`{"ticket_state_id":"3"}`)
	c.write()
	put(`{"ticket_state_id":"4","skip_notifications":true,"assignee_id":"2"}`)
	c.check("count(*)=0 FROM notifications WHERE kind='assignment'")
	c.check("NOT may_email FROM conversation_parts WHERE ticket_state=4")
	put(`{"ticket_state_id":"2"}`)
	put(`{"ticket_state_id":"4"}`)
	equal(t, "notices", fmt.Sprint(called), "[3 4]")
}

func TestTicketInternalConversion(t *testing.T) {
	c := repairChat(t)
	c.ada.want(200, "POST", "/ticket_types", `{"name":"Bug","category":"Tracker"}`)
	c.exec(`INSERT INTO conversations(delivered_as,state,internal) VALUES('admin_initiated','open',true);
 INSERT INTO tickets(conversation_id,type,state) VALUES(2,2,1);
 INSERT INTO conversation_parts(conversation_id,kind,public,author_type,admin,state) VALUES(2,'source',false,'admin',1,'open')`)
	c.ada.want(400, "POST", "/conversations/2/convert", convertRepair)
	c.ada.talk(400, "2", "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"No"}`)
	c.ada.talk(400, "2", "reply", `{"message_type":"comment","type":"user","intercom_user_id":"`+c.lead+`","body":"No"}`)
	c.ada.want(400, "POST", "/conversations/2/customers", `{"customer":{"intercom_user_id":"`+c.lead+`"}}`)
	c.check("count(*)=1 FROM conversation_parts WHERE conversation_id=2")
}

func TestTicketReadSnapshot(t *testing.T) {
	c := repairChat(t)
	c.convertRepair()
	tx, err := c.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err = tx.Exec(t.Context(), `SELECT c.id FROM conversations c JOIN tickets k ON k.conversation_id=c.id WHERE c.id=$1 FOR UPDATE OF c,k`, c.conversation); err != nil {
		t.Fatal(err)
	}
	// Bound a deadlock if the reader ever tries to take either lock.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", c.url+"/tickets/"+c.id, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.ada.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	equal(t, "read while locked", res.StatusCode, 200)
}

func TestTicketListHistory(t *testing.T) {
	c := repairChat(t)
	path := "/ticket_types/1/attributes"
	field := c.ada.want(200, "POST", path, `{"name":"Color","description":"","data_type":"list","list_items":"Blue,Red"}`)
	id := field.at("input_options", "list_items", 0, "id").(string)
	c.convertRepair()
	check := func(r reply) {
		t.Helper()
		parts := r.at("ticket_parts", "ticket_parts").([]any)
		value := r.at("ticket_parts", "ticket_parts", len(parts)-1, "updated_attribute_data", "value").(map[string]any)
		equal(t, "item id", value["id"], id)
		equal(t, "item text", value["label"], "Blue")
	}
	check(c.changeTicket(`{"ticket_attributes":{"Color":"` + id + `"}}`))
	c.ada.want(200, "PUT", path+"/"+field.at("id").(string), `{"list_items":"Red"}`)
	check(as[api.Ticket](c.ada.want(200, "GET", "/tickets/"+c.id, "")))
}

func TestTicketSameAssignment(t *testing.T) {
	for _, kind := range []string{"admin", "team"} {
		t.Run(kind, func(t *testing.T) {
			c := repairChat(t)
			target := "2"
			if kind == "team" {
				target = c.ada.team("Desk", `"manual"`)
			}
			assign := func() reply { return c.ada.assign(c.id, kind, target) }
			assign()
			c.ada.talk(200, c.id, "parts", `{"message_type":"close","admin_id":1}`)
			equal(t, "ordinary reopens", assign().at("state"), "open")
			c.convertRepair()
			c.ticketState(4)
			before := c.ada.want(200, "GET", "/conversations/"+c.id, "").kinds()
			after := assign()
			equal(t, "resolved stays closed", after.at("state"), "closed")
			equal(t, "part count", len(after.kinds()), len(before))
			body := fmt.Sprintf(`{"message_type":"assignment","type":%q,"admin_id":1,"assignee_id":%q,"body":"Keep this"}`, kind, target)
			withBody := c.ada.talk(200, c.id, "parts", body)
			equal(t, "assignment with body", len(withBody.kinds()), len(before)+1)
		})
	}
}
