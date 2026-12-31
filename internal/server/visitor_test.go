package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

const secretsPath = own + "/widget/secrets"

func TestWidgetSecrets(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei, anon := s.signIn("ada@example.com"), s.signIn("mei@example.com"), s.anonymous()
	verification := func(want bool) {
		equal(t, "identity verification", mei.want(200, "GET", "/me", "").at("app", "identity_verification"), want)
	}
	verification(false)
	for method, path := range map[string]string{"GET": secretsPath, "POST": secretsPath, "DELETE": secretsPath + "/1"} {
		anon.want(401, method, path, "")
		mei.want(403, method, path, "")
	}
	first := ada.want(201, "POST", secretsPath, "")
	id := first.at("id").(string)
	secret := first.at("secret").(string)
	raw, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil || len(raw) != 32 {
		t.Fatal("expected 32 random bytes in unpadded base64url")
	}
	var matches bool
	if err := s.db.QueryRow(t.Context(), "SELECT secret = $1 FROM widget_secrets WHERE id = $2", []byte(secret), id).Scan(&matches); err != nil || !matches {
		t.Fatal("stored key must be the displayed text")
	}
	verification(true)
	equal(t, "created", ada.newest(), "widget_secret_created")
	list := ada.want(200, "GET", secretsPath, "")
	entry := list.at("secrets", 0).(map[string]any)
	equal(t, "fields", len(entry), 4)
	equal(t, "id", entry["id"], id)
	equal(t, "creator", entry["createdBy"], ada.want(200, "GET", "/me", "").at("id"))
	if _, ok := entry["usedAt"]; !ok || entry["usedAt"] != nil || entry["createdAt"] == nil {
		t.Fatal("wrong creation or last use")
	}
	second := ada.want(201, "POST", secretsPath, "")
	if second.at("secret") == secret {
		t.Fatal("repeated signing secret")
	}
	conflict := ada.want(409, "POST", secretsPath, "")
	ada.want(404, "DELETE", secretsPath+"/0"+id, "")
	ada.want(204, "DELETE", secretsPath+"/"+id, "")
	ada.want(404, "DELETE", secretsPath+"/"+id, "")
	verification(true)
	ada.want(204, "DELETE", secretsPath+"/"+second.at("id").(string), "")
	verification(false)
	equal(t, "deleted", ada.newest(), "widget_secret_deleted")
	for _, r := range []reply{list, conflict, ada.want(200, "GET", logPath, "")} {
		if strings.Contains(fmt.Sprint(r.body), secret) {
			t.Fatal("signing secret disclosed")
		}
	}
}

func TestWidgetSecretsConcurrent(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	var wg sync.WaitGroup
	statuses := make(chan int, 20)
	start := make(chan struct{})
	for range cap(statuses) {
		wg.Go(func() {
			<-start
			res, err := ada.http.Post(s.url+secretsPath, "application/json", nil)
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			statuses <- res.StatusCode
		})
	}
	close(start)
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	equal(t, "created", counts[http.StatusCreated], 2)
	equal(t, "conflicts", counts[http.StatusConflict], 18)
	equal(t, "remaining", len(ada.want(200, "GET", secretsPath, "").at("secrets").([]any)), 2)
}

func (s *site) visitor(id string) string {
	secret := "gwv_" + rand.Text()
	sum := sha256.Sum256([]byte(secret))
	s.exec("INSERT INTO visitor_sessions(hash,contact_id) VALUES ($1,$2)", sum[:], id)
	return secret
}

func (s *site) checkVisitor(secret string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
	t := s.t
	t.Helper()
	service := widgetauth.Service{DB: s.db, Auth: &auth.Service{DB: s.db}}
	r := httptest.NewRequest("GET", "/widget/visitor", nil)
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	service.Require(func(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
		if status != 200 || v.User || v.Contact == "" {
			t.Error("unexpected visitor")
		}
		_, _ = w.Write([]byte(v.Contact))
		return nil
	})(w, r)
	if w.Code != status {
		t.Fatalf("status %d, want %d", w.Code, status)
	}
	if secret != "" && strings.Contains(w.Body.String(), secret) {
		t.Fatal("credential in response")
	}
	if status == 401 && (secret == "" || strings.HasPrefix(secret, "gwv_")) && !strings.Contains(w.Body.String(), "visitor_unknown") {
		t.Error("missing visitor_unknown")
	}
	return w
}

func TestVisitorAccess(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.checkVisitor("", nil, 401)
	s.checkVisitor("gwv_"+rand.Text(), nil, 401)
	u, err := url.Parse(s.url)
	if err != nil {
		t.Fatal(err)
	}
	cookies := ada.http.Jar.Cookies(u)
	if len(cookies) == 0 {
		t.Fatal("no session")
	}
	for _, cookie := range cookies {
		s.checkVisitor("", cookie, 401)
	}
	token := ada.want(201, "POST", tokensPath, `{"name":"Script"}`).at("token").(string)
	s.checkVisitor(token, nil, 401)
	lead := ada.contact(`{"role":"lead"}`)
	secret := s.visitor(lead)
	bearer := s.anonymous()
	bearer.header.Set("Authorization", "Bearer "+secret)
	for _, path := range []string{"/me", "/contacts"} {
		bearer.want(401, "GET", path, "")
	}
	s.exec("UPDATE visitor_sessions SET used_at=now()-interval '89 days'")
	equal(t, "contact", s.checkVisitor(secret, nil, 200).Body.String(), lead)
	var fresh bool
	if err := s.db.QueryRow(t.Context(), "SELECT used_at >= created_at FROM visitor_sessions").Scan(&fresh); err != nil || !fresh {
		t.Fatal("last use not updated")
	}
	s.exec("UPDATE visitor_sessions SET used_at = created_at")
	s.checkVisitor(secret, nil, 200)
	if err := s.db.QueryRow(t.Context(), "SELECT used_at = created_at FROM visitor_sessions").Scan(&fresh); err != nil || !fresh {
		t.Fatal("recent last use was rewritten")
	}
	s.exec("UPDATE contacts SET blocked=true WHERE id=$1", lead)
	s.checkVisitor(secret, nil, 403)
	s.exec("UPDATE contacts SET blocked=false,role='user' WHERE id=$1", lead)
	s.checkVisitor(secret, nil, 401)
	expired := s.visitor(ada.contact(`{"role":"lead"}`))
	s.exec("UPDATE visitor_sessions SET used_at=now()-interval '91 days'")
	s.checkVisitor(expired, nil, 401)
	deleted := ada.contact(`{"role":"lead"}`)
	secret = s.visitor(deleted)
	ada.want(200, "DELETE", "/contacts/"+deleted, "")
	s.checkVisitor(secret, nil, 401)
	merged := ada.contact(`{"role":"lead"}`)
	secret = s.visitor(merged)
	ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, merged, lead))
	s.checkVisitor(secret, nil, 401)
}

func TestVisitorLimit(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.signIn("ada@example.com").contact(`{"role":"lead"}`)
	secret := s.visitor(id)
	s.checkVisitor("", nil, 401)
	s.checkVisitor(secret, nil, 200)
	wrong := "gwv_" + rand.Text()
	for range 100 {
		s.checkVisitor(wrong, nil, 401)
	}
	w := s.checkVisitor(wrong, nil, 429)
	s.checkVisitor("invalid.token.signature", nil, 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	s.checkVisitor("", nil, 401)
	s.checkVisitor(secret, nil, 200)
}

func TestWidgetConversations(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	rosa := mei.contact(`{"email":"rosa@example.com"}`)
	other := mei.contact(`{"email":"other@example.com"}`)
	mine := mei.begin(rosa, "Hello")
	theirs := mei.begin(other, "Goodbye")
	s.exec("UPDATE conversations SET from_widget=true WHERE id IN ($1,$2)", mine, theirs)
	mei.talk(200, mine, "reply", `{"message_type":"note","type":"admin","admin_id":"2","body":"Private"}`)
	mei.begin(rosa, "Email")
	mei.want(200, "POST", "/messages", fmt.Sprintf(`{"message_type":"in_app","body":"Welcome","from":{"type":"admin","id":2},"to":{"type":"user","id":%q}}`, rosa))
	var id, kind string
	query := `SELECT string_agg(c.id::text, ','), string_agg(p.kind, ',')
		FROM conversations c JOIN conversation_parts p ON p.conversation_id=c.id
		WHERE $1::bool AND ` + widgetauth.Conversations("c", 2) + " AND " + widgetauth.PublicParts("p")
	if err := s.db.QueryRow(t.Context(), query, true, rosa).Scan(&id, &kind); err != nil {
		t.Fatal(err)
	}
	equal(t, "conversation", id, mine)
	equal(t, "public parts", kind, "source")
	for _, condition := range []string{widgetauth.Conversations("c OR true --", 1), widgetauth.PublicParts("p OR true --")} {
		if strings.Contains(condition, "OR true") {
			t.Fatal("unsafe alias")
		}
	}
}
