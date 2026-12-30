package server

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/conversations"
)

// begin starts a conversation in the name of a contact.
func (c *client) begin(contact, body string) string {
	c.site.t.Helper()
	return as[api.Message](c.want(200, "POST", "/conversations", fmt.Sprintf(`{"from":{"type":"user","id":%q},"body":%q}`, contact, body))).at("conversation_id").(string)
}

func (c *client) talk(status int, id, action, body string) reply {
	c.site.t.Helper()
	r := c.want(status, "POST", "/conversations/"+id+"/"+action, body)
	if status == 200 {
		return as[api.Conversation](r)
	}
	return as[api.ErrorList](r)
}

// kinds lists what happened in a conversation.
func (r reply) kinds() []string {
	r.t.Helper()
	out := []string{}
	for _, one := range r.at("conversation_parts", "conversation_parts").([]any) {
		out = append(out, one.(map[string]any)["part_type"].(string))
	}
	equal(r.t, "total_count", r.at("conversation_parts", "total_count"), float64(len(out)))
	return out
}

func (r reply) part(i int, path ...any) any {
	r.t.Helper()
	return r.at(append([]any{"conversation_parts", "conversation_parts", i}, path...)...)
}

// seen is what customers may see of all conversations.
func (s *site) seen() string {
	s.t.Helper()
	var all string
	if err := s.db.QueryRow(s.t.Context(), "SELECT coalesce(string_agg(to_jsonb(p)::text, E'\n' ORDER BY id), '') FROM customer_parts p").Scan(&all); err != nil {
		s.t.Fatal(err)
	}
	return all
}

func TestConversation(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com","name":"Rosa","external_id":"r-1"}`)

	id := mei.begin(rosa, `Hi <b onclick="x()">there</b><script>alert(1)</script>`)
	c := as[api.Conversation](mei.want(200, "GET", "/conversations/"+id, ""))
	equal(t, "body", c.at("source", "body"), "<p>Hi <b>there</b></p>")
	equal(t, "delivered_as", c.at("source", "delivered_as"), "customer_initiated")
	equal(t, "author", c.at("source", "author", "id"), rosa)
	equal(t, "contact", c.at("contacts", "contacts", 0, "external_id"), "r-1")
	equal(t, "state", c.at("state"), "open")
	equal(t, "read", c.at("read"), false)
	since := c.at("waiting_since")
	if since == nil {
		t.Error("nobody waits")
	}
	equal(t, "plain text", mei.want(200, "GET", "/conversations/"+id+"?display_as=plaintext", "").at("source", "body"), "Hi there")

	c = mei.talk(200, id, "reply", `{"message_type":"comment","type":"user","user_id":"r-1","body":"Hello?"}`)
	equal(t, "still waiting since", c.at("waiting_since"), since)
	c = mei.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":2,"body":"Hi Rosa"}`)
	equal(t, "waiting after an answer", c.at("waiting_since"), nil)
	equal(t, "read after an answer", c.at("read"), true)
	equal(t, "answered by", c.part(1, "author", "name"), "Mei Tanaka")
	equal(t, "teammates", c.at("teammates", "teammates", 0, "id"), "2")

	c = mei.talk(200, id, "parts", `{"message_type":"close","type":"admin","admin_id":"2","body":"Bye"}`)
	equal(t, "closed", c.at("state"), "closed")
	equal(t, "closed is open", c.at("open"), false)
	equal(t, "assigned by closing with a text", c.at("admin_assignee_id"), 2.0)
	mei.talk(200, id, "parts", `{"message_type":"close","type":"admin","admin_id":"2"}`)

	c = mei.talk(200, "last", "reply", `{"message_type":"comment","type":"user","email":"ROSA@example.com","body":"One more thing"}`)
	equal(t, "open again", c.at("state"), "open")
	same(t, "parts", c.kinds(), "comment", "comment", "close", "open")
	equal(t, "text of the part that opens", c.part(3, "body"), "<p>One more thing</p>")

	c = mei.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":"1","body":"Yours"}`)
	equal(t, "assignee", c.at("admin_assignee_id"), 1.0)
	equal(t, "assigned to", c.part(4, "assigned_to", "id"), "1")
	c = mei.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":0}`)
	equal(t, "no assignee", c.at("admin_assignee_id"), nil)
	mei.talk(200, id, "parts", `{"message_type":"close","type":"admin","admin_id":"2"}`)
	c = mei.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":2}`)
	same(t, "parts", c.kinds(), "comment", "comment", "close", "open", "assignment", "assignment", "close", "assign_and_reopen")

	r := as[api.Conversation](mei.want(200, "PUT", "/conversations/"+id, `{"title":"Late parcel","read":true}`))
	equal(t, "title", r.at("title"), "Late parcel")
	mei.want(400, "PUT", "/conversations/"+id, `{"custom_attributes":{"x":1}}`)

	mei.want(403, "DELETE", "/conversations/"+id, "")
	ada := s.signIn("ada@example.com")
	as[api.ConversationDeleted](ada.want(200, "DELETE", "/conversations/"+id, ""))
	mei.want(404, "GET", "/conversations/"+id, "")
	ada.want(404, "DELETE", "/conversations/"+id, "")
	mei.want(404, "GET", "/conversations/x", "")
}

func TestNotesStayPrivate(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com"}`)
	lead := mei.contact(`{"role":"lead","email":"rosa@example.com"}`)
	id := mei.begin(lead, "Hello")
	file := base64.StdEncoding.EncodeToString([]byte("SECRET"))
	before := mei.want(200, "GET", "/conversations/"+id, "")
	c := mei.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"note","type":"admin","admin_id":"2","body":"SECRET note","attachment_files":[{"name":"SECRET.txt","content_type":"text/plain","data":%q}]}`, file))
	for _, field := range []string{"state", "waiting_since", "read"} {
		equal(t, field+" after a note", c.at(field), before.at(field))
	}
	mei.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"2","assignee_id":"1","body":"SECRET assignment"}`)
	mei.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"2","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	mei.talk(200, id, "parts", `{"message_type":"open","admin_id":"2"}`)
	mei.want(200, "PUT", "/conversations/"+id, `{"title":"SECRET title"}`)
	c = mei.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"2","body":"All good"}`)
	mei.talk(200, id, "parts", `{"message_type":"close","type":"admin","admin_id":"2","body":"Bye"}`)
	as[api.Contact](mei.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa)))
	ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, c.part(0, "id")))

	seen := s.seen()
	if strings.Contains(seen, "SECRET") || strings.Contains(seen, "example.com") || strings.Contains(seen, "note") {
		t.Errorf("customers see %s", seen)
	}
	equal(t, "what customers see", strings.Count(seen, "\n")+1, 3) // Hello, All good, Bye
	var files int
	if err := s.db.QueryRow(t.Context(), "SELECT count(*) FROM customer_files").Scan(&files); err != nil || files != 0 {
		t.Errorf("customers see %d files, %v", files, err)
	}
	// The database refuses it too, whatever the code does.
	for _, sql := range []string{"UPDATE conversation_parts SET public = true WHERE kind = 'note'", "UPDATE conversation_parts SET kind = 'comment' WHERE kind = 'note'", "UPDATE conversation_parts SET public = true WHERE kind = 'assignment'",
		"INSERT INTO conversation_parts (conversation_id, kind, public, author_type, state) SELECT id, 'note', true, 'admin', 'open' FROM conversations"} {
		if _, err := s.db.Exec(t.Context(), sql); err == nil {
			t.Errorf("the database allowed %s", sql)
		}
	}
	mei.talk(400, id, "reply", fmt.Sprintf(`{"message_type":"note","type":"user","intercom_user_id":%q,"body":"x"}`, rosa))
}

func TestConversationsRefuse(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa, tom := mei.contact(`{"email":"rosa@example.com"}`), mei.contact(`{"email":"tom@example.com"}`)
	id := mei.begin(rosa, "Hello")

	out := s.anonymous()
	for _, r := range [][2]string{{"GET", ""}, {"POST", ""}, {"POST", "/search"}, {"POST", "/redact"}, {"GET", "/" + id}, {"PUT", "/" + id}, {"DELETE", "/" + id}, {"POST", "/" + id + "/reply"}, {"POST", "/" + id + "/parts"}, {"POST", "/" + id + "/customers"}, {"DELETE", "/" + id + "/customers/" + rosa}} {
		as[api.ErrorList](out.want(401, r[0], "/conversations"+r[1], "{}"))
	}
	as[api.ErrorList](out.want(401, "POST", "/messages", "{}"))

	for _, body := range []string{`{}`, `{"message_type":"comment","type":"admin","admin_id":"2"}`, `{"message_type":"comment","type":"admin","admin_id":"2","body":"<script>x</script>"}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","body":"x","email":"rosa@example.com"}`, `{"message_type":"comment","type":"user","body":"x"}`,
		`{"message_type":"comment","type":"user","email":"rosa@example.com","admin_id":"2","body":"x"}`, `{"message_type":"shout","type":"admin","admin_id":"2","body":"x"}`,
		`{"message_type":"quick_reply","type":"admin","admin_id":"2","body":"x"}`, `{"message_type":"comment","type":"admin","admin_id":"2","body":"x","reply_options":[{"text":"a","uuid":"b"}]}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","body":"x","created_at":99999999999}`, `{"message_type":"comment","type":"admin","admin_id":"2","body":"x","skip":1}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","body":"` + strings.Repeat("x", 100_001) + `"}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","attachment_files":[{"name":"a","content_type":"b","data":"?"}]}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","attachment_urls":["http://127.0.0.1/a.png"]}`,
		`{"message_type":"comment","type":"admin","admin_id":"2","attachment_urls":["` + strings.Repeat(`a","`, 10) + `a"]}`} {
		mei.talk(400, id, "reply", body)
	}
	// Tom isn't in this conversation, and Mei isn't Ada.
	mei.talk(404, id, "reply", `{"message_type":"comment","type":"user","email":"tom@example.com","body":"x"}`)
	mei.talk(404, "last", "reply", `{"message_type":"comment","type":"user","email":"tom@example.com","body":"x"}`)
	mei.talk(403, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"x"}`)
	mei.talk(403, id, "parts", `{"message_type":"close","type":"admin","admin_id":"1"}`)
	mei.talk(404, "999", "reply", `{"message_type":"comment","type":"admin","admin_id":"2","body":"x"}`)
	s.signIn("ada@example.com").talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"2","body":"Written elsewhere","created_at":1700000000}`)

	for _, body := range []string{`{"message_type":"assignment","admin_id":"2"}`, `{"message_type":"assignment","admin_id":"2","assignee_id":"99"}`, `{"message_type":"assignment","type":"team","admin_id":"2","assignee_id":"5"}`,
		`{"message_type":"snoozed","admin_id":"2"}`, `{"message_type":"snoozed","admin_id":"2","snoozed_until":1}`, `{"message_type":"close","admin_id":"2","snoozed_until":1}`, `{"message_type":"open","admin_id":"2","body":"x"}`, `{"message_type":"x","admin_id":"2"}`} {
		mei.talk(400, id, "parts", body)
	}

	mei.want(200, "POST", "/contacts/"+tom+"/block", "")
	mei.want(403, "POST", "/conversations", fmt.Sprintf(`{"from":{"type":"user","id":%q},"body":"x"}`, tom))
	mei.want(404, "POST", "/conversations", `{"from":{"type":"user","id":"none"},"body":"x"}`)
	mei.want(400, "POST", "/conversations", fmt.Sprintf(`{"from":{"type":"admin","id":%q},"body":"x"}`, rosa))
	mei.want(400, "POST", "/conversations", fmt.Sprintf(`{"from":{"type":"user","id":%q},"body":" "}`, rosa))
}

func TestMessages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com"}`)
	send := func(status int, more string) reply {
		t.Helper()
		return mei.want(status, "POST", "/messages", fmt.Sprintf(`{"message_type":"in_app","body":"Welcome","from":{"type":"admin","id":2},"to":{"type":"user","id":%q}%s}`, rosa, more))
	}
	id := as[api.Message](send(200, "")).at("conversation_id").(string)
	c := as[api.Conversation](mei.want(200, "GET", "/conversations/"+id, ""))
	equal(t, "delivered_as", c.at("source", "delivered_as"), "admin_initiated")
	equal(t, "state", c.at("state"), "closed")
	equal(t, "first reply", c.at("first_contact_reply"), nil)
	c = mei.talk(200, id, "reply", `{"message_type":"comment","type":"user","email":"rosa@example.com","body":"Thanks"}`)
	equal(t, "state after an answer", c.at("state"), "open")
	id = send(200, `,"create_conversation_without_contact_reply":true`).at("conversation_id").(string)
	equal(t, "state", mei.want(200, "GET", "/conversations/"+id, "").at("state"), "open")

	send(400, `,"cc":[]`)
	send(400, `,"message_type":"email","subject":"Hi","template":"plain"`)
	send(403, `,"from":{"type":"admin","id":1}`)
	send(404, `,"to":{"type":"user","id":"none"}`)
}

func TestQuickReplies(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	id := mei.begin(mei.contact(`{"email":"rosa@example.com"}`), "Hello")
	c := mei.talk(200, id, "reply", `{"message_type":"quick_reply","type":"admin","admin_id":"2","reply_options":[{"text":"Yes <3","uuid":"a"},{"text":"No","uuid":"b"}]}`)
	equal(t, "offered", c.part(0, "metadata", "quick_reply_options", 1, "text"), "No")
	c = mei.talk(200, id, "reply", `{"message_type":"quick_reply","type":"user","email":"rosa@example.com","reply_options":[{"text":"Something else","uuid":"a"}]}`)
	equal(t, "chosen", c.part(1, "metadata", "quick_reply_uuid"), "a")
	equal(t, "text of the choice", c.part(1, "body"), "<p>Yes &lt;3</p>")
	mei.talk(400, id, "reply", `{"message_type":"quick_reply","type":"user","email":"rosa@example.com","reply_options":[{"text":"x","uuid":"c"}]}`)
}

// download returns the answer to GET and its body.
func (c *client) download(address string) (*http.Response, []byte) {
	c.site.t.Helper()
	req, err := http.NewRequestWithContext(c.site.t.Context(), "GET", address, nil)
	if err != nil {
		c.site.t.Fatal(err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.site.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		c.site.t.Fatal(err)
	}
	return res, data
}

func TestFilesAndRedacting(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	id := mei.begin(mei.contact(`{"email":"rosa@example.com"}`), "My password is SECRET")
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	page := "<script>alert(1)</script>"
	c := mei.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"comment","type":"user","email":"rosa@example.com","attachment_files":[{"name":"SECRET.png","content_type":"image/png","data":%q},{"name":"é.html","content_type":"text/html","data":%q}]}`,
		base64.StdEncoding.EncodeToString(picture.Bytes()), base64.StdEncoding.EncodeToString([]byte(page))))
	equal(t, "width", c.part(0, "attachments", 0, "width"), 3.0)
	address := c.part(0, "attachments", 0, "url").(string)
	res, data := mei.download(address)
	equal(t, "type", res.Header.Get("Content-Type"), "image/png")
	equal(t, "disposition", res.Header.Get("Content-Disposition"), "inline; filename=SECRET.png")
	equal(t, "same picture", bytes.Equal(data, picture.Bytes()), true)
	res, data = mei.download(c.part(0, "attachments", 1, "url").(string))
	equal(t, "page", string(data), page)
	equal(t, "page is downloaded", strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;"), true)
	equal(t, "nosniff", res.Header.Get("X-Content-Type-Options"), "nosniff")
	equal(t, "sandbox", strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox"), true)
	res, _ = s.anonymous().download(address)
	equal(t, "signed out", res.StatusCode, 401)

	redact := func(who *client, status int, kind, field string, part any) reply {
		t.Helper()
		return who.want(status, "POST", "/conversations/redact", fmt.Sprintf(`{"type":%q,"conversation_id":%q,%q:%q}`, kind, id, field, part))
	}
	source, part := c.at("source", "id"), c.part(0, "id")
	redact(mei, 403, "source", "source_id", source)
	equal(t, "missing", as[api.ErrorList](redact(ada, 404, "conversation_part", "conversation_part_id", "999")).at("errors", 0, "code"), "conversation_part_or_message_not_found")
	redact(ada, 404, "conversation_part", "conversation_part_id", source)
	redact(ada, 200, "source", "source_id", source)
	r := as[api.Conversation](redact(ada, 200, "conversation_part", "conversation_part_id", part))
	equal(t, "redacted", r.part(0, "redacted"), true)
	equal(t, "source redacted", r.at("source", "redacted"), true)
	if text := fmt.Sprint(r.body); strings.Contains(text, "SECRET") {
		t.Errorf("still there: %s", text)
	}
	res, _ = mei.download(address)
	equal(t, "redacted file", res.StatusCode, 404)
	mei.talk(200, id, "parts", `{"message_type":"close","admin_id":"2"}`)
	c = mei.talk(200, id, "parts", `{"message_type":"open","admin_id":"2"}`)
	equal(t, "nothing to redact", redact(ada, 400, "conversation_part", "conversation_part_id", c.part(1, "id")).at("errors", 0, "code"), "conversation_part_not_redactable")
}

func TestParticipants(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	rosa, tom := mei.contact(`{"email":"rosa@example.com","name":"Rosa"}`), mei.contact(`{"external_id":"t"}`)
	id := mei.begin(rosa, "Hello")
	mei.want(422, "DELETE", "/conversations/"+id+"/customers/"+rosa, `{"admin_id":"2"}`)
	mei.talk(200, id, "customers", `{"admin_id":"2","customer":{"user_id":"t"}}`)
	mei.talk(200, id, "customers", `{"admin_id":"2","customer":{"user_id":"t"}}`) // again
	mei.talk(404, id, "customers", `{"admin_id":"2","customer":{"user_id":"none"}}`)
	mei.talk(400, id, "customers", `{"admin_id":"2"}`)
	mei.talk(400, id, "customers", `{"admin_id":"2","customer":{"email":"nobody"}}`)
	c := mei.talk(200, id, "customers", `{"admin_id":"2","customer":{"email":"new@example.com","customer":{"user_id":"t"}}}`)
	same(t, "parts", c.kinds(), "participant_added", "participant_added")
	added := c.at("contacts", "contacts", 2, "id").(string)
	equal(t, "new contact", mei.want(200, "GET", "/contacts/"+added, "").at("role"), "lead")
	mei.talk(200, id, "reply", `{"message_type":"comment","type":"user","user_id":"t","body":"Me too"}`)
	c = as[api.Conversation](mei.want(200, "DELETE", "/conversations/"+id+"/customers/"+added, `{"admin_id":"2"}`))
	equal(t, "left", len(c.at("contacts", "contacts").([]any)), 2)
	mei.want(404, "DELETE", "/conversations/"+id+"/customers/"+added, `{"admin_id":"2"}`)

	// Rosa goes, and so does what they said. With Tom goes the rest.
	alone := mei.begin(rosa, "Only me")
	ada.want(200, "DELETE", "/contacts/"+rosa, "")
	mei.want(404, "GET", "/conversations/"+alone, "")
	c = as[api.Conversation](mei.want(200, "GET", "/conversations/"+id, ""))
	equal(t, "body", c.at("source", "body"), "")
	equal(t, "redacted", c.at("source", "redacted"), true)
	equal(t, "name", c.at("source", "author", "name"), nil)
	ada.want(200, "DELETE", "/contacts/"+tom, "")
	mei.want(404, "GET", "/conversations/"+id, "")
}

func TestMergeMovesConversations(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa, lead := mei.contact(`{"email":"rosa@example.com"}`), mei.contact(`{"role":"lead"}`)
	id, both := mei.begin(lead, "Hello"), mei.begin(lead, "Both")
	mei.talk(200, both, "customers", fmt.Sprintf(`{"admin_id":"2","customer":{"intercom_user_id":%q}}`, rosa))
	mei.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa))
	for _, one := range []string{id, both} {
		c := mei.want(200, "GET", "/conversations/"+one, "")
		equal(t, "author", c.at("source", "author", "id"), rosa)
		equal(t, "contacts", len(c.at("contacts", "contacts").([]any)), 1)
	}
}

func TestSnoozing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com"}`)
	snooze := fmt.Sprintf(`{"message_type":"snoozed","admin_id":"2","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix())
	due, later := mei.begin(rosa, "Due"), mei.begin(rosa, "Later")
	for _, id := range []string{due, later} {
		equal(t, "state", mei.talk(200, id, "parts", snooze).at("state"), "snoozed")
	}
	s.exec("UPDATE conversations SET snoozed_until = now() - interval '1 second' WHERE id::text = $1", due)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if err := conversations.WakeDue(t.Context(), s.db); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	c := as[api.Conversation](mei.want(200, "GET", "/conversations/"+due, ""))
	same(t, "opened once", c.kinds(), "snoozed", "open")
	equal(t, "state", c.at("state"), "open")
	equal(t, "snoozed_until", c.at("snoozed_until"), nil)
	equal(t, "other", mei.want(200, "GET", "/conversations/"+later, "").at("state"), "snoozed")
}

func TestManyAtOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	rosa, tom := mei.contact(`{"email":"rosa@example.com"}`), mei.contact(`{"role":"lead","email":"tom@example.com"}`)
	id := mei.begin(rosa, "Hello")
	mei.talk(200, id, "customers", `{"admin_id":"2","customer":{"email":"tom@example.com"}}`)
	send := func() int {
		return mei.status("POST", "/conversations/"+id+"/reply", `{"message_type":"comment","type":"user","email":"tom@example.com","body":"x"}`)
	}
	equal(t, "replies that arrive", atOnce(20, send)[200], 20)
	equal(t, "parts", len(mei.want(200, "GET", "/conversations/"+id, "").kinds()), 21)
	// While they are deleted or merged, a reply arrives or finds nobody.
	for _, end := range []func() int{
		func() int {
			return mei.status("POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, tom, rosa))
		},
		func() int { return ada.status("DELETE", "/contacts/"+rosa, "") },
	} {
		var wait sync.WaitGroup
		wait.Go(func() { equal(t, "end", end(), 200) })
		for status, n := range atOnce(10, send) {
			if status != 200 && status != 404 {
				t.Errorf("%d replies got %d", n, status)
			}
		}
		wait.Wait()
	}
}

func TestConversationLists(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa, tom := mei.contact(`{"email":"rosa@example.com","name":"Rosa"}`), mei.contact(`{"email":"tom@example.com"}`)
	a, b, c := mei.begin(rosa, "My parcel is late"), mei.begin(rosa, "Where are the parcels?"), mei.begin(tom, "100% wrong")
	mei.talk(200, a, "parts", `{"message_type":"close","admin_id":"2","body":"Done"}`)

	r := as[api.ConversationList](mei.want(200, "GET", "/conversations?per_page=2", ""))
	same(t, "first page", r.ids("conversations"), c, b)
	equal(t, "total", r.at("total_count"), 3.0)
	r = mei.want(200, "GET", "/conversations?per_page=2&starting_after="+r.at("pages", "next", "starting_after").(string), "")
	same(t, "second page", r.ids("conversations"), a)
	equal(t, "no more", r.at("pages", "next"), nil)
	for _, q := range []string{"per_page=151", "per_page=0", "starting_after=x", "colour=red"} {
		mei.want(400, "GET", "/conversations?"+q, "")
	}

	find := func(field, operator, value string, want ...string) {
		t.Helper()
		r := as[api.ConversationList](mei.want(200, "POST", "/conversations/search", fmt.Sprintf(`{"query":{"field":%q,"operator":%q,"value":%s}}`, field, operator, value)))
		same(t, field+" "+operator+" "+value, r.ids("conversations"), want...)
	}
	find("id", "=", `"`+a+`"`, a)
	find("source.body", "=", `"PARCEL"`, a)
	find("source.body", "!=", `"parcel"`, c, b)
	find("source.body", "~", `"parcel"`, b, a)
	find("source.body", "~", `"0%"`, c)
	find("contact_ids", "=", `"`+rosa+`"`, b, a)
	find("contact_ids", "!=", `"`+rosa+`"`, c)
	find("contact_ids", "IN", `["`+rosa+`","`+tom+`"]`, c, b, a)
	find("contact_ids", "NIN", `["`+tom+`"]`, b, a)
	find("teammate_ids", "=", `"2"`, a)
	find("teammate_ids", "=", `null`, c, b)
	find("teammate_ids", "!=", `null`, a)
	find("admin_assignee_id", "=", `2`, a)
	find("open", "=", `true`, c, b)
	find("team_assignee_id", "=", `null`, c, b, a)
	find("state", "=", `"closed"`, a)
	find("source.author.email", "=", `"Rosa@example.com"`, b, a)
	find("source.author.name", "^", `"ro"`, b, a)
	find("waiting_since", "=", `null`, a)
	for _, field := range []string{"tag_ids", "statistics.count_reopens", "x"} {
		mei.want(400, "POST", "/conversations/search", fmt.Sprintf(`{"query":{"field":%q,"operator":"=","value":"1"}}`, field))
	}
	mei.want(400, "POST", "/conversations/search", `{"query":{"field":"contact_ids","operator":">","value":"1"}}`)
}

func TestLiveConversations(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com"}`)
	e := mei.listen()
	s.ready(e)
	id := mei.begin(rosa, "Hello")
	e.until("conversation " + id)
	mei.talk(200, id, "reply", `{"message_type":"note","type":"admin","admin_id":"2","body":"x"}`)
	e.until("conversation " + id)
}
