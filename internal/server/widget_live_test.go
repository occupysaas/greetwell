package server

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/live"
)

const visitorLive = "/widget/live"
const changed = `{"kind":"changed"}`

func (v chatter) listenVisitor() *events {
	t := v.t
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "GET", v.url+visitorLive, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+v.key)
	if v.origin != "" {
		r.Header.Set("Origin", v.origin)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	equal(t, "status", res.StatusCode, 200)
	if v.origin != "" {
		equal(t, "origin", res.Header.Get("Access-Control-Allow-Origin"), v.origin)
	}
	equal(t, "type", res.Header.Get("Content-Type"), "text/event-stream")
	e := &events{t, make(chan string, 100)}
	go func() {
		defer close(e.next)
		for lines := bufio.NewScanner(res.Body); lines.Scan(); {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				e.next <- data
			}
		}
	}()
	e.expect(changed)
	return e
}

func (e *events) expect(want string) {
	e.t.Helper()
	select {
	case got := <-e.next:
		equal(e.t, "next event", got, want)
	case <-time.After(20 * time.Second):
		e.t.Fatalf("missing %s", want)
	}
}

func writing(id string, on bool) string {
	return fmt.Sprintf(`{"kind":"typing","chat":%q,"name":"Ada Bello","typing":%t}`, id, on)
}

func (c *client) presence(id, doing, extra string) {
	c.want(200, "PUT", presencePath+"tab", fmt.Sprintf(`{"subject":{"kind":"conversation","id":%q},"doing":%q%s}`, id, doing, extra))
}

const toCustomer = `,"toCustomer":true`

func TestVisitorStream(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	v := s.chatter(s.visitor(ada.contact(`{"role":"lead"}`)))
	id := v.startChat()
	team := ada.listen()
	s.ready(team)
	e := v.listenVisitor()
	other := s.chatter(s.visitor(ada.contact(`{"role":"lead"}`))).startChat()
	ada.presence(other, "writing", toCustomer)
	note := ada.talk(200, id, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"Private","attachment_files":[{"name":"secret","data":"YQ==","content_type":"text/plain"}]}`)
	redact := func(part any) {
		ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, part))
	}
	redact(note.part(0, "id"))
	s.exec("DELETE FROM conversation_parts WHERE kind='note'")
	ada.talk(200, id, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"2"}`)
	ada.talk(200, id, "parts", fmt.Sprintf(`{"message_type":"snoozed","admin_id":"1","snoozed_until":%d}`, time.Now().Add(time.Hour).Unix()))
	tag := ada.want(200, "POST", "/tags", `{"name":"VIP"}`).at("id")
	ada.want(200, "POST", "/conversations/"+id+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"1"}`, tag))
	ada.want(200, "PUT", "/conversations/"+id, `{"title":"Private"}`)
	ada.presence(id, "reading", "")
	s.exec("SELECT pg_notify('greetwell','notification:1')")
	// A distinct marker catches even a single unwanted reload.
	ada.presence(id, "writing", toCustomer)
	e.expect(writing(id, true))
	answer := ada.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Hi"}`)
	e.expect(changed)
	redact(answer.part(len(answer.kinds())-1, "id"))
	e.expect(changed)
	ada.talk(200, id, "parts", `{"message_type":"close","admin_id":"1"}`)
	e.expect(changed)
	for _, got := range team.before("contact " + ada.contact(`{"role":"lead"}`)) {
		if strings.HasPrefix(got, "visitor") {
			t.Fatal("visitor signal in inbox")
		}
	}
	s.exec("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND query LIKE 'LISTEN%'")
	team.until("resync")
	e.expect(changed)
}

func TestTyping(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	mei := s.signIn("mei@example.com")
	s.role(ada, "all")
	lead := ada.contact(`{"role":"lead"}`)
	v := s.chatter(s.visitor(lead))
	id := v.startChat()
	other := ada.begin(lead, "Outside")
	email := v.startChat()
	s.exec(`INSERT INTO conversation_parts(conversation_id,kind,public,author_type,contact_id,body_text,state,by_email)
        VALUES ($1::text::bigint,'comment',true,'lead',$2,'Hi','open',true)`, email, lead)
	team := ada.listen()
	s.ready(team)
	e := v.listenVisitor()
	mei.presence(id, "writing", toCustomer)
	ada.presence(other, "writing", toCustomer)
	ada.presence(email, "writing", toCustomer)
	ada.presence(id, "writing", "")
	team.until("presence conversation:" + email)
	team.until("presence conversation:" + id)
	for _, stop := range []string{"reading", "note", "leave"} {
		ada.presence(id, "writing", toCustomer)
		e.expect(writing(id, true))
		team.until("presence conversation:" + id)
		// Renew the indicator even when presence hasn't changed.
		ada.presence(id, "writing", toCustomer)
		e.expect(writing(id, true))
		switch stop {
		case "reading":
			ada.presence(id, "reading", toCustomer)
		case "note":
			ada.presence(id, "writing", "")
		case "leave":
			ada.want(204, "DELETE", presencePath+"tab", "")
		}
		e.expect(writing(id, false))
		team.until("presence conversation:" + id)
	}
	path := chatsPath + "/" + id + "/typing"
	v.chat(400, path, `{}`)
	v.chat(400, path, `{"typing":true,"text":"private"}`)
	v.chat(404, chatsPath+"/"+other+"/typing", `{"typing":true}`)
	for i := 0; i < 300; i++ {
		v.chat(204, path, fmt.Sprintf(`{"typing":%t}`, i%2 == 0))
		if i < 2 {
			team.expect(fmt.Sprintf("typing %s:%d", id, 1-i))
		}
	}
	v.chat(429, path, `{"typing":true}`)
}

// Hold a request open until cancellation and wait for its slot to be released.
type streamRecorder struct {
	*httptest.ResponseRecorder
	first   chan struct{}
	done    chan struct{}
	beat    chan struct{}
	onFirst func()
}

func (w *streamRecorder) Flush() {
	select {
	case <-w.first:
		select {
		case w.beat <- struct{}{}:
		default:
		}
	default:
		if w.onFirst != nil {
			w.onFirst()
		}
		close(w.first)
	}
}

func (v chatter) hold(expired string) (*streamRecorder, func()) {
	v.t.Helper()
	ctx, cancel := context.WithCancel(v.t.Context())
	r := httptest.NewRequestWithContext(ctx, "GET", visitorLive, nil)
	r.Header.Set("Authorization", "Bearer "+v.key)
	w := &streamRecorder{ResponseRecorder: httptest.NewRecorder(), first: make(chan struct{}), done: make(chan struct{}), beat: make(chan struct{}, 1)}
	if expired != "" {
		// Give the next check an expired token without racing the clock.
		w.onFirst = func() { r.Header.Set("Authorization", "Bearer "+expired) }
	}
	go func() { defer close(w.done); v.h.ServeHTTP(w, r) }()
	closeStream := func() { cancel(); <-w.done }
	v.t.Cleanup(closeStream)
	select {
	case <-w.first:
	case <-w.done:
		v.t.Fatalf("stream ended with %d", w.Code)
	}
	return w, closeStream
}

func TestVisitorStreamLimits(t *testing.T) {
	s := newSite(t)
	defer s.checkWidgetLog(false)()
	ada := s.signIn("ada@example.com")
	h, err := New(Config{DB: s.db, Live: live.New(s.db)})
	if err != nil {
		t.Fatal(err)
	}
	var closeFirst func()
	for i := range 41 {
		lead := ada.contact(`{"role":"lead"}`)
		v := chatter{s, h, s.visitor(lead), ""}
		if i == 40 {
			checkWidgetWait(t, v.ask("GET", visitorLive, ""))
			closeFirst()
			v.hold("")
			break
		}
		for j := range 5 {
			_, stop := v.hold("")
			if i == 0 && j == 0 {
				closeFirst = stop
			}
		}
		if i == 0 {
			v.key = s.visitor(lead)
			checkWidgetWait(t, v.ask("GET", visitorLive, ""))
			closeFirst()
			_, closeFirst = v.hold("")
		}
	}
}

func TestVisitorStreamEnds(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	hub := live.New(s.db)
	hub.Beat = 20 * time.Millisecond
	h, err := New(Config{DB: s.db, Live: hub})
	if err != nil {
		t.Fatal(err)
	}
	for _, why := range []string{"deleted", "merged", "blocked", "expired"} {
		lead := ada.contact(`{"role":"lead"}`)
		v := chatter{s, h, s.visitor(lead), ""}
		s.exec("UPDATE visitor_sessions SET used_at=now()-interval '2 days'")
		var expired string
		if why == "expired" {
			key := []byte(rand.Text() + rand.Text())
			s.exec("INSERT INTO widget_secrets(secret) VALUES ($1)", key)
			encode := base64.RawURLEncoding.EncodeToString
			sign := func(exp int64) string {
				input := encode([]byte(`{"alg":"HS256"}`)) + "." + encode(fmt.Appendf(nil, `{"user_id":"short","exp":%d}`, exp))
				mac := hmac.New(sha256.New, key)
				mac.Write([]byte(input))
				return input + "." + encode(mac.Sum(nil))
			}
			v.key = sign(time.Now().Unix() + 3600)
			expired = sign(time.Now().Unix() - 3600)
		}
		w, _ := v.hold(expired)
		if why != "expired" {
			select {
			case <-w.beat:
			case <-w.done:
				t.Fatal("ended while still valid")
			case <-time.After(20 * time.Second):
				t.Fatal("missing heartbeat")
			}
		}
		s.visitorCheck("SELECT NOT EXISTS(SELECT FROM visitor_sessions WHERE used_at>now()-interval '1 day')")
		switch why {
		case "deleted":
			s.visit(204, "DELETE", v.key, "")
		case "merged":
			s.visit(200, "POST", s.widgetToken(`"user_id":"joined"`), fmt.Sprintf(`{"visitor":%q}`, v.key))
		case "blocked":
			s.exec("UPDATE contacts SET blocked=true WHERE id=$1", lead)
		}
		select {
		case <-w.done:
		case <-time.After(20 * time.Second):
			t.Fatalf("still open after %s", why)
		}
	}
}
