package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/live"
)

const livePath, presencePath = "/api/greetwell/1/live", "/api/greetwell/1/presence/"

// events are what a stream sends, as "kind id".
type events struct {
	t    *testing.T
	next chan string
}

// listen opens a stream and waits until it works.
func (c *client) listen() *events {
	t := c.site.t
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", c.site.url+livePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	equal(t, "status", res.StatusCode, 200)
	equal(t, "type", res.Header.Get("Content-Type"), "text/event-stream")
	e := &events{t, make(chan string, 1000)}
	go func() {
		defer close(e.next)
		for lines := bufio.NewScanner(res.Body); lines.Scan(); {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				var change api.LiveChange
				if json.Unmarshal([]byte(data), &change) != nil {
					e.next <- "not JSON: " + data
					continue
				}
				id := ""
				if change.Id != nil {
					id = " " + *change.Id
				}
				e.next <- string(change.Kind) + id
			}
		}
	}()
	e.until("resync")
	return e
}

// until skips other events. An event that never comes fails the test.
func (e *events) until(want string) {
	e.t.Helper()
	late := time.After(20 * time.Second)
	for {
		select {
		case got, open := <-e.next:
			if got == want {
				return
			}
			if !open {
				e.t.Fatalf("the stream ended before %q", want)
			}
		case <-late:
			e.t.Fatalf("no %q", want)
		}
	}
}

// before returns what comes before an event.
func (e *events) before(last string) []string {
	e.t.Helper()
	var all []string
	for got := range e.next {
		if got == last {
			return all
		}
		all = append(all, got)
	}
	e.t.Fatalf("the stream ended before %q", last)
	return nil
}

// ready waits until the hub listens, which happens after the server starts.
func (s *site) ready(e *events) {
	s.t.Helper()
	for range 200 {
		if _, err := s.db.Exec(s.t.Context(), "SELECT pg_notify('greetwell', 'contact:ready')"); err != nil {
			s.t.Fatal(err)
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case got := <-e.next:
			if got == "contact ready" {
				return
			}
		}
	}
	s.t.Fatal("the hub doesn't listen")
}

func TestLive(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	e := mei.listen()
	s.ready(e)

	id := mei.contact(`{"email":"rosa@example.com"}`)
	e.until("contact " + id)
	company := mei.company("hill")
	e.until("company " + company)
	mei.attach(id, company)
	e.until("contact " + id)
	e.until("company " + company)
	mei.want(200, "POST", "/contacts/"+id+"/notes", `{"body":"Secret"}`)
	e.until("contact " + id)
	mei.want(200, "POST", "/contacts/"+id+"/archive", "")
	e.until("contact " + id)

	// What is refused or rolled back changes nothing.
	mei.want(409, "POST", "/contacts", `{"email":"rosa@example.com"}`)
	mei.want(400, "POST", "/companies", `{"company_id":"x","size":-1}`)
	if err := pgx.BeginFunc(t.Context(), s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "DELETE FROM contacts"); err != nil {
			t.Error(err)
		}
		return fmt.Errorf("undo")
	}); err == nil {
		t.Fatal("not undone")
	}
	last := mei.contact(`{"role":"lead"}`)
	same(t, "after what was refused", e.before("contact "+last))
}

func TestLiveOnSeveralServers(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	handler, err := New(Config{App: fstest.MapFS{}, DB: s.db, Live: running(t, s.db)})
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewServer(handler)
	t.Cleanup(other.Close)
	second := &site{t: t, url: other.URL, db: s.db}
	e := second.signIn("mei@example.com").listen()
	second.ready(e)
	e.until("contact " + s.signIn("ada@example.com").contact(`{"role":"lead"}`))
}

func TestLiveAfterALostConnection(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	e := mei.listen()
	s.ready(e)
	var ended int
	if err := s.db.QueryRow(t.Context(), `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = current_database() AND query LIKE 'LISTEN%'`).Scan(&ended); err != nil || ended != 1 {
		t.Fatalf("ended %d connections, %v", ended, err)
	}
	e.until("resync")
	e.until("contact " + mei.contact(`{"role":"lead"}`))
}

func TestWhoGetsTheStream(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.anonymous().want(401, "GET", livePath, "")
	s.anonymous().want(401, "PUT", presencePath+"x", "{}")
	s.anonymous().want(401, "DELETE", presencePath+"x", "")
	token := s.signIn("mei@example.com").want(201, "POST", "/api/greetwell/1/tokens", `{"name":"Script"}`).at("token").(string)
	program := s.withToken("mei@example.com", token)
	program.want(403, "GET", livePath, "")
	program.want(403, "PUT", presencePath+"x", "{}")
}

func TestStreamEndsWithTheSession(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	hub := live.New(s.db)
	hub.Beat = 50 * time.Millisecond
	handler, err := New(Config{App: fstest.MapFS{}, DB: s.db, Live: hub})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	quick := &site{t: t, url: srv.URL, db: s.db}
	mei, ada := quick.signIn("mei@example.com"), quick.signIn("ada@example.com")
	own, other := mei.listen(), ada.listen()
	mei.want(200, "DELETE", "/api/greetwell/1/session", "")
	for range own.next { // ends when the stream does
	}
	select {
	case _, open := <-other.next:
		if !open {
			t.Error("someone else's stream ended too")
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// A server that stops must not wait for the pages that are open.
func TestStoppingEndsStreams(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	hub := live.New(s.db)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { hub.Run(ctx); close(done) }()
	handler, err := New(Config{App: fstest.MapFS{}, DB: s.db, Live: hub})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	e := (&site{t: t, url: srv.URL, db: s.db}).signIn("mei@example.com").listen()
	stop()
	<-done
	for range e.next { // ends when the stream does
	}
}

func TestPresence(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	id := mei.contact(`{"role":"lead"}`)
	other := mei.contact(`{"role":"lead"}`)
	e := ada.listen()
	s.ready(e)
	here := func(contact, doing string) string {
		return fmt.Sprintf(`{"subject":{"kind":"contact","id":%q},"doing":%q}`, contact, doing)
	}
	people := func(r reply) string {
		out := []string{}
		for _, p := range as[api.PresentPeople](r).at("people").([]any) {
			out = append(out, p.(map[string]any)["name"].(string)+" "+p.(map[string]any)["doing"].(string))
		}
		return strings.Join(out, ", ")
	}

	equal(t, "alone", people(mei.want(200, "PUT", presencePath+"m1", here(id, "reading"))), "")
	e.until("presence contact:" + id)
	equal(t, "Ada sees Mei", people(ada.want(200, "PUT", presencePath+"a1", here(id, "reading"))), "Mei Tanaka reading")
	e.until("presence contact:" + id)
	// A second page counts once. Saying it again is no news.
	mei.want(200, "PUT", presencePath+"m2", here(id, "writing"))
	e.until("presence contact:" + id)
	mei.want(200, "PUT", presencePath+"m2", here(id, "writing"))
	marker := mei.contact(`{"role":"lead"}`)
	same(t, "no news", e.before("contact "+marker))
	equal(t, "once", people(ada.want(200, "PUT", presencePath+"a1", here(id, "reading"))), "Mei Tanaka writing")
	// Nobody can end or take over someone else's.
	ada.want(204, "DELETE", presencePath+"m2", "")
	ada.want(200, "PUT", presencePath+"m1", here(other, "reading"))
	equal(t, "still", people(ada.want(200, "PUT", presencePath+"a1", here(id, "reading"))), "Mei Tanaka writing")

	// Moving on tells both places.
	mei.want(204, "DELETE", presencePath+"m1", "")
	e.until("presence contact:" + id)
	mei.want(200, "PUT", presencePath+"m2", here(other, "reading"))
	e.until("presence contact:" + id)
	e.until("presence contact:" + other)
	equal(t, "gone", people(ada.want(200, "PUT", presencePath+"a1", here(id, "reading"))), "")
	mei.want(204, "DELETE", presencePath+"m2", "")
	mei.want(204, "DELETE", presencePath+"m2", "")

	// Someone whose browser is gone stops counting.
	mei.want(200, "PUT", presencePath+"m1", here(id, "reading"))
	if _, err := s.db.Exec(t.Context(), "UPDATE presence SET seen_at = now() - interval '46 seconds' WHERE id = 'm1'"); err != nil {
		t.Fatal(err)
	}
	equal(t, "too long ago", people(ada.want(200, "PUT", presencePath+"a1", here(id, "reading"))), "")

	mei.want(404, "PUT", presencePath+"m1", here("none", "reading"))
	for _, body := range []string{`{}`, here(id, "sleeping"), `{"subject":{"kind":"admin","id":"1"},"doing":"reading"}`} {
		mei.want(400, "PUT", presencePath+"m1", body)
	}
	mei.want(400, "PUT", presencePath+strings.Repeat("x", 65), here(id, "reading"))
}
