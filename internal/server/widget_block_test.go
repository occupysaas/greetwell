package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/retention"
)

const networksPath = own + "/widget/networks"

func blockPath(id string) string { return own + "/contacts/" + id + "/block" }

func (c *client) writer() (string, chatter) {
	id := c.contact(`{"role":"lead","name":"Jules"}`)
	v := c.site.chatter(c.site.visitor(id))
	v.startChat()
	return id, v
}

func (c *client) markFor(id string) string {
	c.site.t.Helper()
	mark, _ := c.want(200, "GET", own+"/contacts/"+id, "").at("network").(string)
	if mark == "" {
		c.site.t.Fatal("missing network mark")
	}
	return mark
}

func (c *client) blockNetwork(id string) {
	c.site.t.Helper()
	c.want(204, "POST", blockPath(id), fmt.Sprintf(`{"network":%q}`, c.markFor(id)))
}

func (v chatter) elsewhere(hidden bool) chatter {
	h := v.h
	v.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.0.2.2:1234"
		if hidden {
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("X-Forwarded-For", "192.0.2.1")
		}
		h.ServeHTTP(w, r)
	})
	return v
}

func TestBlockNetwork(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id, v := ada.writer()
	_, early := ada.writer()
	unused := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	late := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	ada.blockNetwork(id)
	s.visitorCheck("SELECT until-since=interval '24 hours' FROM network_blocks")
	before := s.attemptSnapshot()
	equal(t, "new", s.visit(403, "POST", "", "").at("error", "message"), "blocked")
	if s.attemptSnapshot() != before {
		t.Fatal("blocked visitor spent a slot")
	}
	path := chatsPath + "/" + late.elsewhere(false).startChat() + "/messages"
	before = s.attemptSnapshot()
	for _, a := range []chatter{v, unused, late} {
		equal(t, "blocked", a.chat(403, chatsPath, firstBody).at("error", "message"), "blocked")
	}
	equal(t, "reply", late.chat(403, path, firstBody).at("error", "message"), "blocked")
	if s.attemptSnapshot() != before {
		t.Fatal("blocked message spent a slot")
	}
	late.origin = "https://shop.example.com"
	for _, w := range []*httptest.ResponseRecorder{
		s.widgetRequest("POST", "", "", "https://shop.example.com"),
		late.ask("POST", path, firstBody),
	} {
		equal(t, "blocked", w.Code, 403)
		equal(t, "exposed", w.Header().Get("Access-Control-Expose-Headers"), "Retry-After")
		if w.Header().Get("Access-Control-Allow-Origin") == "" {
			t.Fatal("missing allowed origin")
		}
	}
	s.visitorCheck("SELECT count(*)=3 AND bool_and(widget_anonymous) FROM conversations")
	early.startChat()
	user := s.chatter(s.widgetToken(`"user_id":"jules"`))
	s.visit(200, "POST", user.key, "")
	signed := user.startChat()
	s.visitorCheck("SELECT NOT widget_anonymous FROM conversations WHERE id=$1", signed)
	s.visitorCheck("SELECT count(*)=3 FROM visitor_networks")
	public := s.chatter("")
	public.chat(200, "/widget/config", "")
	public.chat(200, awayPath, "")
	equal(t, "another network", public.elsewhere(false).ask("POST", visitorPath, "").Code, 201)
	s.exec("UPDATE network_blocks SET until=now()-interval '1 second'")
	ada.want(404, "DELETE", networksPath+"/1", "")
	s.chatter(s.visit(201, "POST", "", "").at("secret").(string)).startChat()
	unused.startChat()
	late.chat(201, path, firstBody)
	v.chat(403, chatsPath, firstBody)
	ada.want(204, "DELETE", blockPath(id), "")
	v.startChat()
}

func TestBlockTwice(t *testing.T) {
	for _, what := range []string{"unblock", "expire", "renew", "gap", "lift", "delete", "merge"} {
		t.Run(what, func(t *testing.T) {
			s := newSite(t)
			ada := s.signIn("ada@example.com")
			a, _ := ada.writer()
			b, v := ada.writer()
			c := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
			ada.blockNetwork(a)
			s.exec("UPDATE network_blocks SET since=now()-interval '1 hour', until=now()+interval '25 hours'")
			c.elsewhere(false).startChat()
			ada.blockNetwork(b)
			s.visitorCheck("SELECT count(*)=2 AND min(since)=max(since) FROM network_blocks")
			list := ada.want(200, "GET", networksPath, "")
			equal(t, "groups", len(list.at("networks").([]any)), 1)
			equal(t, "id", list.at("networks", 0, "id"), "2")
			equal(t, "until", list.at("networks", 0, "until"), list.at("networks", 0, "blocks", 1, "until"))
			equal(t, "by", list.at("networks", 0, "blocks", 0, "by"), "Ada Bello")
			equal(t, "contact", list.at("networks", 0, "blocks", 0, "contact", "id"), b)
			equal(t, "name", list.at("networks", 0, "blocks", 0, "contact", "name"), "Jules")
			switch what {
			case "unblock":
				ada.want(204, "DELETE", blockPath(a), "")
				s.visitorCheck("SELECT count(*)=1 AND min(contact_id)=$1 FROM network_blocks", b)
			case "expire":
				s.exec("UPDATE network_blocks SET until=now() WHERE contact_id=$1", a)
				ada.want(404, "DELETE", networksPath+"/1", "")
				equal(t, "active", len(ada.want(200, "GET", networksPath, "").at("networks", 0, "blocks").([]any)), 1)
			case "renew":
				s.exec("UPDATE network_blocks SET until=now()+interval '1 hour'")
				ada.blockNetwork(b)
				s.visitorCheck("SELECT count(*)=2 AND min(since)=max(since) AND max(until)>now()+interval '23 hours' FROM network_blocks")
			case "gap":
				s.exec("UPDATE network_blocks SET until=now()")
				ada.want(204, "DELETE", blockPath(b), "")
				v.startChat()
				ada.blockNetwork(b)
				s.visitorCheck("SELECT since>now()-interval '1 hour' FROM network_blocks WHERE contact_id=$1", b)
				c.startChat()
				return
			case "delete", "merge":
				if what == "delete" {
					ada.want(200, "DELETE", "/contacts/"+a, "")
				} else {
					user := ada.contact(`{"external_id":"into"}`)
					ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, a, user))
				}
				equal(t, "deleted", ada.want(200, "GET", networksPath, "").at("networks", 0, "blocks", 1, "contact"), nil)
				ada.want(204, "DELETE", networksPath+"/2", "")
				s.visitorCheck("SELECT count(*)=1 FROM log WHERE action='network_unblocked' AND subject IS NULL AND label IS NULL")
				return
			case "lift":
				ada.want(204, "DELETE", networksPath+"/1", "")
				ada.want(404, "DELETE", networksPath+"/2", "")
				s.visitorCheck("SELECT count(*)=0 FROM network_blocks")
				s.visitorCheck("SELECT count(*)=4 AND count(distinct subject)=2 AND bool_and(label IS NULL) FROM log WHERE action LIKE 'network_%'")
				c.startChat()
				return
			}
			c.chat(403, chatsPath, firstBody)
			s.visit(403, "POST", "", "")
		})
	}
}

func TestBlockChangedNetwork(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id, v := ada.writer()
	original := ada.markFor(id)
	v.startChat()
	equal(t, "same", ada.markFor(id), original)
	stale := func(mark string) {
		t.Helper()
		equal(t, "changed", ada.want(409, "POST", blockPath(id), fmt.Sprintf(`{"network":%q}`, mark)).at("error", "message"), "network_changed")
		s.visitorCheck("SELECT NOT blocked AND NOT EXISTS(SELECT FROM network_blocks) FROM contacts WHERE id=$1", id)
	}
	v.elsewhere(false).startChat()
	stale(original)
	v.startChat()
	stale(original)
	mark := ada.markFor(id)
	v.elsewhere(true).startChat()
	stale(mark)
	s.visitorCheck("SELECT count(*)=0 FROM visitor_networks")
	v.startChat()
	mark = ada.markFor(id)
	s.exec("UPDATE visitor_networks SET at=now()-interval '25 hours'")
	details := ada.want(200, "GET", own+"/contacts/"+id, "")
	if mark, ok := details.body.(map[string]any)["network"]; !ok || mark != nil {
		t.Fatal("expired network must be null")
	}
	stale(mark)
	v.startChat()
	stale(mark)
	other, _ := ada.writer()
	stale(ada.markFor(other))
	ada.want(204, "POST", blockPath(id), `{}`)
	s.visitorCheck("SELECT count(*)=0 FROM network_blocks")
	ada.blockNetwork(id)
	ada.blockNetwork(id)
	s.visitorCheck("SELECT count(*)=1 FROM network_blocks")
	ada.want(200, "PUT", "/contacts/"+other, `{"role":"user","external_id":"now-user"}`)
	s.visitorCheck("SELECT count(*)=0 FROM visitor_networks WHERE contact_id=$1", other)
}

func TestBlockAccess(t *testing.T) {
	s := newSite(t)
	defer s.checkWidgetLog(false)()
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	a, _ := ada.writer()
	b, _ := ada.writer()
	mark := ada.markFor(a)
	if mark == ada.markFor(b) {
		t.Fatal("shared mark")
	}
	s.role(ada, "none", "see_contacts")
	mei.want(403, "POST", blockPath(a), fmt.Sprintf(`{"network":%q}`, mark))
	mei.want(403, "GET", networksPath, "")
	mei.want(403, "DELETE", networksPath+"/1", "")
	equal(t, "compatible", ada.want(200, "POST", "/contacts/"+a+"/block", "").at("blocked"), true)
	s.visitorCheck("SELECT count(*)=0 FROM network_blocks")
	token := s.withToken("ada@example.com", ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string))
	token.blockNetwork(a)
	token.want(403, "GET", networksPath, "")
	token.want(403, "DELETE", networksPath+"/1", "")
	s.visitorCheck("SELECT subject=$1 AND label IS NULL FROM log WHERE action='network_blocked'", a)
	n := s.widgetNetwork()
	compatible := ada.want(200, "GET", "/contacts/"+a, "")
	outside := fmt.Sprint(compatible.body, ada.export(a, ""), ada.want(200, "GET", networksPath, "").body, ada.want(200, "GET", logPath, "").body)
	if strings.Contains(outside, mark) || compatible.at("network") != nil {
		t.Fatal("mark disclosed")
	}
	all := outside + fmt.Sprint(ada.want(200, "GET", own+"/contacts/"+a, "").body)
	for _, secret := range []string{"192.0.2.1", n, fmt.Sprintf("%x", n), base64.StdEncoding.EncodeToString([]byte(n))} {
		if strings.Contains(all, secret) {
			t.Fatal("network disclosed")
		}
	}
}

func TestBlockEarlierChat(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id, _ := ada.writer()
	other, v := ada.writer()
	s.exec("DELETE FROM conversation_contacts WHERE contact_id=$1", other)
	ada.begin(other, "Hello")
	ada.blockNetwork(id)
	v.chat(403, chatsPath, firstBody)
	v.elsewhere(true).startChat()
}

func TestBlockNetworkTransaction(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id, v := ada.writer()
	mark := ada.markFor(id)
	s.exec("ALTER TABLE widget_messages ADD CHECK(false) NOT VALID")
	v.elsewhere(false).chat(500, chatsPath, firstBody)
	equal(t, "rolled back", ada.markFor(id), mark)
	s.visitorCheck("SELECT network=$1 FROM visitor_networks WHERE contact_id=$2", []byte(s.widgetNetwork()), id)
}

func TestBlockCleanup(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	equal(t, "visible", ada.want(200, "GET", networksPath, "").at("hidden"), false)
	ada.header.Set("X-Forwarded-For", "192.0.2.1")
	equal(t, "hidden", ada.want(200, "GET", networksPath, "").at("hidden"), true)
	ada.header.Del("X-Forwarded-For")
	a, _ := ada.writer()
	b, _ := ada.writer()
	ada.blockNetwork(a)
	ada.blockNetwork(b)
	s.exec("UPDATE visitor_networks SET at=now()-interval '24 hours' WHERE contact_id=$1", a)
	s.exec("UPDATE network_blocks SET until=now() WHERE contact_id=$1", b)
	if err := retention.Clean(t.Context(), s.db); err != nil {
		t.Fatal(err)
	}
	s.visitorCheck("SELECT count(*)=1 AND min(contact_id)=$1 FROM visitor_networks", b)
	s.visitorCheck("SELECT count(*)=1 AND min(contact_id)=$1 FROM network_blocks", a)
	s.visitorCheck("SELECT count(*)=0 FROM log WHERE action='network_unblocked'")
}

func TestBlockDuringMerge(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	id, v := ada.writer()
	path := chatsPath + "/" + v.startChat() + "/messages"
	user := ada.contact(`{"external_id":"into"}`)
	mark := ada.markFor(id)
	start := make(chan struct{})
	merge, send, block := make(chan int, 1), make(chan int, 1), make(chan int, 1)
	go func() {
		<-start
		merge <- ada.status("POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, id, user))
	}()
	go func() { <-start; send <- v.ask("POST", path, firstBody).Code }()
	go func() { <-start; block <- ada.status("POST", blockPath(id), fmt.Sprintf(`{"network":%q}`, mark)) }()
	close(start)
	equal(t, "merge", <-merge, 200)
	if got := <-send; got != 201 && got != 401 && got != 403 && got != 404 {
		t.Errorf("send %d", got)
	}
	if got := <-block; got != 204 && got != 404 {
		t.Errorf("block %d", got)
	}
	s.visitorCheck("SELECT count(*)=0 FROM visitor_networks")
}
