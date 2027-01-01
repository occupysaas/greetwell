package server

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

const (
	chatsPath  = "/widget/chats"
	unreadPath = "/widget/unread"
	filePath   = "/widget/files/"
	firstBody  = `{"sentId":"0123456789_a-ZXY","text":"<b>Hello</b>"}`
	fileBody   = `{"sentId":"0123456789_a-ZXY","files":[{"name":"a","type":"text/plain","data":"YQ=="}]}`
)

type chatter struct {
	*site
	h           http.Handler
	key, origin string
}

func (s *site) chatter(key string) chatter {
	h, err := New(Config{DB: s.db, Email: true})
	if err != nil {
		s.t.Fatal(err)
	}
	return chatter{s, h, key, ""}
}

func (v chatter) ask(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if v.key != "" {
		r.Header.Set("Authorization", "Bearer "+v.key)
	}
	if v.origin != "" {
		r.Header.Set("Origin", v.origin)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	return w
}

func (v chatter) chat(status int, path, body string) reply {
	v.t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	w := v.ask(method, path, body)
	if w.Code != status {
		v.t.Fatalf("%s %s = %d, want %d", method, path, w.Code, status)
	}
	r := reply{t: v.t}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &r.body); err != nil {
			v.t.Fatal(err)
		}
	}
	return r
}

func (v chatter) startChat() string {
	v.t.Helper()
	return v.chat(201, chatsPath, fmt.Sprintf(`{"sentId":%q,"text":"Hello"}`, rand.Text())).at("chat", "id").(string)
}

func TestWidgetChatAccess(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	lead := func() string { return ada.contact(`{"role":"lead"}`) }
	expired := s.visitor(lead())
	s.exec("UPDATE visitor_sessions SET used_at=now()-interval '91 days'")
	merged := s.visitor(lead())
	token := s.widgetToken(`"user_id":"another"`)
	s.visit(200, "POST", token, fmt.Sprintf(`{"visitor":%q}`, merged))
	blocked := lead()
	s.exec("UPDATE contacts SET blocked=true WHERE id=$1", blocked)
	bad := []string{"", "gwv_" + rand.Text(), expired, merged, ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)}
	v := s.chatter(s.visitor(lead()))
	r := v.chat(201, chatsPath, fileBody)
	id := r.at("chat", "id").(string)
	path := chatsPath + "/" + id
	file := filePath + r.at("message", "files", 0, "id").(string)
	ada.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Hi"}`)
	others := []chatter{s.chatter(s.visitor(lead())), s.chatter(token)}
	for _, op := range []struct{ path, body, missing string }{
		{addressPath, typedBody, ""},
		{visitorLive, "", ""}, {path + "/typing", `{"typing":true}`, chatsPath + "/9999/typing"},
		{unreadPath, "", ""}, {chatsPath, "", ""}, {chatsPath, firstBody, ""},
		{path, "", chatsPath + "/9999"}, {path + "/messages", firstBody, chatsPath + "/9999/messages"},
		{path + "/seen", fmt.Sprintf(`{"message":%q}`, r.at("message", "id")), chatsPath + "/9999/seen"}, {file, "", filePath + strings.Repeat("0", 24)},
	} {
		method := "GET"
		if op.body != "" {
			method = "POST"
		}
		ada.want(401, method, op.path, op.body)
		for _, key := range bad {
			s.chatter(key).chat(401, op.path, op.body)
		}
		s.chatter(s.visitor(blocked)).chat(403, op.path, op.body)
		for _, other := range others {
			switch op.path {
			case visitorLive:
				other.listenVisitor()
			case addressPath:
				if other.key == token {
					other.chat(403, op.path, op.body)
				} else {
					other.chat(204, op.path, op.body)
					equal(t, "own address only", v.chat(200, chatsPath, "").at("address", "typed"), nil)
				}
			case unreadPath:
				got := other.chat(200, op.path, "")
				equal(t, "chats", got.at("chats"), false)
				equal(t, "unread", got.at("unread"), false)
			case chatsPath:
				if op.body == "" {
					equal(t, "chats", len(other.chat(200, op.path, "").at("chats").([]any)), 0)
				} else {
					ownID := other.chat(201, op.path, op.body).at("chat", "id")
					list := other.chat(200, chatsPath, "")
					equal(t, "only own", len(list.at("chats").([]any)), 1)
					equal(t, "own", list.at("chats", 0, "id"), ownID)
					equal(t, "no answer", other.chat(200, unreadPath, "").at("unread"), false)
				}
			default:
				equal(t, "indistinguishable", fmt.Sprint(other.chat(404, op.path, op.body).body), fmt.Sprint(other.chat(404, op.missing, op.body).body))
			}
		}
	}
}

func TestWidgetChat(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	ada.choose(`"unassigned":"all"`)
	v := s.chatter(s.visitor(ada.contact(`{"role":"lead"}`)))
	first := v.chat(201, chatsPath, firstBody)
	id := first.at("chat", "id").(string)
	path := chatsPath + "/" + id
	equal(t, "text", first.at("message", "text"), "<b>Hello</b>")
	equal(t, "html", first.at("message", "html"), "<p>&lt;b&gt;Hello&lt;/b&gt;</p>")
	equal(t, "preview", first.at("chat", "preview"), "<b>Hello</b>")
	equal(t, "time", first.at("chat", "at"), first.at("message", "at"))
	equal(t, "me", first.at("message", "from"), "me")
	equal(t, "own id", first.at("message", "sentId"), "0123456789_a-ZXY")
	other := ada.contact(`{"role":"lead","name":"Rosa"}`)
	s.exec("INSERT INTO conversation_contacts(conversation_id,contact_id) SELECT id,$1 FROM conversations", other)
	shared := s.chatter(s.visitor(other)).chat(200, path, "")
	equal(t, "other", shared.at("messages", 0, "from"), "other")
	equal(t, "private id", shared.at("messages", 0, "sentId"), nil)
	equal(t, "private name", shared.at("messages", 0, "name"), nil)
	equal(t, "notice", ada.notices(), "unassigned "+id+" 1")
	s.visitorCheck("SELECT from_widget AND state='open' AND waiting_since IS NOT NULL FROM conversations")
	s.visitorCheck("SELECT count(*)=1 FROM response_clocks WHERE kind='first_reply'")
	answer := ada.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Hi"}`)
	page := v.chat(200, path, "")
	equal(t, "name", page.at("messages", 1, "name"), "Ada Bello")
	equal(t, "from", page.at("messages", 1, "from"), "team")
	ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, answer.part(0, "id")))
	page = v.chat(200, path, "")
	equal(t, "removed", page.at("messages", 1, "kind"), "removed")
	equal(t, "text", page.at("messages", 1, "text"), nil)
	equal(t, "html", page.at("messages", 1, "html"), nil)
	for i, extra := range []string{"", `,"body":"Bye"`} {
		ada.talk(200, id, "parts", `{"message_type":"close","admin_id":"1"`+extra+`}`)
		equal(t, "closed", v.chat(200, path, "").at("chat", "closed"), true)
		sent := v.chat(201, path+"/messages", fmt.Sprintf(`{"sentId":%q,"text":"Back"}`, rand.Text()))
		equal(t, "open", sent.at("chat", "closed"), false)
		s.visitorCheck("SELECT count(*)=$1 FROM conversation_parts WHERE kind='open' AND body_text='Back'", int64(i+1))
		equal(t, "one message", len(v.chat(200, path, "").at("messages").([]any)), 3+2*i)
	}
	user := s.chatter(s.widgetToken(`"user_id":"new"`))
	equal(t, "empty", len(user.chat(200, chatsPath, "").at("chats").([]any)), 0)
	equal(t, "no contact", user.chat(409, chatsPath, firstBody).at("error", "message"), "no_contact")
}

func TestWidgetPages(t *testing.T) {
	c := newEmailChat(t)
	v := c.chatter(c.visitor(c.lead))
	path := chatsPath + "/" + c.id
	c.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,admin,body_text,state)
 SELECT $1,'comment',true,'admin',1,i::text,'open' FROM generate_series(1,135) i`, c.conversation)
	c.exec("UPDATE conversation_contacts SET seen_part=(SELECT id FROM visitor_parts WHERE body_text='15')")
	page := v.chat(200, path, "")
	equal(t, "older", page.at("older"), true)
	equal(t, "first", page.at("firstUnread"), page.at("messages", 10, "id"))
	start := page.at("messages", 0, "id").(string)
	for i := 6; i <= 135; i += 50 {
		n := min(50, 136-i)
		equal(t, "size", len(page.at("messages").([]any)), n)
		for j := range n {
			equal(t, "sequence", page.at("messages", j, "text"), fmt.Sprint(i+j))
		}
		equal(t, "newer", page.at("newer"), i+n <= 135)
		if i+n <= 135 {
			page = v.chat(200, path+"?after="+page.at("messages", n-1, "id").(string), "")
		}
	}
	equal(t, "before", len(v.chat(200, path+"?before="+start, "").at("messages").([]any)), 6)
	equal(t, "from", len(v.chat(200, path+"?from="+start, "").at("messages").([]any)), 130)
	equal(t, "still unread", v.chat(200, unreadPath, "").at("unread"), true)
	c.check("seen_part=(SELECT id FROM visitor_parts WHERE body_text='15') FROM conversation_contacts")
	for range 21 {
		v.startChat()
	}
	list := v.chat(200, chatsPath, "")
	equal(t, "more", list.at("more"), true)
	equal(t, "count", len(list.at("chats").([]any)), 20)
	last := v.chat(200, chatsPath+"?before="+list.at("chats", 19, "id").(string), "")
	equal(t, "last", last.at("chats", 1, "id"), c.id)
	equal(t, "end", last.at("more"), false)
	c.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,admin,body_text,state)
 SELECT $1,'comment',true,'admin',1,i::text,'open' FROM generate_series(136,235) i`, c.conversation)
	batch := v.chat(200, path+"?from="+start, "")
	equal(t, "cap", len(batch.at("messages").([]any)), 200)
	equal(t, "inclusive", batch.at("messages", 0, "id"), start)
	equal(t, "more", batch.at("newer"), true)
	c.exec("UPDATE conversation_contacts SET seen_part=(SELECT max(id) FROM visitor_parts)")
	newest := v.chat(200, path, "")
	equal(t, "last 50", newest.at("messages", 0, "text"), "186")
	equal(t, "newest", newest.at("messages", 49, "text"), "235")
}

func TestWidgetHidesNotes(t *testing.T) {
	c := newEmailChat(t)
	v := c.chatter(c.visitor(c.lead))
	second := v.startChat()
	path := chatsPath + "/" + c.id
	equal(t, "newest", v.chat(200, chatsPath, "").at("chats", 0, "id"), second)
	snapshot := func() string {
		var out string
		for _, p := range []string{unreadPath, chatsPath, path, chatsPath + "/" + second} {
			w := v.ask("GET", p, "")
			equal(t, p, w.Code, 200)
			out += w.Body.String()
		}
		return out
	}
	before := snapshot()
	check := func() { t.Helper(); equal(t, "visible", snapshot(), before) }
	note := c.ada.talk(200, c.id, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"Private","attachment_files":[{"name":"secret","data":"YQ==","content_type":"text/plain"}]}`)
	check()
	var file string
	if err := c.db.QueryRow(t.Context(), "SELECT id FROM conversation_files").Scan(&file); err != nil {
		t.Fatal(err)
	}
	v.chat(404, filePath+file, "")
	c.ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, c.id, note.part(0, "id")))
	check()
	c.exec("DELETE FROM conversation_parts WHERE kind='note'")
	check()
	c.ada.talk(200, c.id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"2"}`)
	check()
	c.ada.talk(200, c.id, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"1","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	check()
	c.ada.want(200, "PUT", "/conversations/"+c.id, `{"title":"Private"}`)
	check()
}

func TestWidgetHidesEmail(t *testing.T) {
	c := newEmailChat(t)
	v := c.chatter(c.visitor(c.lead))
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	part := c.answer()
	c.exec(`INSERT INTO conversation_files(id,part_id,position,name,content_type,data) VALUES ('aaaaaaaaaaaaaaaaaaaaaaaa',$1,1,'a','text/plain','a')`, part)
	page := v.chat(200, chatsPath+"/"+c.id, "")
	for _, i := range []int{1, 2} {
		equal(t, "email", page.at("messages", i, "kind"), "email")
		for _, field := range []string{"name", "text", "html", "options", "choice", "sentId"} {
			equal(t, field, page.at("messages", i, field), nil)
		}
		equal(t, "files", len(page.at("messages", i, "files").([]any)), 0)
	}
	v.chat(404, filePath+"aaaaaaaaaaaaaaaaaaaaaaaa", "")
	equal(t, "read", v.chat(200, unreadPath, "").at("unread"), false)
	if _, err := c.ingest("support@example.com"); err != nil {
		t.Fatal(err)
	}
	c.check("count(*)=2 FROM conversations")
	equal(t, "only widget", len(v.chat(200, chatsPath, "").at("chats").([]any)), 1)
}

func TestWidgetSendsOnce(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	for i, body := range []string{fileBody, strings.Replace(firstBody, "0123", "abcd", 1)} {
		path := chatsPath
		if i == 1 {
			path = chatsPath + "/" + v.chat(201, chatsPath, fileBody).at("chat", "id").(string) + "/messages"
		}

		results := make(chan *httptest.ResponseRecorder, 8)
		for range 8 {
			go func() { results <- v.ask("POST", path, body) }()
		}
		want := <-results
		equal(t, "sent", want.Code, 201)
		for range 7 {
			w := <-results
			equal(t, "retry", w.Code, 201)
			equal(t, "same", w.Body.String(), want.Body.String())
		}
		equal(t, "twice", v.ask("POST", path, body).Body.String(), want.Body.String())
	}
	s.visitorCheck("SELECT count(*)=2 AND count(*) FILTER (WHERE kind='source')=1 FROM conversation_parts")
	equal(t, "used", v.chat(409, chatsPath+"/"+v.startChat()+"/messages", firstBody).at("error", "message"), "id_used")
	s.chatter(s.visit(201, "POST", "", "").at("secret").(string)).chat(201, chatsPath, firstBody)
	for _, id := range []string{strings.Repeat("a", 15), strings.Repeat("a", 65), strings.Repeat("?", 16)} {
		v.chat(400, chatsPath, fmt.Sprintf(`{"sentId":%q,"text":"hi"}`, id))
	}
	v.chat(201, chatsPath, fmt.Sprintf(`{"sentId":%q,"text":%q}`, strings.Repeat("A", 64), strings.Repeat("é", 10000)))
	v.chat(400, chatsPath, fmt.Sprintf(`{"sentId":%q,"text":%q}`, rand.Text(), strings.Repeat("a", 10001)))
}

func TestWidgetChatRemovedParticipant(t *testing.T) {
	c := newEmailChat(t)
	other := c.ada.contact(`{"role":"lead"}`)
	c.add(other)
	v := c.chatter(c.visitor(other))
	path := chatsPath + "/" + c.id
	sent := v.chat(201, path+"/messages", fileBody)
	c.ada.want(200, "DELETE", "/conversations/"+c.id+"/customers/"+other, `{"admin_id":"1"}`)
	v.chat(404, path, "")
	v.chat(404, filePath+sent.at("message", "files", 0, "id").(string), "")
	v.chat(404, path+"/messages", fileBody)
	equal(t, "reserved", v.chat(409, chatsPath, fileBody).at("error", "message"), "id_used")
	c.check("count(*)=1 FROM conversations")
}

func TestWidgetSendsDuringSignIn(t *testing.T) {
	c := newEmailChat(t)
	ctx := t.Context()
	user := c.ada.contact(`{"external_id":"new"}`)
	v := c.chatter(c.visitor(c.lead))
	signed := c.chatter(c.widgetToken(`"user_id":"new"`))
	path := chatsPath + "/" + c.id + "/messages"
	sent := v.chat(201, path, firstBody)
	tx, err := c.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := contacts.Merge(ctx, tx, c.lead, user, false, audit.Server); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(firstBody, "0123", "abcd", 1)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- v.ask("POST", path, body) }()
	for {
		select {
		case w := <-done:
			t.Fatalf("finished before lock: %d", w.Code)
		default:
		}
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w := <-done
	if w.Code != 401 || !strings.Contains(w.Body.String(), "visitor_unknown") {
		t.Fatalf("after merge: %d %s", w.Code, w.Body)
	}
	equal(t, "retry", signed.chat(201, path, firstBody).at("message", "id"), sent.at("message", "id"))
	signed.chat(201, path, body)
	c.check("count(*)=2 AND bool_and(contact_id=$1) FROM conversation_parts WHERE kind='comment'", user)
}

func TestWidgetChoice(t *testing.T) {
	c := newEmailChat(t)
	v := c.chatter(c.visitor(c.lead))
	offer := func(id, key string) {
		c.ada.talk(200, id, "reply", fmt.Sprintf(`{"message_type":"quick_reply","type":"admin","admin_id":"1","reply_options":[{"text":"Yes","uuid":%q}]}`, key))
	}
	offer(c.id, "old")
	offer(c.id, "new")
	offer(v.startChat(), "elsewhere")
	c.exec("UPDATE contacts SET email='stranger@example.com'")
	c.incoming()
	offer(c.id, "email")
	path := chatsPath + "/" + c.id
	equal(t, "option", v.chat(200, path, "").at("messages", 2, "options", 0, "id"), "new")
	choose := func(status int, key string) reply {
		return v.chat(status, path+"/messages", fmt.Sprintf(`{"sentId":%q,"choice":%q}`, rand.Text(), key))
	}
	for _, key := range []string{"old", "email", "elsewhere"} {
		choose(400, key)
	}
	chosen := choose(201, "new")
	equal(t, "chosen", chosen.at("message", "choice"), "new")
	equal(t, "text", chosen.at("message", "text"), "Yes")
}

func TestWidgetSeen(t *testing.T) {
	c := newEmailChat(t)
	c.typeOK("rosa@example.com")
	v := c.chatter(c.visitor(c.lead))
	a, b := c.answer(), c.answer()
	seen := func(status int, id string, message int64) {
		v.chat(status, chatsPath+"/"+id+"/seen", fmt.Sprintf(`{"message":"%d"}`, message))
	}
	seen(404, v.startChat(), a)
	seen(204, c.id, a)
	c.check("cancelled_at IS NOT NULL FROM email_outbox WHERE part_id=$1", a)
	c.check("cancelled_at IS NULL FROM email_outbox WHERE part_id=$1", b)
	equal(t, "unread", v.chat(200, unreadPath, "").at("unread"), true)
	seen(204, c.id, b)
	seen(204, c.id, a)
	equal(t, "seen", v.chat(200, unreadPath, "").at("unread"), false)
	c.check("seen_part=$1 AND seen_at IS NOT NULL FROM conversation_contacts WHERE conversation_id=$2", b, c.conversation)
	for range 296 {
		seen(204, c.id, b)
	}
	seen(429, c.id, b)
}

func TestWidgetFiles(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	upload := func(n int, data string) string {
		f := fmt.Sprintf(`{"name":"a\nb","type":"image/png","data":%q}`, base64.StdEncoding.EncodeToString([]byte(data)))
		return fmt.Sprintf(`{"sentId":%q,"files":[%s]}`, rand.Text(), strings.TrimSuffix(strings.Repeat(f+",", n), ","))
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	for i, data := range []string{picture.String(), "<html>", "<svg/>", "%PDF-1.0"} {
		r := v.chat(201, chatsPath, upload(1, data))
		equal(t, "name", r.at("message", "files", 0, "name"), "ab")
		w := v.ask("GET", filePath+r.at("message", "files", 0, "id").(string), "")
		equal(t, "size", r.at("message", "files", 0, "size"), float64(len(data)))
		equal(t, "file", w.Body.String(), data)
		how, kind := "attachment", "application/octet-stream"
		if i == 0 {
			how, kind = "inline", "image/png"
			equal(t, "width", r.at("message", "files", 0, "width"), float64(3))
			equal(t, "height", r.at("message", "files", 0, "height"), float64(2))
		}
		for k, want := range map[string]string{"Content-Type": kind, "Content-Disposition": how + "; filename=ab", "Cache-Control": "no-store", "Content-Security-Policy": "default-src 'none'; sandbox", "X-Content-Type-Options": "nosniff"} {
			equal(t, k, w.Header().Get(k), want)
		}
	}
	for _, bad := range []string{upload(11, "x"), upload(1, ""), upload(1, strings.Repeat("x", 10<<20+1)), upload(3, strings.Repeat("x", 9<<20))} {
		v.chat(400, chatsPath, bad)
	}
}

func TestWidgetLimits(t *testing.T) {
	for body, n := range map[string]int{firstBody: 60, fileBody: 5} {
		s := newSite(t)
		v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
		for range n {
			v.chat(201, chatsPath, strings.Replace(body, "0123456789_a-ZXY", rand.Text(), 1))
		}
		w := v.ask("POST", chatsPath, body)
		equal(t, "limited", w.Code, 429)
		if w.Header().Get("Retry-After") == "" || !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "Retry-After") {
			t.Error("no visible retry time")
		}
		// Fill the network quota with other visitors.
		network := 300
		if body == fileBody {
			network = 20
		}
		for i := n; i < network; i++ {
			if i%n == 0 {
				v = s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
			}
			v.chat(201, chatsPath, strings.Replace(body, "0123456789_a-ZXY", rand.Text(), 1))
		}
		s.chatter(s.visit(201, "POST", "", "").at("secret").(string)).chat(429, chatsPath, body)
	}
}

func TestWidgetRenew(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	s.exec("UPDATE visitor_sessions SET used_at=created_at-interval '89 days'")
	v.chat(200, unreadPath, "")
	service := widgetauth.Service{DB: s.db, Auth: &auth.Service{DB: s.db}}
	r := httptest.NewRequest("GET", unreadPath, nil)
	equal(t, "network", service.Auth.Network(r), "192.0.2.1")
	r.Header.Set("Authorization", "Bearer "+v.key)
	if who, err := service.Check(r); err != nil || who.Contact == "" {
		t.Fatal("visitor recheck failed")
	}
	r.Header.Set("Authorization", "Bearer gwv_unknown")
	s.exec("DELETE FROM sign_in_attempts")
	_, err := service.Check(r)
	equal(t, "unknown", err, widgetauth.ErrUnknown)
	s.visitorCheck("SELECT count(*)=0 FROM sign_in_attempts")
	s.visitorCheck("SELECT used_at=created_at-interval '89 days' FROM visitor_sessions")
	s.visit(200, "GET", v.key, "")
	s.visitorCheck("SELECT used_at>=created_at FROM visitor_sessions")
}

func TestWidgetChatFirstSignal(t *testing.T) {
	s := newSite(t)
	lead := s.signIn("ada@example.com").contact(`{"role":"lead"}`)
	v := s.chatter(s.visitor(lead))
	ctx := t.Context()
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN greetwell"); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "UNLISTEN greetwell")
	v.chat(201, chatsPath, firstBody)
	v.chat(201, chatsPath, firstBody)
	// The marker lets us count signals without waiting for a timeout.
	s.exec("NOTIFY greetwell,'done'")
	var visitors []string
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n.Payload == "done" {
			break
		}
		if who, ok := strings.CutPrefix(n.Payload, "visitor:"); ok {
			visitors = append(visitors, who)
		}
	}
	same(t, "new chat", visitors, lead)
}

func TestWidgetOrigins(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	const allowed = "https://shop.example.com"
	s.exec("UPDATE widget_settings SET allowed_origins=ARRAY[$1::text]", allowed)
	v.origin = allowed
	started := v.chat(201, chatsPath, fileBody)
	path := chatsPath + "/" + started.at("chat", "id").(string)
	file := filePath + started.at("message", "files", 0, "id").(string)
	seen := fmt.Sprintf(`{"message":%q}`, started.at("message", "id"))
	for _, op := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", awayPath, "", 200},
		{"POST", addressPath, typedBody, 204},
		{"GET", unreadPath, "", 200},
		{"GET", chatsPath, "", 200},
		{"POST", chatsPath, fileBody, 201},
		{"GET", path, "", 200},
		{"POST", path + "/messages", strings.Replace(firstBody, "0123", "abcd", 1), 201},
		{"POST", path + "/seen", seen, 204},
		{"POST", path + "/typing", `{"typing":true}`, 204},
		{"GET", visitorLive, "", 200},
		{"GET", file, "", 200},
	} {
		for _, method := range []string{"OPTIONS", op.method} {
			v.origin = "https://other.example.com"
			equal(t, "other", v.ask(method, op.path, op.body).Code, 403)
			v.origin = allowed
			if method == "GET" && op.path == visitorLive {
				v.listenVisitor()
				continue
			}
			w := v.ask(method, op.path, op.body)
			equal(t, "origin", w.Header().Get("Access-Control-Allow-Origin"), allowed)
			if method == op.method {
				equal(t, op.path, w.Code, op.status)
			} else {
				equal(t, "preflight", w.Code, 204)
				for _, name := range []string{"Authorization", "Content-Type"} {
					if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), name) {
						t.Error(name)
					}
				}
			}
			s.exec("UPDATE widget_settings SET enabled=false")
			equal(t, "disabled", v.ask(method, op.path, op.body).Code, 404)
			s.exec("UPDATE widget_settings SET enabled=true")
		}
	}
	equal(t, "protected", v.ask("POST", "/conversations", "").Code, 403)
}
