package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/notifications"
	"github.com/occupysaas/greetwell/internal/widget"
)

func (s *site) chatsAt(n int, at time.Time) {
	s.t.Helper()
	s.exec(`INSERT INTO conversations(delivered_as,state,from_widget,widget_anonymous,created_at)
		SELECT 'customer_initiated','open',true,true,$1 FROM generate_series(1,$2::int)`, at, n)
}

func TestFlood(t *testing.T) {
	s, ada, _, _ := letters(t)
	ada.begin(ada.contact(`{"email":"lin@example.com"}`), "Hello")
	_, visitor := ada.writer()
	token := s.widgetToken(`"user_id":"jules"`)
	s.visit(200, "POST", token, fmt.Sprintf(`{"visitor":%q}`, visitor.key))
	s.chatter(token).startChat()
	now := time.Now().UTC().Truncate(time.Microsecond).Add(time.Minute)
	f := widget.Floods{DB: s.db, Now: func() time.Time { return now }}
	check := func(want string) {
		t.Helper()
		if err := f.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		equal(t, "floods", ada.notices(), want)
	}
	// The chat from before sign-in makes 49. The email, API and signed-in chat add nothing.
	s.chatsAt(48, now.Add(-30*time.Minute))
	s.chatsAt(2000, now.Add(-170*time.Hour))
	check("")
	s.chatsAt(1, now.Add(-time.Minute))
	// Fail the last write to check that the notices roll back too.
	s.exec("ALTER TABLE widget_flood ADD CHECK (reported_at IS NULL)")
	if err := f.Check(t.Context()); err == nil {
		t.Fatal("saved a report despite the constraint")
	}
	equal(t, "rolled back", ada.notices(), "")
	s.exec("ALTER TABLE widget_flood DROP CONSTRAINT widget_flood_reported_at_check")
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- f.Check(t.Context()) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	equal(t, "once", ada.notices(), "flood <nil> 50")
	s.visitorCheck("SELECT reported_at=$1 FROM widget_flood", now)
	now = now.Add(24*time.Hour - time.Minute)
	s.chatsAt(51, now.Add(-time.Minute))
	check("flood <nil> 50")
	now = now.Add(time.Minute)
	check("flood <nil> 51, flood <nil> 50")

	t.Run("busy", func(t *testing.T) {
		s := newSite(t)
		ada := s.signIn("ada@example.com")
		f := widget.Floods{DB: s.db, Now: func() time.Time { return now }}
		s.chatsAt(1680, now.Add(-168*time.Hour-time.Minute))
		s.chatsAt(50, now.Add(-time.Minute))
		if err := f.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		equal(t, "exactly five times", ada.notices(), "")
		s.chatsAt(1, now.Add(-time.Minute))
		if err := f.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		equal(t, "more", ada.notices(), "flood <nil> 51")
	})
}

func TestFloodNotices(t *testing.T) {
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	p := s.post()
	tell := func() {
		t.Helper()
		if err := pgx.BeginFunc(t.Context(), s.db, func(tx pgx.Tx) error { return notifications.TellFlood(t.Context(), tx, 73) }); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, "usual", ada.want(200, "GET", settingsPath, "").at("choices", "flood"), "all")
	equal(t, "teammate", mei.want(200, "GET", settingsPath, "").at("choices", "flood"), nil)
	mei.want(400, "PUT", settingsPath, `{"choices":{"flood":"list"}}`)
	ada.choose(`"flood":"list"`)
	tell()
	equal(t, "only Ada", mei.notices(), "")
	s.visitorCheck("SELECT count(*)=1 AND bool_and(person=1) FROM notifications WHERE kind='flood'")
	equal(t, "list", ada.notices(), "flood <nil> 73")
	r := as[noticeList](ada.want(200, "GET", noticesPath, ""))
	conversation, present := r.at("notifications", 0).(map[string]any)["conversation"]
	equal(t, "conversation is present", present, true)
	equal(t, "no conversation", conversation, nil)
	equal(t, "quiet", r.at("notifications", 0, "alert"), false)
	equal(t, "list only", len(p.sent()), 0)
	ada.choose(`"flood":"off"`)
	s.exec("UPDATE users SET administrator=true,role=NULL WHERE number=2")
	tell()
	equal(t, "off", ada.notices(), "flood <nil> 73")
	equal(t, "only Mei", mei.notices(), "flood <nil> 73")
	r = as[noticeList](mei.want(200, "GET", noticesPath, ""))
	first := r.ids("notifications")[0]
	equal(t, "popup", r.at("notifications", 0, "alert"), true)
	const link = "https://greetwell.example.com/app/team?tab=widget"
	const phrase = "Unusually many new chats from the widget: 73 in the last hour"
	got := p.sent()
	if len(got) != 1 || !strings.Contains(got[0], link) || !strings.Contains(got[0], phrase) {
		t.Fatalf("single email %q", got)
	}
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":true}`)
	equal(t, "read", mei.notices(), "")
	mei.want(204, "PUT", noticesPath+"/"+first, `{"read":false}`)
	tell()
	id := ada.begin(ada.contact(`{"email":"lin@example.com"}`), "SECRET")
	ada.assign(id, "admin", "2")
	equal(t, "together", mei.notices(), "assignment "+id+" 1, flood <nil> 73, flood <nil> 73")
	got = p.sent()
	if len(got) != 1 || !strings.Contains(got[0], link) || !strings.Contains(got[0], phrase) || !strings.Contains(got[0], "conversation="+id) {
		t.Fatalf("mixed email %q", got)
	}
	newest := mei.want(200, "GET", noticesPath, "").ids("notifications")[0]
	mei.want(204, "POST", noticesPath+"/read", fmt.Sprintf(`{"upTo":%q}`, newest))
	equal(t, "all read", mei.notices(), "")

	mei.choose(`"flood":"all"`)
	tell()
	hidden := mei.want(200, "GET", noticesPath, "").ids("notifications")[0]
	events := mei.listen()
	s.ready(events)
	s.role(ada, "all", "write_conversations")
	s.exec("SELECT pg_notify('greetwell', 'contact:last')")
	equal(t, "refresh the open bell", slices.Contains(events.before("contact last"), "notification 2"), true)
	equal(t, "hidden even among read notices", slices.Contains(mei.want(200, "GET", noticesPath, "").ids("notifications"), hidden), false)
	equal(t, "bell", mei.notices(), "")
	equal(t, "hidden choice", mei.want(200, "GET", settingsPath, "").at("choices", "flood"), nil)
	mei.want(404, "PUT", noticesPath+"/"+hidden, `{"read":true}`)
	mei.want(400, "POST", noticesPath+"/read", fmt.Sprintf(`{"upTo":%q}`, hidden))
	ada.assign(ada.begin(ada.contact(`{"email":"jo@example.com"}`), "SECRET"), "admin", "2")
	got = p.sent()
	if len(got) != 1 || strings.Contains(got[0], link) || strings.Contains(got[0], "widget") {
		t.Fatalf("after role change %q", got)
	}
	newest = mei.want(200, "GET", noticesPath, "").ids("notifications")[0]
	mei.want(204, "POST", noticesPath+"/read", fmt.Sprintf(`{"upTo":%q}`, newest))
	s.visitorCheck("SELECT read_at IS NULL FROM notifications WHERE id=$1", hidden)
	s.exec("UPDATE users SET administrator=true,role=NULL WHERE number=2")
	tell()
	s.exec("UPDATE users SET active=false WHERE number=2")
	tell()
	s.visitorCheck("SELECT count(*)=2 FROM notifications WHERE person=2 AND read_at IS NULL")
	for _, path := range []string{noticesPath, noticesPath + "/count", settingsPath} {
		mei.want(401, "GET", path, "")
	}
	equal(t, "deactivated", len(p.sent()), 0)
}
