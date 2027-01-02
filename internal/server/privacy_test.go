package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/retention"
)

const (
	own           = "/api/greetwell/1"
	logPath       = own + "/log"
	retentionPath = own + "/retention"
	widgetPath    = own + "/widget/settings"
)

type logPage struct {
	Entries []api.LogEntry `json:"entries"`
	Next    *string        `json:"next"`
}

// newest returns the action of the newest entry, with its label and changes.
func (c *client) newest() string {
	c.site.t.Helper()
	r := as[logPage](c.want(200, "GET", logPath, ""))
	text := fmt.Sprint(r.at("entries", 0, "action"))
	if label := r.at("entries", 0, "label"); label != nil {
		text += " " + label.(string)
	}
	show := func(v any) string {
		if v == nil {
			return "-"
		}
		return v.(string)
	}
	for i := range r.at("entries", 0, "changes").([]any) {
		text += fmt.Sprintf("; %s: %s > %s", r.at("entries", 0, "changes", i, "field"), show(r.at("entries", 0, "changes", i, "before")), show(r.at("entries", 0, "changes", i, "after")))
	}
	return text
}

func (s *site) entries() (n int) {
	s.t.Helper()
	if err := s.db.QueryRow(s.t.Context(), "SELECT count(*) FROM log").Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// unlogged are the operations that change something and write no entry. Think twice before
// adding one: whatever deletes something for good or changes access belongs in the log.
var unlogged = []string{
	"POST /tickets/search", "POST /tickets/{ticket_id}/reply", "POST /tickets/{ticket_id}/tags", "DELETE /tickets/{ticket_id}/tags/{tag_id}",
	"POST " + own + "/tickets", "POST " + own + "/inbox/{id}/ticket", "PUT " + own + "/inbox/{id}/ticket", "PUT " + own + "/inbox/{id}/links/{other}", "DELETE " + own + "/inbox/{id}/links/{other}",
	"POST /conversations/{conversation_id}/convert", "POST /tickets", "PUT /tickets/{ticket_id}",
	"POST /api/greetwell/1/session", "DELETE /api/greetwell/1/session", "PUT /admins/{admin_id}/away",
	"PUT /api/greetwell/1/presence/{id}", "DELETE /api/greetwell/1/presence/{id}",
	"POST /contacts", "POST /contacts/search", "PUT /contacts/{contact_id}", "POST /contacts/{contact_id}/archive", "POST /contacts/{contact_id}/unarchive",
	"POST /contacts/{contact_id}/block", "POST /contacts/{contact_id}/companies",
	"DELETE /contacts/{contact_id}/companies/{company_id}", "POST /contacts/{contact_id}/notes",
	"POST /companies", "POST /companies/list", "PUT /companies/{company_id}", "POST /api/greetwell/1/companies",
	"POST /conversations", "POST /conversations/search", "PUT /conversations/{conversation_id}", "POST /conversations/{conversation_id}/reply",
	"POST /conversations/{conversation_id}/parts", "POST /conversations/{conversation_id}/customers", "DELETE /conversations/{conversation_id}/customers/{contact_id}", "POST /messages",
	"POST /api/greetwell/1/inbox-views", "PUT /api/greetwell/1/inbox-views/{id}", "DELETE /api/greetwell/1/inbox-views/{id}",
	"POST /api/greetwell/1/inbox/{id}/notes", "POST /api/greetwell/1/inbox/{id}/replies", "PUT /api/greetwell/1/inbox/{id}/seen",
	"PUT /api/greetwell/1/notifications/{id}", "POST /api/greetwell/1/notifications/read", "PUT /api/greetwell/1/notification-settings",
	"PUT /api/greetwell/1/response-times/{team}", "DELETE /api/greetwell/1/response-times/{team}", "POST /api/greetwell/1/response-times/example",
	"POST /api/greetwell/1/saved-replies", "PUT /api/greetwell/1/saved-replies/{id}", "DELETE /api/greetwell/1/saved-replies/{id}",
	"POST /data_attributes", "PUT /data_attributes/{data_attribute_id}",
	"POST /tags", "DELETE /tags/{tag_id}",
	"POST /contacts/{contact_id}/tags", "DELETE /contacts/{contact_id}/tags/{tag_id}",
	"POST /conversations/{conversation_id}/tags", "DELETE /conversations/{conversation_id}/tags/{tag_id}",
	"POST /api/greetwell/1/segments", "PUT /api/greetwell/1/segments/{id}", "DELETE /api/greetwell/1/segments/{id}",
	"POST /articles", "PUT /articles/{article_id}", "DELETE /articles/{article_id}",
	"POST /help_center/collections", "PUT /help_center/collections/{collection_id}", "DELETE /help_center/collections/{collection_id}",
	"PUT /api/greetwell/1/help/center",
	"POST /api/greetwell/1/help/collections", "PUT /api/greetwell/1/help/collections/order", "PUT /api/greetwell/1/help/collections/{id}", "DELETE /api/greetwell/1/help/collections/{id}",
	"POST /api/greetwell/1/help/articles", "PUT /api/greetwell/1/help/articles/order", "PUT /api/greetwell/1/help/articles/{id}", "DELETE /api/greetwell/1/help/articles/{id}",
	"POST /api/greetwell/1/mailboxes/{id}/inbound",
	"POST /api/greetwell/1/mailboxes/{id}/check", // Nothing else depends on a diagnostic result.
}

func TestLog(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	equal(t, "from the command line", ada.newest(), "person_added Mei Tanaka; name: - > Mei Tanaka; email: - > mei@example.com; role: - > Member")
	equal(t, "source", ada.want(200, "GET", logPath, "").at("entries", 0, "source"), "command")
	equal(t, "nobody", ada.want(200, "GET", logPath, "").at("entries", 0, "person"), nil)

	rosa, lead := ada.contact(`{"email":"rosa@example.com","name":"Rosa"}`), ada.contact(`{"role":"lead","name":"Quentin"}`)
	firm, talk, other := ada.company("lake"), ada.begin(rosa, "Hello"), ada.begin(rosa, "Bye")
	role := as[api.Role](ada.want(201, "POST", rolesPath, `{"name":"Reader","conversations":"own","permissions":["see_contacts"]}`)).at("id").(string)
	equal(t, "role", ada.newest(), "role_added Reader; conversations: - > own; permissions: - > see_contacts")
	visitorID, _ := ada.writer()
	var team, token, mb, signingKey string
	done := map[string]bool{"POST " + own + "/roles": true}
	source := ada.want(200, "GET", "/conversations/"+talk, "").at("source", "id").(string)
	for _, c := range []struct {
		operation string
		do        func()
		want      string
	}{
		{"POST /ticket_types", func() { ada.want(200, "POST", "/ticket_types", `{"name":"Repair"}`) }, "ticket_type_added Repair"},
		{"PUT /ticket_types/{ticket_type_id}", func() { ada.want(200, "PUT", "/ticket_types/1", `{"name":"Repairs"}`) }, "ticket_type_changed Repairs"},
		{"POST /ticket_types/{ticket_type_id}/attributes", func() {
			ada.want(200, "POST", "/ticket_types/1/attributes", `{"name":"Size","description":"","data_type":"integer"}`)
		}, "ticket_field_added Size"},
		{"PUT /ticket_types/{ticket_type_id}/attributes/{attribute_id}", func() { ada.want(200, "PUT", "/ticket_types/1/attributes/3", `{"name":"Length"}`) }, "ticket_field_changed Length"},
		{"POST " + typePath, func() { ada.want(201, "POST", typePath, `{"name":"Return"}`) }, "ticket_type_added Return"},
		{"PUT " + typePath + "/{id}", func() { ada.want(200, "PUT", typePath+"/2", `{"name":"Returns"}`) }, "ticket_type_changed Returns"},
		{"POST " + statePath, func() {
			ada.want(201, "POST", statePath, `{"category":"resolved","name":"Done","customerName":"Done"}`)
		}, "ticket_state_added Done"},
		{"PUT " + statePath + "/{id}", func() { ada.want(200, "PUT", statePath+"/5", `{"name":"Fixed","customerName":"Fixed"}`) }, "ticket_state_changed Fixed"},
		{"PUT " + own + "/roles/{id}", func() {
			ada.want(200, "PUT", rolesPath+"/"+role, `{"name":"Helper","conversations":"all","permissions":["write_conversations"]}`)
		}, "role_changed Helper; name: Reader > Helper; conversations: own > all; permissions: see_contacts > write_conversations"},
		{"PUT " + own + "/people/{id}", func() {
			ada.want(200, "PUT", peoplePath+"/2", fmt.Sprintf(`{"name":"Mei","administrator":false,"active":true,"role":%q,"password":"another secret text"}`, role))
		}, "person_changed Mei; name: Mei Tanaka > Mei; role: Member > Helper; password: - > -"},
		{"POST " + own + "/people", func() {
			ada.want(201, "POST", peoplePath, `{"name":"Kim","email":"kim@example.com","password":"another secret text","administrator":true}`)
		}, "person_added Kim; name: - > Kim; email: - > kim@example.com; administrator: false > true"},
		{"POST " + own + "/teams", func() { team = ada.team("Desk", `"manual"`, "2") }, "team_added Desk; members: - > Mei <mei@example.com>"},
		{"PUT " + own + "/teams/{id}", func() {
			ada.want(200, "PUT", teamsPath+"/"+team, `{"name":"Shop","distribution":"manual","members":["1"]}`)
		}, "team_changed Shop; name: Desk > Shop; members: Mei <mei@example.com> > Ada Bello <ada@example.com>"},
		{"DELETE " + own + "/teams/{id}", func() { ada.want(204, "DELETE", teamsPath+"/"+team, "") }, "team_deleted Shop"},
		{"POST " + own + "/tokens", func() { token = ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("id").(string) }, "token_created Script"},
		{"DELETE " + own + "/tokens/{id}", func() { ada.want(204, "DELETE", tokensPath+"/"+token, "") }, "token_deleted Script; owner: Ada Bello > -"},
		{"POST /contacts/merge", func() {
			ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa))
		}, "contact_merged Rosa; merged: " + lead + " > -"},
		{"DELETE /companies/{company_id}", func() { ada.want(200, "DELETE", "/companies/"+firm, "") }, "company_deleted"},
		{"POST /conversations/redact", func() {
			ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"source","conversation_id":%q,"source_id":%q}`, talk, source))
		}, "text_redacted"},
		{"DELETE /tickets/{ticket_id}", func() {
			id := ada.want(200, "POST", "/tickets", `{"ticket_type_id":"1","contacts":[{"id":"`+rosa+`"}]}`).at("id").(string)
			ada.want(200, "DELETE", "/tickets/"+id, "")
		}, "conversation_deleted"},
		{"DELETE /conversations/{conversation_id}", func() { ada.want(200, "DELETE", "/conversations/"+other, "") }, "conversation_deleted"},
		{"PUT " + own + "/retention", func() { ada.want(200, "PUT", retentionPath, `{"days":365}`) }, "retention_changed; days: - > 365"},
		{"POST " + own + "/contacts/{id}/block", func() { ada.blockNetwork(visitorID) }, "network_blocked"},
		{"DELETE " + own + "/contacts/{id}/block", func() { ada.want(204, "DELETE", blockPath(visitorID), "") }, "network_unblocked"},
		{"POST " + own + "/contacts/{id}/block", func() { ada.blockNetwork(visitorID) }, "network_blocked"},
		{"DELETE " + networksPath + "/{id}", func() {
			id := ada.want(200, "GET", networksPath, "").at("networks", 0, "id").(string)
			ada.want(204, "DELETE", networksPath+"/"+id, "")
		}, "network_unblocked"},
		{"PUT " + own + "/widget/settings", func() {
			ada.want(200, "PUT", widgetPath, `{"enabled":true,"accent_color":"#0055aa","background_color":"#ffffff","position":"left","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi! How can we help?","default_language":"en","languages":["en","de","fr","pt-BR","he"],"allowed_origins":[],"intercom_compat":false}`)
		}, "widget_changed; accent_color: #1a56db > #0055aa; position: right > left"},
		{"POST " + secretsPath, func() {
			signingKey = ada.want(201, "POST", secretsPath, "").at("id").(string)
		}, "widget_secret_created"},
		{"DELETE " + secretsPath + "/{id}", func() {
			ada.want(204, "DELETE", secretsPath+"/"+signingKey, "")
		}, "widget_secret_deleted"},
		{"POST " + own + "/mailboxes", func() {
			mb = ada.want(201, "POST", own+"/mailboxes", `{"name":"Support","address":"support@example.com"}`).at("id").(string)
		}, "mailbox_added support@example.com"},
		{"PUT " + own + "/mailboxes/{id}", func() {
			ada.want(200, "PUT", own+"/mailboxes/"+mb, `{"name":"Help Desk","address":"support@example.com"}`)
		}, "mailbox_changed support@example.com; name: Support > Help Desk"},
		{"POST " + own + "/mailboxes/{id}/rotate-token", func() {
			ada.want(200, "POST", own+"/mailboxes/"+mb+"/rotate-token", "")
		}, "mailbox_changed support@example.com; ingest_token: rotated > new"},
		{"DELETE " + own + "/mailboxes/{id}", func() {
			ada.want(204, "DELETE", own+"/mailboxes/"+mb, "")
		}, "mailbox_deleted support@example.com"},
		{"GET " + own + "/contacts/{id}/export", func() { ada.export(rosa, "notes=true") }, "contact_exported Rosa; notes: - > true"},
		{"DELETE /contacts/{contact_id}", func() { ada.want(200, "DELETE", "/contacts/"+rosa, "") }, "contact_deleted; merged: " + lead + " > -"},
	} {
		before := s.entries()
		c.do()
		equal(t, c.operation, ada.newest(), c.want)
		equal(t, c.operation+", entries", s.entries(), before+1)
		equal(t, c.operation+", by", ada.want(200, "GET", logPath, "").at("entries", 0, "person", "name"), "Ada Bello")
		done[c.operation] = true
	}
	ada.want(200, "PUT", peoplePath+"/2", `{"name":"Mei","administrator":true,"active":true,"role":null}`)
	ada.want(204, "DELETE", rolesPath+"/"+role, "")
	equal(t, "role deleted", ada.newest(), "role_deleted Helper")
	done["DELETE "+own+"/roles/{id}"] = true
	// Visitors come and go without an entry. Only signing in with a visitor's secret writes one, as a merge.
	quiet := s.entries()
	s.visit(204, "OPTIONS", "", "")
	visitor := s.visit(201, "POST", "", "").at("secret").(string)
	s.visit(204, "DELETE", visitor, "")
	visitor = s.visit(201, "POST", "", "").at("secret").(string)
	v := s.chatter(visitor)
	for _, route := range []string{awayPath, addressPath, unreadPath, visitorLive, chatsPath + "/{id}/typing", chatsPath, chatsPath + "/{id}", chatsPath + "/{id}/messages", chatsPath + "/{id}/seen", filePath + "{id}"} {
		equal(t, "preflight", v.ask("OPTIONS", strings.Replace(route, "{id}", "1", 1), "").Code, 204)
		done["OPTIONS "+route] = true
	}
	s.chatter("").chat(200, awayPath, "")
	v.chat(204, addressPath, typedBody)
	done["POST "+addressPath] = true
	chatPath := chatsPath + "/" + v.startChat()
	message := v.chat(201, chatPath+"/messages", firstBody).at("message", "id")
	v.chat(204, chatPath+"/seen", fmt.Sprintf(`{"message":%q}`, message))
	v.chat(204, chatPath+"/typing", `{"typing":true}`)
	v.listenVisitor()
	done["GET "+visitorLive] = true
	done["POST "+chatsPath+"/{id}/typing"] = true
	done["POST "+chatsPath] = true
	done["POST "+chatsPath+"/{id}/messages"] = true
	done["POST "+chatsPath+"/{id}/seen"] = true
	jwt := s.widgetToken(`"user_id":"log"`)
	s.visit(200, "POST", jwt, "")
	equal(t, "visitors, entries", s.entries(), quiet)
	s.visit(200, "POST", jwt, fmt.Sprintf(`{"visitor":%q}`, visitor))
	equal(t, "visitor signs in, entries", s.entries(), quiet+1)
	merge := ada.want(200, "GET", logPath, "")
	equal(t, "visitor signs in", merge.at("entries", 0, "action"), "contact_merged")
	equal(t, "visitor signs in, source", merge.at("entries", 0, "source"), "server")
	for _, secret := range []string{visitor, jwt} {
		if strings.Contains(fmt.Sprint(merge.body), secret) {
			t.Error("the log has a visitor's secret or token")
		}
	}
	for _, method := range []string{"OPTIONS", "POST", "DELETE"} {
		done[method+" "+visitorPath] = true
	}
	for _, operation := range declared(t) {
		if strings.HasPrefix(operation, "GET ") || done[operation] || slices.Contains(unlogged, operation) {
			continue
		}
		t.Errorf("%s: say in this test whether it writes to the log", operation)
	}

	// Nothing changed or it was refused: no entry.
	before := s.entries()
	ada.want(200, "PUT", peoplePath+"/2", `{"name":"Mei","administrator":true,"active":true,"role":null}`)
	ada.want(200, "PUT", retentionPath, `{"days":365}`)
	ada.want(404, "DELETE", "/contacts/"+rosa, "")
	ada.want(404, "DELETE", "/conversations/"+other, "")
	ada.want(404, "DELETE", teamsPath+"/"+team, "")
	ada.want(404, "GET", own+"/contacts/"+rosa+"/export", "")
	ada.want(409, "POST", peoplePath, `{"name":"Kim","email":"kim@example.com","administrator":true}`)
	equal(t, "entries", s.entries(), before)

	// Neither names of customers nor secrets are in it.
	var all string
	if err := s.db.QueryRow(t.Context(), "SELECT string_agg(l::text, ' ') FROM log l").Scan(&all); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Rosa", "rosa@", "Quentin", "lake", "secret text", "greetwell_", "gw_in_"} {
		if strings.Contains(all, secret) {
			t.Errorf("the log has %q", secret)
		}
	}
	for _, sql := range []string{"UPDATE log SET person = 2", "DELETE FROM log", "TRUNCATE log"} {
		if _, err := s.db.Exec(t.Context(), sql); err == nil {
			t.Errorf("%s worked", sql)
		}
	}
}

func TestLogShowsWhoEndedTokens(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	s.role(ada, "all", "delete_conversations", "see_contacts")
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "Hello")
	program := s.withToken("mei@example.com", mei.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string))
	program.want(200, "DELETE", "/conversations/"+id, "")
	r := as[logPage](ada.want(200, "GET", logPath, ""))
	equal(t, "source", r.at("entries", 0, "source"), "token")
	equal(t, "token", r.at("entries", 0, "token"), "Script")
	equal(t, "person", r.at("entries", 0, "person", "name"), "Mei Tanaka")
	ada.want(200, "PUT", peoplePath+"/2", `{"name":"Mei Tanaka","administrator":true,"active":false,"role":null}`)
	equal(t, "the token went too", ada.newest(), "token_deleted Script; owner: Mei Tanaka > -")

	for query, want := range map[string]int{"person=2": 2, "kind=data": 1, "kind=settings": 0, "kind=access&person=2": 1, "from=99999999999": 0, "to=5": 0} {
		equal(t, query, len(ada.want(200, "GET", logPath+"?"+query, "").at("entries").([]any)), want)
	}
	for _, query := range []string{"person=x", "kind=all", "from=x", "to=-1", "cursor=x", "page=2"} {
		ada.want(400, "GET", logPath+"?"+query, "")
	}
	s.exec("INSERT INTO log (source, action) SELECT 'server', 'contact_deleted' FROM generate_series(1, 60)")
	seen, address := map[any]bool{}, logPath
	for {
		r := as[logPage](ada.want(200, "GET", address, ""))
		for i := range r.at("entries").([]any) {
			seen[r.at("entries", i, "id")] = true
		}
		next, more := r.at("next").(string)
		if !more {
			break
		}
		address = next
	}
	equal(t, "each once", len(seen), s.entries())
}

func TestOnlyAdministratorsSeeTheLogAndTheSetting(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	s.role(ada, "all", "see_contacts", "write_contacts", "delete_contacts", "export_contacts")
	token := s.withToken("ada@example.com", ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string))
	for _, c := range []*client{mei, token} {
		c.want(403, "GET", logPath, "")
		c.want(403, "GET", retentionPath, "")
		c.want(403, "PUT", retentionPath, `{"days":30}`)
		c.want(403, "GET", retentionPath+"/preview?days=30", "")
	}
}

// export returns the files of an export.
func (c *client) export(contact, query string) map[string]string {
	t := c.site.t
	t.Helper()
	res := c.startExport(contact, query)
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("export = %d, %v, %s", res.StatusCode, err, data)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range archive.File {
		if f.Name != path.Clean(f.Name) || path.IsAbs(f.Name) || strings.HasPrefix(f.Name, "..") || strings.ContainsAny(f.Name, `\:*?"<>|`) || files[f.Name] != "" {
			t.Errorf("a file is called %q", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(content)
	}
	return files
}

func (c *client) startExport(contact, query string) *http.Response {
	t := c.site.t
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", c.site.url+own+"/contacts/"+contact+"/export?"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func everything(files map[string]string) string {
	var b strings.Builder
	for name, content := range files {
		b.WriteString(name + "\n" + content + "\n")
	}
	return b.String()
}

func TestExport(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa, kim := ada.contact(`{"email":"rosa@example.com","name":"Rosa <script>alert(1)</script>"}`), ada.contact(`{"email":"kim@example.com","name":"Kim Other"}`)
	firm := ada.company("lake")
	ada.attach(rosa, firm)
	id := ada.begin(rosa, "My parcel <b>is late</b> &lt;script&gt;alert(2)&lt;/script&gt;")
	ada.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"It comes today","attachment_files":[{"name":"../../etc/pass<wd>.txt","content_type":"text/plain","data":"bGFiZWw="},{"name":"../../etc/pass<wd>.txt","content_type":"text/plain","data":"c2Vjb25k"}]}`)
	ada.talk(200, id, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"PRIVATE text","attachment_files":[{"name":"PRIVATE.txt","content_type":"text/plain","data":"UFJJVkFURQ=="}]}`)
	ada.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"2","body":"PRIVATE assignment"}`)
	ada.want(200, "PUT", "/conversations/"+id, `{"title":"PRIVATE title"}`)
	ada.want(200, "POST", "/contacts/"+rosa+"/notes", `{"body":"PRIVATE about Rosa"}`)
	ada.talk(200, id, "customers", fmt.Sprintf(`{"admin_id":"1","customer":{"intercom_user_id":%q}}`, kim))
	ada.writes(id, kim, "OTHERS secret")
	ada.begin(kim, "OTHERS own")
	// A reply that opens the conversation again is a part of another kind. It can be only a file.
	for i, who := range []string{kim, rosa} {
		ada.talk(200, id, "parts", `{"message_type":"close","type":"admin","admin_id":"1"}`)
		ada.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"attachment_files":[{"name":%q,"content_type":"text/plain","data":"b25seQ=="}]}`, who, []string{"OTHERS.txt", "only.txt"}[i]))
	}

	files := ada.export(rosa, "language=de")
	all := everything(files)
	for _, want := range []string{"rosa@example.com", "lake", "My parcel is late", "It comes today", "label", "second"} {
		if !strings.Contains(all, want) {
			t.Errorf("the export has no %q", want)
		}
	}
	for _, wrong := range []string{"PRIVATE", "OTHERS", "Kim", "kim@"} {
		if strings.Contains(all, wrong) {
			t.Errorf("the export has %q", wrong)
		}
	}
	if len(files) != 6 {
		t.Errorf("the export has %d files", len(files))
	}
	if page := files["conversations.html"]; strings.Contains(page, "<script") || !strings.Contains(page, `lang="de"`) || !strings.Contains(page, "default-src 'none'") {
		t.Errorf("the page is %s", page)
	}
	var who struct{ PrivateNotesLeftOut int }
	if err := json.Unmarshal([]byte(files["contact.json"]), &who); err != nil {
		t.Fatal(err)
	}
	equal(t, "left out", who.PrivateNotesLeftOut, 3)
	var talks []struct {
		MessagesOfOthersLeftOut int
		Messages                []struct {
			From, Text string
			Files      []struct{ Path string }
		}
	}
	if err := json.Unmarshal([]byte(files["conversations.json"]), &talks); err != nil {
		t.Fatal(err)
	}
	equal(t, "conversations", len(talks), 1)
	equal(t, "of others", talks[0].MessagesOfOthersLeftOut, 2)
	equal(t, "messages", len(talks[0].Messages), 3)
	equal(t, "only a file", files[talks[0].Messages[2].Files[0].Path], "only")
	equal(t, "from", talks[0].Messages[0].From+talks[0].Messages[1].From, "customerteam")
	for i, want := range []string{"label", "second"} {
		equal(t, "file", files[talks[0].Messages[1].Files[i].Path], want)
	}

	files = ada.export(rosa, "notes=true")
	for name, content := range files {
		if strings.Contains(name+content, "PRIVATE") && !strings.HasPrefix(name, "private/") {
			t.Errorf("%s has a private text", name)
		}
	}
	for _, want := range []string{"PRIVATE text", "PRIVATE assignment", "PRIVATE about Rosa"} {
		if !strings.Contains(files["private/notes.json"], want) {
			t.Errorf("the notes have no %q", want)
		}
	}
	if strings.Contains(everything(files), "OTHERS") {
		t.Error("the export has messages of others")
	}

	// Once out of the conversation, only what they wrote is theirs.
	ada.want(200, "DELETE", "/conversations/"+id+"/customers/"+rosa, `{"admin_id":"1"}`)
	all = everything(ada.export(rosa, ""))
	if !strings.Contains(all, "My parcel is late") || strings.Contains(all, "It comes today") {
		t.Error("after leaving, the export isn't only what they wrote")
	}
	// Someone without any conversation.
	equal(t, "none", ada.export(ada.contact(`{"email":"x@example.com"}`), "")["conversations.json"], "[]")
}

func TestWhoMayExport(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	address := own + "/contacts/" + rosa + "/export"
	s.role(ada, "all", "see_contacts", "write_contacts", "delete_contacts")
	mei.want(403, "GET", address, "")
	for _, conversations := range []string{"team", "own", "none"} {
		ada.want(400, "POST", rolesPath, fmt.Sprintf(`{"name":"x","conversations":%q,"permissions":["see_contacts","export_contacts"]}`, conversations))
	}
	ada.want(400, "POST", rolesPath, `{"name":"x","conversations":"all","permissions":["export_contacts"]}`)
	s.role(ada, "all", "see_contacts", "export_contacts")
	if len(mei.export(rosa, "")) != 3 {
		t.Error("someone who may export can't")
	}
	// Whatever is in the database, nobody exports what they can't see.
	s.exec("UPDATE roles SET conversations = 'team' WHERE 'export_contacts' = ANY (permissions)")
	mei.want(403, "GET", address, "")
	for _, query := range []string{"notes=x", "language=xx", "all=true"} {
		ada.want(400, "GET", address+"?"+query, "")
	}
}

func TestDeletingAContactLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa, kim := ada.contact(`{"email":"zebra@example.com","name":"Zebra Zebra","phone":"+15550142"}`), ada.contact(`{"email":"kim@example.com","name":"Kim"}`)
	ada.want(200, "POST", "/contacts/"+rosa+"/notes", `{"body":"zebra note"}`)
	ada.begin(rosa, "zebra alone")
	shared, left := ada.begin(rosa, "zebra first"), ada.begin(kim, "Kim's")
	add := func(id, who string) {
		ada.talk(200, id, "customers", fmt.Sprintf(`{"admin_id":"1","customer":{"intercom_user_id":%q}}`, who))
	}
	add(shared, kim)
	add(left, rosa)
	ada.writes(shared, kim, "Kim stays")
	ada.talk(200, shared, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","intercom_user_id":%q,"body":"zebra again","attachment_files":[{"name":"zebra.txt","content_type":"text/plain","data":"emVicmE="}]}`, rosa))
	ada.writes(left, rosa, "zebra visited")
	// Something redacted before leaves nothing either, not even which answer they chose.
	ada.talk(200, shared, "reply", `{"message_type":"quick_reply","type":"admin","admin_id":"1","reply_options":[{"text":"Yes","uuid":"zebra-choice"}]}`)
	c := ada.talk(200, shared, "reply", fmt.Sprintf(`{"message_type":"quick_reply","type":"user","intercom_user_id":%q,"reply_options":[{"text":"Yes","uuid":"zebra-choice"}]}`, rosa))
	parts := c.at("conversation_parts", "conversation_parts").([]any)
	chosen := fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, shared, parts[len(parts)-1].(map[string]any)["id"])
	before := s.entries()
	ada.want(200, "POST", "/conversations/redact", chosen)
	ada.want(200, "POST", "/conversations/redact", chosen)
	equal(t, "entries for redacting twice", s.entries(), before+1)
	// The offer is what the team wrote, and stays.
	s.exec("UPDATE conversation_parts SET options = NULL WHERE author_type = 'admin'")
	ada.want(200, "DELETE", "/conversations/"+left+"/customers/"+rosa, `{"admin_id":"1"}`)
	r := ada.want(200, "GET", own+"/contacts/"+rosa+"/deletion", "")
	equal(t, "goes", r.at("conversations"), 1.0)
	equal(t, "shared", r.at("shared"), 2.0)
	ada.want(200, "DELETE", "/contacts/"+rosa, "")
	ada.want(404, "GET", own+"/contacts/"+rosa+"/deletion", "")

	// Look through every table for the name, and for the id where it shouldn't be.
	rows, err := s.db.Query(t.Context(), "SELECT table_name::text FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		var names, ids int
		if err := s.db.QueryRow(t.Context(), "SELECT count(*) FILTER (WHERE x::text ~* 'zebra|5550142|7a65627261'), count(*) FILTER (WHERE x::text LIKE '%'||$1||'%') FROM "+pgx.Identifier{table}.Sanitize()+" x", rosa).Scan(&names, &ids); err != nil {
			t.Fatal(err)
		}
		if names > 0 || ids > 0 && table != "log" {
			t.Errorf("%s still has something of the contact", table)
		}
	}
	text := fmt.Sprint(ada.want(200, "GET", "/conversations/"+shared, "").body)
	if !strings.Contains(text, "Kim stays") || !strings.Contains(text, "redacted:true") {
		t.Errorf("the shared conversation is %s", text)
	}
	same(t, "search", ada.find("zebra"))
	same(t, "search for the others", ada.find("kim stays"), shared)
}

// output keeps what the server writes. Tests run at the same time, so it holds a lock.
type output struct {
	sync.Mutex
	strings.Builder
}

func (o *output) Write(p []byte) (int, error) {
	o.Lock()
	defer o.Unlock()
	return o.Builder.Write(p)
}

// Whoever restores a backup needs the ids of all that would come back, also of those that were
// merged when the backup was older.
func TestDeletedIdsAreInTheOutput(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	first, second, rosa := ada.contact(`{"role":"lead"}`), ada.contact(`{"role":"lead"}`), ada.contact(`{"email":"rosa@example.com"}`)
	for _, lead := range []string{first, second} {
		ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa))
	}
	var out output
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	ada.want(200, "DELETE", "/contacts/"+rosa, "")
	out.Lock()
	defer out.Unlock()
	for _, id := range []string{first, second, rosa} {
		if !strings.Contains(out.String(), `msg="a contact was deleted" contact=`+id) {
			t.Errorf("%s isn't in %s", id, out.String())
		}
	}
}

func TestRetention(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	clean := func() {
		t.Helper()
		if err := retention.Clean(t.Context(), s.db); err != nil {
			t.Fatal(err)
		}
	}
	there := func() (ids []string) {
		t.Helper()
		if err := s.db.QueryRow(t.Context(), "SELECT array_agg(id::text ORDER BY id) FROM conversations").Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	at := func(days string, state string) string {
		id := ada.begin(rosa, "x")
		s.exec("UPDATE conversations SET state = $2, snoozed_until = CASE WHEN $2 = 'snoozed' THEN now() END, active_at = now() - $3::interval WHERE id = $1::text::bigint", id, state, days)
		return id
	}
	old, young := at("30 days 1 minute", "closed"), at("29 days 23 hours", "closed")
	open, snoozed := at("900 days", "open"), at("900 days", "snoozed")
	r := as[api.Retention](ada.want(200, "GET", retentionPath, ""))
	equal(t, "at first", r.at("days"), nil)
	clean()
	same(t, "for ever", there(), old, young, open, snoozed)
	for _, body := range []string{`{"days":29}`, `{"days":3651}`, `{"days":"30"}`, `{"days":0}`} {
		ada.want(400, "PUT", retentionPath, body)
	}
	for _, query := range []string{"", "?days=29", "?days=x"} {
		ada.want(400, "GET", retentionPath+"/preview"+query, "")
	}
	equal(t, "preview", ada.want(200, "GET", retentionPath+"/preview?days=30", "").at("conversations"), 1.0)
	r = as[api.Retention](ada.want(200, "PUT", retentionPath, `{"days":30}`))
	if r.at("starts") == nil {
		t.Error("it doesn't say when it starts")
	}
	clean()
	same(t, "on the first day", there(), old, young, open, snoozed)
	s.exec("UPDATE retention SET changed_at = now() - interval '24 hours 1 second'")
	equal(t, "started", ada.want(200, "GET", retentionPath, "").at("starts"), nil)
	clean()
	same(t, "afterwards", there(), young, open, snoozed)
	r = as[logPage](ada.want(200, "GET", logPath, ""))
	equal(t, "entry", r.at("entries", 0, "action"), "conversations_expired")
	equal(t, "how many", r.at("entries", 0, "count"), 1.0)
	equal(t, "by", r.at("entries", 0, "source"), "server")

	// More than one step, by two servers at once, in one entry on the next day.
	s.exec("INSERT INTO conversations (delivered_as, state, active_at) SELECT 'customer_initiated', 'closed', now() - interval '40 days' FROM generate_series(1, 250)")
	before := s.entries()
	failed := make(chan error, 1)
	go func() { failed <- retention.Clean(t.Context(), s.db) }()
	clean()
	if err := <-failed; err != nil {
		t.Fatal(err)
	}
	clean()
	same(t, "many", there(), young, open, snoozed)
	equal(t, "not twice a day", s.entries(), before)
	s.exec("UPDATE retention SET logged_at = now() - interval '25 hours'")
	clean()
	r = as[logPage](ada.want(200, "GET", logPath, ""))
	equal(t, "together", r.at("entries", 0, "count"), 250.0)

	// Old entries go too.
	s.exec("INSERT INTO log (source, action, at) VALUES ('server', 'contact_deleted', now() - interval '2 years 1 day')")
	before = s.entries()
	clean()
	equal(t, "old entries", s.entries(), before-1)
}

func TestRetentionSparesWhoWritesNow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id := ada.begin(ada.contact(`{"email":"rosa@example.com"}`), "x")
	s.exec("UPDATE conversations SET state = 'closed', active_at = now() - interval '40 days'")
	s.exec("UPDATE retention SET days = 30, changed_at = now() - interval '2 days'")
	// A customer's message holds the lock. The job doesn't wait for it.
	if err := pgx.BeginFunc(t.Context(), s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "UPDATE conversations SET active_at = now(), state = 'open'"); err != nil {
			return err
		}
		return retention.Clean(t.Context(), s.db)
	}); err != nil {
		t.Fatal(err)
	}
	if err := retention.Clean(t.Context(), s.db); err != nil {
		t.Fatal(err)
	}
	ada.want(200, "GET", "/conversations/"+id, "")
}

// The list for restoring has who was deleted, and who was merged into them. Reading it deletes
// them in the backup, where a merged lead is still a contact of its own.
func TestDeletedContactsGoAgain(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	lead, rosa := ada.contact(`{"role":"lead"}`), ada.contact(`{"email":"rosa@example.com"}`)
	otherLead, kim := ada.contact(`{"role":"lead"}`), ada.contact(`{"email":"kim@example.com"}`)
	ada.begin(rosa, "Hello")
	for from, into := range map[string]string{lead: rosa, otherLead: kim} {
		ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, from, into))
	}
	// Someone else was merged into a user who became a lead, and went into Rosa too.
	early, middle := ada.contact(`{"role":"lead"}`), ada.contact(`{"email":"r.diaz@example.com"}`)
	ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, early, middle))
	ada.want(200, "PUT", "/contacts/"+middle, `{"role":"lead"}`)
	ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, middle, rosa))
	// After two years the log forgets the merges.
	if _, err := s.db.Exec(t.Context(), "ALTER TABLE log DISABLE TRIGGER keep_log; DELETE FROM log WHERE action = 'contact_merged'; ALTER TABLE log ENABLE TRIGGER keep_log"); err != nil {
		t.Fatal(err)
	}
	ada.want(200, "DELETE", "/contacts/"+rosa, "")
	rows, err := s.db.Query(t.Context(), "SELECT id FROM deleted_contacts")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	want := []string{lead, rosa, early, middle}
	slices.Sort(want)
	same(t, "list", ids, want...)

	before := s.entries()
	for _, bad := range []string{kim + "\nnot an id", kim + "\n" + kim[:20], strings.ToUpper(kim) + "x"} {
		if _, _, err := contacts.DeleteAll(t.Context(), s.db, strings.NewReader(bad)); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	ada.want(200, "GET", "/contacts/"+kim, "")
	deleted, all, err := contacts.DeleteAll(t.Context(), s.db, strings.NewReader(rosa+"\r\n\n"+kim+"\n# 2 contacts\n"))
	if err != nil || deleted != 1 || all != 2 {
		t.Errorf("deleted %d of %d, %v", deleted, all, err)
	}
	ada.want(404, "GET", "/contacts/"+kim, "")
	equal(t, "entries", s.entries(), before+1)
	equal(t, "by", ada.want(200, "GET", logPath, "").at("entries", 0, "source"), "command")
}
