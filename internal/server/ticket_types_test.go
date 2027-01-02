package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/store/storetest"
	"github.com/occupysaas/greetwell/internal/tickets"
)

const typePath = own + "/ticket-types"
const statePath = own + "/ticket-states"

func TestTicketTypes(t *testing.T) {
	s := newSite(t)
	a := s.signIn("ada@example.com")
	r := as[api.TicketType](a.want(200, "POST", "/ticket_types", `{"name":"Repair"}`))
	path := "/ticket_types/" + r.at("id").(string)
	for i, name := range []string{"_default_title_", "_default_description_"} {
		f := []any{"ticket_type_attributes", "ticket_type_attributes", i}
		equal(t, "default", r.at(append(f, "name")...), name)
		for _, body := range []string{`{"archived":true}`, `{"name":"Other"}`, `{"data_type":"integer"}`} {
			a.want(400, "PUT", path+"/attributes/"+r.at(append(f, "id")...).(string), body)
		}
	}
	a.want(400, "POST", "/ticket_types", `{"name":"repair"}`)
	a.want(400, "POST", "/ticket_types", `{"name":"Private","category":"Customer","is_internal":true}`)
	a.want(400, "POST", path+"/attributes", `{"name":"Attachment","description":"","data_type":"files"}`)
	a.want(400, "POST", path+"/attributes", `{"name":"Many","description":"","data_type":"string","allow_multiple_values":true}`)
	var names []string
	for i := range 101 {
		names = append(names, fmt.Sprint(i))
	}
	a.want(400, "POST", path+"/attributes", fmt.Sprintf(`{"name":"Badge","description":"","data_type":"list","list_items":%q}`, strings.Join(names, ",")))

	f := as[api.TicketTypeAttribute](a.want(200, "POST", path+"/attributes", `{"name":"Color","description":"","data_type":"list","list_items":"Blue,Red","required_to_create_for_contacts":true}`))
	id := f.at("input_options", "list_items", 0, "id").(string)
	fid := f.at("id").(string)
	app := a.want(200, "PUT", typePath+"/1", fmt.Sprintf(`{"name":"Repairs","fields":[{"id":%q,"name":"Shade","kind":"list","items":[{"id":%q,"text":"Sky"}]}]}`, fid, id))
	if !app.at("fields", 0, "items", 1, "archived").(bool) {
		t.Error("removed item was not archived")
	}
	equal(t, "order", app.at("fields", 0, "name"), "Shade")
	get := as[api.TicketType](a.want(200, "GET", path, ""))
	equal(t, "renamed", get.at("ticket_type_attributes", "ticket_type_attributes", 0, "input_options", "list_items", 0, "id"), id)
	updated := as[api.TicketTypeAttribute](a.want(200, "PUT", path+"/attributes/"+fid, `{"list_items":"Sky,Pink"}`))
	equal(t, "contacts", updated.at("required_to_create_for_contacts"), true)
	equal(t, "kept", updated.at("input_options", "list_items", 0, "id"), id)
	tracker := a.want(201, "POST", typePath, `{"name":"Requests","category":"Tracker"}`)
	as[api.TicketType](a.want(200, "PUT", "/ticket_types/"+tracker.at("id").(string), `{"name":"Bugs"}`))
	equal(t, "app", a.want(200, "GET", typePath, "").at("types", 1, "name"), "Bugs")
	as[api.TicketTypeList](a.want(200, "GET", "/ticket_types", ""))
	a.want(400, "POST", path+"/attributes", `{"name":"Shade","description":"","data_type":"string"}`)
	s.exec("INSERT INTO conversations(delivered_as,state) VALUES('admin_initiated','open'); INSERT INTO tickets(conversation_id,type,state) VALUES(1,1,1)")
	a.want(400, "PUT", path, `{"category":"Tracker"}`)
	a.want(200, "PUT", path, `{"archived":true}`)
	equal(t, "archived type", a.want(200, "GET", typePath, "").at("types", 0, "archived"), true)
	a.want(200, "PUT", path, `{"archived":false}`)
	a.want(400, "PUT", typePath+"/1", fmt.Sprintf(`{"fields":[{"id":%q,"kind":"integer","name":"Shade"}]}`, fid))
	s.exec("INSERT INTO ticket_types(name,category) SELECT 'Type'||i,'Customer' FROM generate_series(3,100)i; INSERT INTO ticket_fields(type,name,kind,position) SELECT 1,'Field'||i,'string',i FROM generate_series(4,100)i")
	a.want(400, "POST", path+"/attributes", `{"name":"Extra","description":"","data_type":"string"}`)
	a.want(400, "POST", "/ticket_types", `{"name":"Extra"}`)
}

func TestTicketStates(t *testing.T) {
	c := newEmailChat(t)
	a := c.ada
	r := a.want(201, "POST", typePath, `{"name":"Repair"}`)
	equal(t, "defaults", len(r.at("states").([]any)), 4)
	for _, ids := range []string{`"2","4"`, `"1","4"`, `"1","2"`} {
		a.want(400, "PUT", typePath+"/1", `{"states":[`+ids+`]}`)
	}
	for _, id := range []string{"1", "2", "4"} {
		a.want(400, "PUT", statePath+"/"+id, `{"archived":true}`)
	}
	a.want(400, "PUT", statePath+"/1", `{"category":"resolved"}`)
	a.want(201, "POST", statePath, `{"category":"submitted","name":"New","customerName":"Received"}`)
	c.exec("INSERT INTO tickets(conversation_id,type,state) VALUES($1,1,1)", c.conversation)
	a.want(200, "PUT", typePath+"/1", `{"states":["5","2","4"]}`)
	a.want(200, "PUT", statePath+"/1", `{"archived":true}`)
	c.check("state=1 FROM tickets")
	settings := as[api.TicketSettings](a.want(200, "GET", typePath, ""))
	equal(t, "archived state", settings.at("states", 0, "archived"), true)
	equal(t, "state order", settings.at("types", 0, "states", 0), "5")
	as[api.TicketStateList](a.want(200, "GET", "/ticket_states", ""))
	c.exec("INSERT INTO ticket_states(category,name,position) SELECT 'resolved','State'||i,i FROM generate_series(6,20)i")
	a.want(201, "POST", statePath, `{"category":"resolved","name":"Last","customerName":"Done"}`)
	a.want(400, "PUT", statePath+"/1", `{"archived":false}`)
	a.want(400, "POST", statePath, `{"category":"resolved","name":"Extra","customerName":"Done"}`)
}

func TestTicketTypeAccess(t *testing.T) {
	s := newSite(t)
	for _, email := range []string{"mei@example.com", "ada@example.com"} {
		a := s.signIn(email)
		tok := s.withToken(email, a.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string))
		for i, c := range []*client{a, tok} {
			c.want(200, "GET", typePath, "")
			before := s.entries()
			if email == "mei@example.com" {
				for _, path := range []string{"/ticket_types", "/ticket_types/1/attributes", typePath, statePath} {
					c.want(403, "POST", path, `{}`)
					c.want(403, "PUT", path+"/1", `{}`)
				}
				equal(t, "no log", s.entries(), before)
			} else {
				c.want(200, "POST", "/ticket_types", fmt.Sprintf(`{"name":"Repair%d"}`, i))
				equal(t, "log", s.entries(), before+1)
			}
		}
	}
	mei := s.signIn("mei@example.com")
	token := mei.want(201, "POST", tokensPath, `{"name":"Reader"}`).at("token").(string)
	s.role(s.signIn("ada@example.com"), "none")
	for _, c := range []*client{mei, s.withToken("mei@example.com", token)} {
		for _, path := range []string{"/ticket_types", "/ticket_types/1", "/ticket_states", typePath} {
			c.want(403, "GET", path, "")
		}
	}
}

func TestInternalGuards(t *testing.T) {
	c := newEmailChat(t)
	c.exec(`INSERT INTO ticket_types(name,category,is_internal) VALUES ('Outage','Tracker',true),('Repair','Customer',false),('Task','Back-office',true);
INSERT INTO conversations(delivered_as,state,internal) VALUES('admin_initiated','open',true);
INSERT INTO tickets(conversation_id,type,state) VALUES(2,1,1);
INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(2,'source',false,'admin','open')`)
	for _, sql := range []string{
		"UPDATE conversations SET internal=false WHERE id=2",
		"UPDATE conversations SET from_widget=true WHERE id=2",
		"UPDATE conversations SET mailbox_id=1 WHERE id=2",
		"INSERT INTO conversations(delivered_as,state,internal) VALUES('admin_initiated','open',true)",
		"INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(2,'comment',true,'admin','open')",
		"INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(2,'note',false,'lead','open')",
		"INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(1,'ticket_field',true,'admin','open')",
		"INSERT INTO email_outbox(mailbox_id,conversation_id,part_id,to_address,kind) VALUES(1,2,2,'a@example.com','state')",
		"DELETE FROM tickets WHERE conversation_id=2",
		"UPDATE tickets SET type=2 WHERE conversation_id=2",
		"UPDATE ticket_types SET category='Customer',is_internal=false WHERE id=1",
		"INSERT INTO tickets(conversation_id,type,state) VALUES(1,1,1)",
		"INSERT INTO ticket_links VALUES(2,2)",
		"INSERT INTO tickets(conversation_id,type,state) VALUES(1,2,1); INSERT INTO ticket_links VALUES(1,1)",
	} {
		if _, err := c.db.Exec(t.Context(), sql); err == nil {
			t.Errorf("accepted %s", sql)
		}
	}
	c.exec("INSERT INTO ticket_links VALUES(2,1)")
	c.exec("INSERT INTO conversation_contacts(conversation_id,contact_id) VALUES(2,$1)", c.lead)
	if _, err := c.db.Exec(t.Context(), "INSERT INTO conversation_contacts(conversation_id,contact_id) VALUES(2,$1)", c.ada.contact(`{"role":"lead"}`)); err == nil || !strings.Contains(err.Error(), "at most one contact") {
		t.Fatalf("second contact: %v", err)
	}
	c.exec("DELETE FROM conversation_contacts WHERE conversation_id=2")
	other := c.ada.contact(`{"role":"lead"}`)
	ids := make(chan string, 2)
	ids <- other
	ids <- c.lead
	codes := atOnce(2, func() int {
		_, err := c.db.Exec(t.Context(), "INSERT INTO conversation_contacts(conversation_id,contact_id) VALUES(2,$1)", <-ids)
		if err != nil {
			return 400
		}
		return 200
	})
	equal(t, "only one", codes[200], 1)
	var lead string
	if err := c.db.QueryRow(t.Context(), "SELECT contact_id FROM conversation_contacts WHERE conversation_id=2").Scan(&lead); err != nil {
		t.Fatal(err)
	}
	user := c.ada.contact(`{"email":"ada2@example.com"}`)
	c.ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, user))
	c.check("contact_id=$1 FROM conversation_contacts WHERE conversation_id=2", user)
	c.ada.want(200, "DELETE", "/contacts/"+user, "")
	c.check("EXISTS(SELECT FROM tickets WHERE conversation_id=2) AND NOT EXISTS(SELECT FROM conversation_contacts WHERE conversation_id=2)")
}

func TestTicketUpgrade(t *testing.T) {
	db, err := pgxpool.New(t.Context(), storetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, _ := filepath.Glob("../store/migrations/*.sql")
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(file, "0022_tickets.sql") {
			exec(`INSERT INTO conversations(delivered_as,state) VALUES('customer_initiated','open');
 INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state,body_text) VALUES(1,'source',true,'lead','open','Hello');
 CREATE TABLE before AS SELECT to_jsonb(c) AS original,to_jsonb(p) AS part FROM conversations c JOIN conversation_parts p ON p.conversation_id=c.id`)
			exec(string(b))
			break
		}
		exec(string(b))
	}
	var same bool
	if err := db.QueryRow(t.Context(), `SELECT NOT internal AND may_email AND to_jsonb(c)-'internal'=original AND to_jsonb(p) @> part FROM conversations c JOIN conversation_parts p ON p.conversation_id=c.id CROSS JOIN before`).Scan(&same); err != nil || !same {
		t.Fatalf("upgrade %v %v", same, err)
	}
}

func TestTicketLateAddress(t *testing.T) {
	c := newEmailChat(t)
	c.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state,may_email,ticket_state,body_text)
 VALUES(1,'ticket_state',true,'admin','open',true,1,'State'),(1,'comment',true,'admin','open',false,NULL,'Quiet')`)
	c.typeOK("visitor@example.com")
	c.check("NOT EXISTS(SELECT FROM email_outbox)")
	c.check("state_category='submitted' AND customer_name IS NULL FROM visitor_parts WHERE kind='ticket_state'")
	c.check("body_text IS NULL AND admin_name IS NULL FROM customer_parts WHERE kind='ticket_state'")
	c.check("NOT EXISTS(SELECT FROM emailable_parts WHERE body_text='Quiet')")
	c.exec(`INSERT INTO conversation_files(id,part_id,position,name,content_type,data) VALUES(repeat('1',24),2,1,'private.txt','text/plain','hidden')`)
	c.check("NOT EXISTS(SELECT FROM customer_files)")
	c.exec(`INSERT INTO email_outbox(mailbox_id,conversation_id,part_id,to_address,kind,contact_id)
 VALUES(1,1,2,'old@example.com','state',$1)`, c.lead)
	c.typeOK("changed@example.com")
	c.check("to_address='old@example.com' FROM email_outbox WHERE kind='state'")
}

func TestTicketStorage(t *testing.T) {
	c := newEmailChat(t)
	customer := c.ada.contact(`{"email":"repair@example.com"}`)
	c.exec(`INSERT INTO ticket_types(name,category,is_internal) VALUES('Repair','Customer',false),('Task','Back-office',true);
 INSERT INTO conversations(delivered_as,state,internal) VALUES ('admin_initiated','open',false),('admin_initiated','open',true),('admin_initiated','open',true);
 INSERT INTO ticket_fields(type,name,kind,position) VALUES(1,'Title','string',1),(1,'Color','list',2),(1,'Paid','boolean',3),(1,'When','datetime',4);
 INSERT INTO tickets(conversation_id,type,state,channel,fields) VALUES (2,1,1,'email','{"1":"Umbrella","2":"itemid","3":true,"4":123456}'),(3,2,1,'','{}'),(4,2,1,'','{}');
 INSERT INTO ticket_links VALUES(4,1);
 INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(2,'comment',true,'admin','open')`)
	c.exec("INSERT INTO conversation_contacts(conversation_id,contact_id) SELECT i,$1 FROM generate_series(2,4)i", customer)
	company := c.ada.company("shop")
	c.exec("UPDATE tickets SET company_id=$1 WHERE conversation_id=2", company)
	c.exec("DELETE FROM companies WHERE id=$1", company)
	c.check("company_id IS NULL FROM tickets WHERE conversation_id=2")
	c.check("goes_by_email(2) AND answered_contact(2)=$1", customer)
	c.check("words @@ to_tsquery('simple','umbrella & 1 & !itemid & !true & !123456') FROM conversation_words WHERE conversation_id=2")
	c.exec(`UPDATE tickets SET fields='{"1":"Boots"}' WHERE conversation_id=2`)
	c.check("words @@ to_tsquery('simple','boots & !umbrella') FROM conversation_words WHERE conversation_id=2")
	c.ada.want(200, "DELETE", "/contacts/"+customer, "")
	c.check("count(*)=1 AND min(conversation_id)=4 FROM tickets")
	c.check("NOT EXISTS(SELECT FROM conversation_contacts WHERE conversation_id=4)")
	c.exec("DELETE FROM conversations WHERE id=1")
	c.check("NOT EXISTS(SELECT FROM ticket_links)")
}

func TestTicketLive(t *testing.T) {
	c := newEmailChat(t)
	conn, err := c.db.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(t.Context(), "LISTEN greetwell"); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(t.Context(), "UNLISTEN greetwell")
	check := func(sql string, visitor bool) {
		t.Helper()
		c.exec(sql)
		c.exec("NOTIFY greetwell,'done'")
		inbox, chat := false, false
		for {
			n, err := conn.Conn().WaitForNotification(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if n.Payload == "done" {
				break
			}
			if n.Payload == "conversation:1" {
				inbox = true
			}
			if strings.HasPrefix(n.Payload, "visitor:") {
				chat = true
			}
		}
		if !inbox || chat != visitor {
			t.Fatalf("%s: inbox %v visitor %v", sql, inbox, chat)
		}
	}
	check(`INSERT INTO ticket_types(name,category) VALUES('Repair','Customer'); INSERT INTO tickets(conversation_id,type,state) VALUES(1,1,1)`, true)
	check("UPDATE tickets SET fields='{\"1\":\"private\"}'", false)
	check("UPDATE ticket_states SET name='New' WHERE id=1", false)
	check("UPDATE ticket_states SET customer_name='Received' WHERE id=1", true)
	check("UPDATE ticket_types SET name='Returns'", true)
	check(`INSERT INTO ticket_types(name,category,is_internal) VALUES ('Task','Tracker',true);
 INSERT INTO conversations(delivered_as,state,internal) VALUES('admin_initiated','open',true);
 INSERT INTO tickets(conversation_id,type,state) VALUES(2,2,1);
 INSERT INTO ticket_links VALUES(2,1)`, false)
}

func TestTicketOrdinaryLocks(t *testing.T) {
	c := newEmailChat(t)
	c.ada.contact(`{"email":"second@example.com"}`)
	ctx := t.Context()
	probe, err := c.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Release()
	for name, sql := range map[string]string{
		"part":    "INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state) VALUES(1,'note',false,'admin','open')",
		"contact": "INSERT INTO conversation_contacts(conversation_id,contact_id) SELECT 1,id FROM contacts WHERE email='second@example.com'",
		"outbox":  "INSERT INTO email_outbox(mailbox_id,conversation_id,part_id,to_address,kind) VALUES(1,1,1,'reader@example.com','reply')",
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := c.db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err = tx.Exec(ctx, sql+"; SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			// Foreign keys allow this lock. A second guard lock would conflict.
			if _, err = probe.Exec(ctx, "SELECT id FROM conversations WHERE id=1 FOR NO KEY UPDATE NOWAIT"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTicketSkippedWriter(t *testing.T) {
	c := newEmailChat(t)
	c.typeOK("first@example.com")
	other := c.ada.contact(`{"email":"writer@example.com"}`)
	c.add(other)
	c.exec("UPDATE conversations SET from_widget=false,mailbox_id=1")
	c.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,state,contact_id,may_email)
 VALUES(1,'comment',true,'user','open',$1,false)`, other)
	part := c.answer()
	c.check("contact_id=$1 AND to_address='writer@example.com' FROM email_outbox WHERE part_id=$2", other, part)
}

func TestTicketValueJSONB(t *testing.T) {
	db := storetest.New(t)
	typ := tickets.Type{Fields: []tickets.Field{{ID: 1, Name: "Title", Kind: "string"}}}
	values := typ.Read(map[string]json.RawMessage{"Title": json.RawMessage(`"\ud800"`)}, nil, compat.Problems{})
	var got string
	if err := db.QueryRow(t.Context(), "SELECT $1::jsonb->>'1'", values).Scan(&got); err != nil {
		t.Fatal(err)
	}
	equal(t, "decoded", got, "�")
}

func TestTicketTextLimits(t *testing.T) {
	s := newSite(t)
	a := s.signIn("ada@example.com")
	a.want(200, "POST", "/ticket_types", `{"name":"Repair"}`)
	for _, tc := range []struct {
		path, body string
		limit      int
	}{
		{typePath + "/1", `{"description":%s}`, compat.LongText},
		{"/ticket_types/1", `{"description":%s}`, compat.LongText},
		{typePath + "/1", `{"icon":%s}`, 32},
		{"/ticket_types/1", `{"icon":%s}`, 32},
		{typePath + "/1", `{"fields":[{"id":"1","kind":"string","name":"_default_title_","description":%s}]}`, compat.LongText},
		{"/ticket_types/1/attributes/1", `{"description":%s}`, compat.LongText},
	} {
		edge := strings.Repeat("🎟", tc.limit)
		for i, v := range []string{edge, edge + "a", "a\x00b"} {
			b, _ := json.Marshal(v)
			status := 400
			if i == 0 {
				status = 200
			}
			if got := a.status("PUT", tc.path, fmt.Sprintf(tc.body, b)); got != status {
				t.Errorf("%s case %d: %d, want %d", tc.path, i, got, status)
			}
		}
	}
}

func TestTicketArchiveLimits(t *testing.T) {
	s := newSite(t)
	a := s.signIn("ada@example.com")
	a.want(200, "POST", "/ticket_types", `{"name":"Repair"}`)
	s.exec(`INSERT INTO ticket_types(name,category,archived) SELECT 'Type'||i,'Customer',i=2 FROM generate_series(2,100)i;
 INSERT INTO ticket_fields(type,name,kind,position,archived) SELECT 1,'Field'||i,'string',i,i=3 FROM generate_series(3,100)i`)
	a.want(200, "POST", "/ticket_types", `{"name":"More"}`)
	a.want(400, "PUT", typePath+"/2", `{"archived":false}`)
	a.want(200, "POST", "/ticket_types/1/attributes", `{"name":"More","description":"","data_type":"integer"}`)
	a.want(400, "PUT", "/ticket_types/1/attributes/3", `{"archived":false}`)
	a.want(400, "PUT", typePath+"/1", `{"fields":[{"id":"3","name":"Field3","kind":"string"}]}`)
	s.exec(`INSERT INTO ticket_types(name,category,archived) SELECT 'Type'||i,'Customer',true FROM generate_series(102,1000)i;
 INSERT INTO ticket_fields(type,name,kind,position,archived) SELECT 1,'Field'||i,'string',i,true FROM generate_series(102,1000)i;
 INSERT INTO ticket_states(category,name,position,archived) SELECT 'resolved','State'||i,i,true FROM generate_series(5,200)i`)
	a.want(400, "POST", typePath, `{"name":"Overflow","archived":true}`)
	a.want(400, "POST", "/ticket_types/1/attributes", `{"name":"Overflow","description":"","data_type":"integer","archived":true}`)
	a.want(400, "POST", statePath, `{"category":"resolved","name":"End","customerName":"Done","archived":true}`)
}

func TestTicketItemLimits(t *testing.T) {
	s := newSite(t)
	a := s.signIn("ada@example.com")
	a.want(201, "POST", typePath, `{"name":"Repair","fields":[{"name":"Size","kind":"list","items":[{"text":"Large","archived":true},{"text":"Large"}]}]}`)
	for i := range 10 {
		var names []string
		for j := range 100 {
			names = append(names, fmt.Sprint(100*i+j))
		}
		if i == 2 {
			// Restoring a previous item alongside 100 new ones would exceed the active limit.
			a.want(400, "PUT", "/ticket_types/1/attributes/3", fmt.Sprintf(`{"list_items":"0,%s"}`, strings.Join(names, ",")))
		}
		if i == 9 {
			names = names[:98]
		}
		a.want(200, "PUT", "/ticket_types/1/attributes/3", fmt.Sprintf(`{"list_items":%q}`, strings.Join(names, ",")))
	}
	a.want(400, "PUT", "/ticket_types/1/attributes/3", `{"list_items":"New"}`)
}

func TestTicketMailbox(t *testing.T) {
	c := newEmailChat(t)
	member := c.signIn("mei@example.com")
	available := func() any { return member.want(200, "GET", typePath, "").at("hasMailbox") }
	equal(t, "default", available(), true)
	c.exec("UPDATE mailboxes SET enabled=false")
	equal(t, "disabled", available(), false)
}
