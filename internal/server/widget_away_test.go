package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/conversations"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

const (
	awayPath    = "/widget/away"
	addressPath = "/widget/visitor/email"
	typedBody   = `{"email":"Sky@Example.com"}`
)

func TestWidgetAway(t *testing.T) {
	s := newEmailSite(t)
	ada := s.signIn("ada@example.com")
	v := s.chatter("")
	check := func(away, email bool, back string) {
		t.Helper()
		got := v.chat(200, awayPath, "").body
		want := map[string]any{"away": away, "email": email}
		if back != "" {
			want["back"] = back
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("availability = %v, want %v", got, want)
		}
	}
	check(false, false, "")
	ada.want(201, "POST", own+"/mailboxes", `{"name":"Help","address":"help@example.com","is_default":true}`)
	check(false, true, "")
	off, err := New(Config{DB: s.db})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "no sender", (chatter{site: s, h: off}).chat(200, awayPath, "").at("email"), false)
	s.exec("UPDATE mailboxes SET enabled=false")
	check(false, false, "")
	s.exec("UPDATE mailboxes SET enabled=true,is_default=false")
	check(false, false, "")

	now := time.Date(2026, 3, 6, 15, 0, 0, 0, time.UTC)
	mux := http.NewServeMux()
	accounts := &auth.Service{DB: s.db}
	talks := &conversations.Service{DB: s.db, Auth: accounts, Now: func() time.Time { return now }}
	talks.VisitorRoutes(mux, &widgetauth.Service{DB: s.db, Auth: accounts})
	v.h = mux
	s.exec(`INSERT INTO response_times(team,zone,hours,holidays,first_reply) VALUES
		(NULL,'America/New_York','[{"day":5,"from":540,"to":1020},{"day":1,"from":540,"to":1020}]','[]',30)`)
	check(false, false, "")
	// Clocks change on Sunday in New York.
	now = now.Add(7 * time.Hour)
	check(true, false, "2026-03-09T13:00:00Z")
	now = now.Add(-7 * time.Hour)
	s.exec(`UPDATE response_times SET holidays='[{"date":"2026-03-06","name":"Break"}]'`)
	check(true, false, "2026-03-09T13:00:00Z")
	team := ada.team("Help", `"manual"`, "1")
	visitor := s.chatter(s.visitor(ada.contact(`{"role":"lead"}`)))
	id := visitor.startChat()
	s.exec("UPDATE conversations SET team=$1, assignee=NULL", team)
	visitor.h = v.h
	chat := func() any { return visitor.chat(200, chatsPath+"/"+id, "").at("away") }
	equal(t, "standard", fmt.Sprint(chat()), fmt.Sprint(v.chat(200, awayPath, "").body))
	s.exec(`INSERT INTO response_times(team,zone,hours,holidays,first_reply) VALUES
		($1,'UTC','[{"day":5,"from":900,"to":960}]','[]',30)`, team)
	equal(t, "member", fmt.Sprint(chat()), "map[away:false email:false]")
	s.exec("DELETE FROM response_times")
	s.role(ada, "all", "write_conversations")
	s.exec("UPDATE users SET away=true WHERE number=1")
	check(false, false, "")
	equal(t, "outside team", fmt.Sprint(chat()), "map[away:true email:false]")
	s.exec("UPDATE conversations SET assignee=2")
	equal(t, "assignee", fmt.Sprint(chat()), "map[away:false email:false]")
	s.exec("UPDATE users SET active=false WHERE number=2")
	check(true, false, "")
	s.role(ada, "all")
	check(true, false, "")
	s.exec("UPDATE users SET away=true")
	check(true, false, "")
}

func TestWidgetAddress(t *testing.T) {
	c := newEmailChat(t)
	v := c.chatter(c.visitor(c.lead))
	address := func(v chatter) string { return fmt.Sprint(v.chat(200, chatsPath, "").at("address")) }
	equal(t, "empty", address(v), "map[ask:true]")
	seen := c.answer()
	v.chat(204, chatsPath+"/"+c.id+"/seen", fmt.Sprintf(`{"message":"%d"}`, seen))
	unseen := c.answer()
	v.chat(204, addressPath, typedBody)
	c.check("role='lead' AND email_typed AND email='sky@example.com' FROM contacts WHERE id=$1", c.lead)
	equal(t, "typed", address(v), "map[ask:true typed:sky@example.com]")
	c.check("count(*)=1 AND min(part_id)=$1 FROM email_outbox", unseen)
	v.chat(204, addressPath, `{"email":"new@example.com"}`)
	equal(t, "changed", address(v), "map[ask:true typed:new@example.com]")
	c.check("count(*)=1 AND min(to_address)='new@example.com' FROM email_outbox")
	v.chat(400, addressPath, `{"email":"wrong"}`)
	user := c.chatter(c.widgetToken(`"user_id":"signed"`))
	user.chat(403, addressPath, typedBody)
	equal(t, "signed in", address(user), "map[ask:false]")
	c.ada.want(200, "PUT", "/contacts/"+c.lead, `{"email":"known@example.com"}`)
	v.chat(409, addressPath, typedBody)
	equal(t, "teammate", address(v), "map[ask:false]")
	c.check("email='known@example.com' AND NOT email_typed FROM contacts WHERE id=$1", c.lead)
	other := c.chatter(c.visitor(c.ada.contact(`{"role":"lead"}`)))
	for i := range 10 {
		other.chat(204, addressPath, fmt.Sprintf(`{"email":"sky%d@example.com"}`, i))
	}
	other.chat(429, addressPath, typedBody)
	c.exec("UPDATE sign_in_attempts SET since=now()-interval '15 minutes', ends=now()")
	other.chat(204, addressPath, typedBody)
}

func TestWidgetAddressDuringSignIn(t *testing.T) {
	for _, op := range []struct {
		name, method, path, body string
		promote                  bool
	}{
		{"list after merge", "GET", chatsPath, "", false},
		{"write after merge", "POST", addressPath, typedBody, false},
		{"write after promotion", "POST", addressPath, typedBody, true},
	} {
		t.Run(op.name, func(t *testing.T) {
			c := newEmailChat(t)
			ctx := t.Context()
			v := c.chatter(c.visitor(c.lead))
			tx, err := c.db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if op.promote {
				if _, err := tx.Exec(ctx, "UPDATE contacts SET role='user', external_id='signed' WHERE id=$1", c.lead); err != nil {
					t.Fatal(err)
				}
			} else {
				user := c.ada.contact(`{"external_id":"signed"}`)
				if err := contacts.Merge(ctx, tx, c.lead, user, false, audit.Server); err != nil {
					t.Fatal(err)
				}
			}
			// Let Require read the old lead, then stop the request at its first conversation query.
			if _, err := tx.Exec(ctx, "LOCK TABLE conversations IN ACCESS EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- v.ask(op.method, op.path, op.body) }()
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
				t.Fatalf("after sign-in: %d %s", w.Code, w.Body)
			}
		})
	}
}
