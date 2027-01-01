package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

const visitorPath = "/widget/visitor"

func (s *site) widgetToken(details string) string {
	key := rand.Text() + rand.Text()
	s.exec("INSERT INTO widget_secrets(secret) VALUES ($1)", []byte(key))
	encode := base64.RawURLEncoding.EncodeToString
	body := fmt.Sprintf(`{"exp":%d,%s}`, time.Now().Unix()+3600, details)
	input := encode([]byte(`{"alg":"HS256"}`)) + "." + encode([]byte(body))
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(input))
	return input + "." + encode(mac.Sum(nil))
}

func (s *site) widgetRequest(method, token, body, origin string) *httptest.ResponseRecorder {
	h, err := New(Config{DB: s.db})
	if err != nil {
		s.t.Error(err)
		return httptest.NewRecorder()
	}
	r := httptest.NewRequest(method, visitorPath, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Set-Cookie") != "" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		s.t.Error("widget uses cookies")
	}
	if w.Body.Len() > 0 && w.Header().Get("Cache-Control") != "no-store" {
		s.t.Error("cacheable visitor answer")
	}
	if token != "" && strings.Contains(w.Body.String(), token) {
		s.t.Error("credential disclosed")
	}
	return w
}

func (s *site) visit(status int, method, token, body string) reply {
	s.t.Helper()
	w := s.widgetRequest(method, token, body, "")
	if w.Code != status {
		s.t.Fatalf("%s visitor = %d, want %d", method, w.Code, status)
	}
	r := reply{t: s.t}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &r.body); err != nil {
			s.t.Fatal(err)
		}
	}
	return r
}

func (s *site) visitorCheck(sql string, args ...any) {
	s.t.Helper()
	var ok bool
	if err := s.db.QueryRow(s.t.Context(), sql, args...).Scan(&ok); err != nil {
		s.t.Fatal(err)
	}
	if !ok {
		s.t.Fatal(sql)
	}
}

func TestVisitor(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	var out output
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	secret := s.visit(201, "POST", "", "").at("secret").(string)
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(secret, "gwv_"))
	if err != nil || len(raw) < 32 || !strings.HasPrefix(secret, "gwv_") {
		t.Fatal("invalid visitor secret")
	}
	sum := sha256.Sum256([]byte(secret))
	var id string
	if err := s.db.QueryRow(t.Context(), "SELECT contact_id FROM visitor_sessions WHERE hash=$1", sum[:]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	s.visitorCheck("SELECT count(*)=1 AND bool_and(role='lead') FROM contacts")
	equal(t, "kind", s.visit(200, "GET", secret, "").at("kind"), "anonymous")
	files := ada.export(id, "")
	var contact struct{ WidgetLastUsed []time.Time }
	if err := json.Unmarshal([]byte(files["contact.json"]), &contact); err != nil || len(contact.WidgetLastUsed) != 1 {
		t.Fatal("missing widget last use")
	}
	s.visit(204, "DELETE", secret, "")
	s.visit(401, "GET", secret, "")
	out.Lock()
	defer out.Unlock()
	for _, value := range []string{secret, fmt.Sprintf("%x", sum), base64.StdEncoding.EncodeToString(sum[:])} {
		if strings.Contains(everything(files)+out.String(), value) {
			t.Fatal("visitor credential or hash disclosed")
		}
	}
}

func TestSignedInVisitor(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	token := s.widgetToken(`"user_id":42,"email":"rosa@example.com","name":"Rosa"`)
	equal(t, "contact", s.visit(200, "GET", token, "").at("contact"), false)
	s.visit(401, "POST", token+"bad", "")
	s.visitorCheck("SELECT count(*)=0 FROM contacts")
	ada := s.signIn("ada@example.com")
	ada.contact(`{"email":"rosa@example.com"}`)
	s.visit(200, "POST", token, "")
	s.visitorCheck("SELECT count(*)=2 FROM contacts")
	s.visitorCheck("SELECT role='user' AND name='Rosa' AND email='rosa@example.com' FROM contacts WHERE external_id='42'")
	s.visit(200, "POST", s.widgetToken(`"user_id":"42","name":"Rose"`), "")
	bare := s.widgetToken(`"user_id":42`)
	s.visit(200, "POST", bare, "")
	equal(t, "name", s.visit(200, "GET", bare, "").at("name"), "Rose")
	s.exec("UPDATE contacts SET blocked=true WHERE external_id='42'")
	for _, method := range []string{"GET", "POST", "DELETE"} {
		equal(t, "blocked", s.visit(403, method, token, "").at("error", "message"), "blocked")
	}
	s.visitorCheck("SELECT name='Rose' FROM contacts WHERE external_id='42'")
	id := ada.contact(`{"role":"lead","external_id":"43"}`)
	secret := s.visitor(id)
	s.visit(200, "POST", s.widgetToken(`"user_id":43`), "")
	s.visitorCheck("SELECT role='user' FROM contacts WHERE id=$1", id)
	s.visit(401, "GET", secret, "")
}

func TestVisitorSignsIn(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	lead := ada.contact(`{"role":"lead","email":"other@example.com","phone":"123","name":"Other"}`)
	ada.begin(lead, "Hello")
	ada.want(200, "POST", "/contacts/"+lead+"/notes", `{"body":"Private"}`)
	secret := s.visitor(lead)
	token := s.widgetToken(`"user_id":"new"`)
	signIn := func(secret string) { s.visit(200, "POST", token, fmt.Sprintf(`{"visitor":%q}`, secret)) }
	signIn(secret)
	s.visit(401, "GET", secret, "")
	s.visitorCheck(`SELECT email IS NULL AND phone IS NULL AND name IS NULL AND
		EXISTS(SELECT FROM conversation_contacts WHERE contact_id=c.id) AND
		EXISTS(SELECT FROM conversation_parts WHERE contact_id=c.id) AND
		EXISTS(SELECT FROM contact_notes WHERE contact_id=c.id) AND
		EXISTS(SELECT FROM log WHERE subject=c.id AND action='contact_merged' AND source='server')
		FROM contacts c WHERE external_id='new'`)
	signIn(secret)
	signIn("gwv_unknown")
	signIn(s.visitor(ada.contact(`{"external_id":"another"}`)))
	expired := s.visitor(ada.contact(`{"role":"lead"}`))
	s.exec("UPDATE visitor_sessions SET used_at=now()-interval '91 days'")
	signIn(expired)
	s.visitorCheck("SELECT count(*)=3 FROM contacts")
}

func TestVisitorSignsInConcurrent(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	token := s.widgetToken(`"user_id":"new"`)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		id := ada.contact(`{"role":"lead"}`)
		ada.begin(id, "Hello")
		body := fmt.Sprintf(`{"visitor":%q}`, s.visitor(id))
		wg.Go(func() {
			<-start
			equal(t, "sign in", s.widgetRequest("POST", token, body, "").Code, 200)
		})
	}
	close(start)
	wg.Wait()
	s.visitorCheck("SELECT count(*)=1 FROM contacts")
	s.visitorCheck("SELECT count(*)=8 FROM conversation_contacts JOIN contacts c ON contact_id=c.id WHERE external_id='new'")
}

// Wait until the merge needs a lock held by the writer.
func (s *site) signInWhileWriting(tx pgx.Tx, token, body string) <-chan int {
	t := s.t
	ctx := t.Context()
	done := make(chan int, 1)
	go func() { done <- s.widgetRequest("POST", token, body, "").Code }()
	for {
		select {
		case code := <-done:
			t.Fatalf("sign-in ended before write with %d", code)
		default:
		}
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return done
		}
	}
}

func TestVisitorSignsInDuringFirstMessage(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	lead := s.signIn("ada@example.com").contact(`{"role":"lead"}`)
	token := s.widgetToken(`"user_id":42`)
	body := fmt.Sprintf(`{"visitor":%q}`, s.visitor(lead))
	ctx := t.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The new conversation is still invisible when the merge starts.
	if _, err := tx.Exec(ctx, `WITH first AS (
		INSERT INTO conversations(delivered_as,state,from_widget) VALUES ('customer_initiated','open',true) RETURNING id
	), member AS (
		INSERT INTO conversation_contacts(conversation_id,contact_id) SELECT id,$1 FROM first
	)
	INSERT INTO conversation_parts(conversation_id,kind,public,author_type,contact_id,body_text,state)
	SELECT id,'source',true,'lead',$1,'Hello','open' FROM first`, lead); err != nil {
		t.Fatal(err)
	}
	done := s.signInWhileWriting(tx, token, body)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	equal(t, "sign in", <-done, 200)
	s.visitorCheck("SELECT count(*)=1 FROM contacts")
	s.visitorCheck(`SELECT count(*)=1 FROM conversation_parts JOIN conversation_contacts USING(conversation_id,contact_id)
		JOIN contacts c ON c.id=contact_id WHERE external_id='42'`)
}

func TestVisitorSignsInDuringReply(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	lead := ada.contact(`{"role":"lead"}`)
	user := ada.contact(`{"external_id":"42"}`)
	id := ada.begin(lead, "Hello")
	ada.talk(200, id, "customers", fmt.Sprintf(`{"admin_id":"1","customer":{"intercom_user_id":%q}}`, user))
	token := s.widgetToken(`"user_id":42,"name":"Rose"`)
	body := fmt.Sprintf(`{"visitor":%q}`, s.visitor(lead))
	ctx := t.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT FROM conversations WHERE id=$1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	done := s.signInWhileWriting(tx, token, body)
	// The foreign key takes a lock on the user while the merge waits.
	if _, err := tx.Exec(ctx, `INSERT INTO conversation_parts(conversation_id,kind,public,author_type,contact_id,body_text,state)
		VALUES ($1,'comment',true,'user',$2,'Reply','open')`, id, user); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	equal(t, "sign in", <-done, 200)
	s.visitorCheck("SELECT count(*)=2 FROM conversation_parts WHERE contact_id=$1", user)
}

func TestVisitorOrigins(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	const allowed = "https://shop.example.com"
	s.exec("UPDATE widget_settings SET allowed_origins=ARRAY[$1::text]", allowed)
	for _, method := range []string{"OPTIONS", "GET", "POST", "DELETE"} {
		equal(t, method, s.widgetRequest(method, "", "", "https://other.example.com").Code, 403)
	}
	w := s.widgetRequest("OPTIONS", "", "", allowed)
	equal(t, "preflight", w.Code, 204)
	equal(t, "origin", w.Header().Get("Access-Control-Allow-Origin"), allowed)
	for _, name := range []string{"Authorization", "Content-Type"} {
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), name) {
			t.Error(name)
		}
	}
	created := s.widgetRequest("POST", "", "", allowed)
	equal(t, "create", created.Code, 201)
	equal(t, "origin", created.Header().Get("Access-Control-Allow-Origin"), allowed)
	c := s.anonymous()
	c.header.Set("Origin", allowed)
	c.header.Set("Sec-Fetch-Site", "cross-site")
	c.want(403, "POST", sessionPath, "")
	c.want(403, "POST", "/widget/visitor/other", "")
	s.exec("UPDATE widget_settings SET enabled=false")
	for _, method := range []string{"OPTIONS", "GET", "POST", "DELETE"} {
		equal(t, method, s.widgetRequest(method, "", "", allowed).Code, 404)
	}
}

func TestVisitorCreationLimit(t *testing.T) {
	var out output
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	s := newSite(t)
	for range 30 {
		s.visit(201, "POST", "", "")
	}
	s.visit(429, "POST", "", "")
	for range 100 {
		s.visit(401, "POST", "bad.token.signature", "")
	}
	s.visit(429, "GET", "gwv_wrong", "")
	out.Lock()
	defer out.Unlock()
	if !strings.Contains(out.String(), "too many attempts") {
		t.Fatal("missing limit warning")
	}
}

func TestVisitorBlockedLead(t *testing.T) {
	for _, when := range []string{"before sign-in", "during sign-in"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			ada := s.signIn("ada@example.com")
			lead := ada.contact(`{"role":"lead"}`)
			id := ada.begin(lead, "Hello")
			token := s.widgetToken(`"user_id":42`)
			body := fmt.Sprintf(`{"visitor":%q}`, s.visitor(lead))
			const block = "UPDATE contacts SET blocked=true WHERE id=$1"
			if when == "before sign-in" {
				s.exec(block, lead)
				s.visit(200, "POST", token, body)
			} else {
				ctx := t.Context()
				tx, err := s.db.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(ctx) }()
				// The lookup sees an unblocked lead. The merge waits for the block.
				if _, err := tx.Exec(ctx, block, lead); err != nil {
					t.Fatal(err)
				}
				done := s.signInWhileWriting(tx, token, body)
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
				equal(t, "sign in", <-done, 200)
			}
			s.visitorCheck("SELECT count(*)=1 FROM contacts WHERE role='user' AND external_id='42'")
			s.visitorCheck(`SELECT blocked AND role='lead' FROM contacts c
				JOIN conversation_contacts cc ON cc.contact_id=c.id WHERE c.id=$1 AND cc.conversation_id=$2`, lead, id)
			s.visitorCheck("SELECT count(*)=0 FROM log WHERE action='contact_merged'")
		})
	}
}

func TestVisitorBodySecret(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	token := s.widgetToken(`"user_id":42`)
	const body = `{"visitor":"gwv_unknown"}`
	s.visit(200, "POST", token, body)
	s.visitorCheck("SELECT count(*)=0 FROM sign_in_attempts")
}

func TestVisitorBodySecretAfterLimit(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	token := s.widgetToken(`"user_id":42`)
	const body = `{"visitor":"gwv_unknown"}`
	for range 100 {
		s.visit(401, "GET", "gwv_wrong", "")
	}
	s.visit(429, "GET", "gwv_wrong", "")
	s.visit(200, "POST", token, body)
}

func TestVisitorMergeDetails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	lead := s.signIn("ada@example.com").contact(`{"role":"lead"}`)
	s.exec("UPDATE contacts SET unsubscribed_from_emails=true, last_seen_at=now() WHERE id=$1", lead)
	s.visit(200, "POST", s.widgetToken(`"user_id":42`), fmt.Sprintf(`{"visitor":%q}`, s.visitor(lead)))
	s.visitorCheck("SELECT count(*)=1 FROM contacts")
	s.visitorCheck("SELECT NOT unsubscribed_from_emails AND last_seen_at IS NULL FROM contacts WHERE external_id='42'")
}

func TestVisitorStoredName(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	ada.contact(`{"external_id":"42","name":"Rose"}`)
	ada.contact(`{"external_id":"43"}`)
	other := s.widgetToken(`"user_id":43,"name":"Token name"`)
	equal(t, "no stored name", s.visit(200, "GET", other, "").at("name"), nil)
	token := s.widgetToken(`"user_id":42`)
	for _, method := range []string{"POST", "GET"} {
		equal(t, method, s.visit(200, method, token, "").at("name"), "Rose")
	}
}

func TestVisitorCleanup(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.visit(201, "POST", "", "")
	s.exec("UPDATE visitor_sessions SET used_at=now()-interval '89 days'")
	s.exec(`INSERT INTO visitor_sessions(hash,contact_id,used_at)
		SELECT sha256(i::text::bytea),contact_id,now()-i*interval '1 day'
		FROM visitor_sessions CROSS JOIN generate_series(91,1091) i`)
	s.visit(201, "POST", "", "")
	s.visitorCheck("SELECT count(*)=3 FROM visitor_sessions")
	s.visitorCheck("SELECT count(*)=1 FROM visitor_sessions WHERE hash=sha256('91')")
	s.visitorCheck("SELECT count(*)=1 FROM visitor_sessions WHERE used_at BETWEEN now()-interval '90 days' AND now()-interval '88 days'")
	s.visit(201, "POST", "", "")
	s.visitorCheck("SELECT count(*)=0 FROM visitor_sessions WHERE used_at <= now()-interval '90 days'")
}
