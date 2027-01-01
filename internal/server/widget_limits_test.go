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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/retention"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func TestCountersEnd(t *testing.T) {
	s := newSite(t)
	s.exec(`INSERT INTO sign_in_attempts(key,failures,since,ends) VALUES
		('daily',1,now()-interval '1 hour',now()+interval '23 hours'),
		('ended',1,now()-interval '1 hour',now()-interval '45 minutes')`)
	s.signIn("ada@example.com")
	s.visitorCheck("SELECT count(*)=1 FROM sign_in_attempts WHERE key=$1", attemptKey("network", "127.0.0.1"))
	s.visitorCheck("SELECT count(*)=1 FROM sign_in_attempts WHERE key='daily'")
	s.visitorCheck("SELECT count(*)=0 FROM sign_in_attempts WHERE key='ended'")
}

func checkWidgetWait(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	equal(t, "limited", w.Code, 429)
	equal(t, "exposed", w.Header().Get("Access-Control-Expose-Headers"), "Retry-After")
	if w.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Fatal("no allowed origin")
	}
	wait, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || wait < 1 {
		t.Fatal("missing retry time")
	}
	return wait
}

func attemptKey(kind, subject string) []byte {
	sum := sha256.Sum256([]byte(kind + "\x00" + subject))
	return sum[:]
}

func (s *site) widgetNetwork() string {
	var key []byte
	if err := s.db.QueryRow(s.t.Context(), "SELECT key FROM widget_key").Scan(&key); err != nil {
		s.t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("192.0.2.1"))
	return string(mac.Sum(nil))
}

func (s *site) seedDaily(kind, subject string, used int) {
	s.exec(`INSERT INTO sign_in_attempts(key,failures,since,ends)
		VALUES ($1,$2,now()-interval '18 hours',now()+interval '6 hours')`, attemptKey(kind, subject), used)
}

func widgetUpload(mb int) string {
	return fmt.Sprintf(`{"sentId":%q,"files":[{"name":"a","type":"text/plain","data":%q}]}`, rand.Text(), base64.StdEncoding.EncodeToString(make([]byte, mb<<20)))
}

func TestDailyLimits(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	var id string
	if err := s.db.QueryRow(t.Context(), "SELECT contact_id FROM visitor_sessions").Scan(&id); err != nil {
		t.Fatal(err)
	}
	network := s.widgetNetwork()
	for _, c := range []struct {
		kind, subject string
		used          int
	}{
		{"visitor-day", "contact:" + id, 299}, {"widget-day", network, 1999},
		{"visitor-bytes", "contact:" + id, 90 << 20}, {"widget-bytes", network, 490 << 20},
		{"widget-new-day", network, 199},
	} {
		t.Run(c.kind, func(t *testing.T) {
			s.exec("DELETE FROM sign_in_attempts")
			s.seedDaily(c.kind, c.subject, c.used)
			send := func(mb int) *httptest.ResponseRecorder {
				if c.kind == "widget-new-day" {
					return s.widgetRequest("POST", "", "", "")
				}
				body := strings.Replace(firstBody, "0123456789_a-ZXY", rand.Text(), 1)
				if strings.HasSuffix(c.kind, "bytes") {
					body = widgetUpload(mb)
				}
				return v.ask("POST", chatsPath, body)
			}
			equal(t, "last allowed", send(9).Code, 201)
			wait := checkWidgetWait(t, send(2))
			if wait <= 900 || wait > 21600 {
				t.Fatalf("daily wait %d", wait)
			}
			if strings.HasSuffix(c.kind, "bytes") {
				equal(t, "remaining MB", send(1).Code, 201)
			}
			s.exec("UPDATE sign_in_attempts SET failures=300 WHERE ends-since=interval '15 minutes'")
			if checkWidgetWait(t, send(1)) <= 900 {
				t.Fatal("short wait hid daily limit")
			}
			s.exec("UPDATE sign_in_attempts SET since=since-interval '1 day', ends=ends-interval '1 day'")
			equal(t, "after expiry", send(1).Code, 201)
		})
	}
}

func (s *site) attemptSnapshot() string {
	var state string
	if err := s.db.QueryRow(s.t.Context(), "SELECT coalesce(jsonb_agg(a ORDER BY key)::text,'') FROM sign_in_attempts a").Scan(&state); err != nil {
		s.t.Fatal(err)
	}
	return state
}

func TestLimitsCountOnlyWhatHappened(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	other := v
	other.key = s.visit(201, "POST", "", "").at("secret").(string)
	v.chat(201, chatsPath, firstBody)
	before := s.attemptSnapshot()
	v.chat(201, chatsPath, firstBody)
	v.chat(400, chatsPath, widgetUpload(11))
	s.exec("ALTER TABLE visitor_sessions ADD CHECK(false) NOT VALID")
	s.visit(500, "POST", "", "")
	if s.attemptSnapshot() != before {
		t.Fatal("retry or failure spent a slot")
	}
	s.exec("DELETE FROM sign_in_attempts")
	s.seedDaily("widget-day", s.widgetNetwork(), 1999)
	results := make(chan int, 2)
	start := make(chan struct{})
	for _, a := range []chatter{v, other} {
		go func() {
			<-start
			results <- a.ask("POST", chatsPath, strings.Replace(firstBody, "0123456789_a-ZXY", rand.Text(), 1)).Code
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == 201 && b == 429 || a == 429 && b == 201) {
		t.Fatalf("last slot: %d, %d", a, b)
	}
	before = s.attemptSnapshot()
	v.chat(429, chatsPath, strings.Replace(fileBody, "0123456789_a-ZXY", rand.Text(), 1))
	if s.attemptSnapshot() != before {
		t.Fatal("refusal spent a slot")
	}
	s.visitorCheck("SELECT count(*)=4 AND sum(failures)=2003 FROM sign_in_attempts")
}

func TestSignedInLimits(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	user := v
	user.key = s.widgetToken(`"user_id":41`)
	for range 600 {
		user.chat(200, unreadPath, "")
	}
	user.chat(429, chatsPath, "")
	other := user
	other.key = s.widgetToken(`"user_id":42`)
	other.chat(200, unreadPath, "")
	s.visit(200, "POST", user.key, "")
	user.chat(429, unreadPath, "")
	n := s.widgetNetwork()
	s.seedDaily("widget-day", n, 2000)
	s.seedDaily("widget-bytes", n, 500<<20)
	v.chat(429, chatsPath, fileBody)
	user.chat(201, chatsPath, fileBody)
	s.visitorCheck("SELECT sum(failures)=2000+500*1048576 FROM sign_in_attempts WHERE key IN ($1,$2)", attemptKey("widget-day", n), attemptKey("widget-bytes", n))
	s.visitorCheck("SELECT failures=1 FROM sign_in_attempts WHERE key=$1", attemptKey("visitor-day", "user:41"))
	s.visitorCheck("SELECT failures=1 FROM sign_in_attempts WHERE key=$1", attemptKey("widget-send", n))
}

func (s *site) checkWidgetLog(expectWarning bool) func() {
	var out output
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	return func() {
		slog.SetDefault(old)
		n := s.widgetNetwork()
		out.Lock()
		defer out.Unlock()
		if expectWarning && !strings.Contains(out.String(), "too many attempts in the widget") {
			s.t.Fatal("missing widget warning")
		}
		for _, secret := range []string{"192.0.2.1", n, fmt.Sprintf("%x", n), fmt.Sprint([]byte(n)), base64.StdEncoding.EncodeToString([]byte(n))} {
			if strings.Contains(out.String(), secret) {
				s.t.Fatal("network disclosed")
			}
		}
	}
}

func TestNetworksStaySecret(t *testing.T) {
	s := newSite(t)
	defer s.checkWidgetLog(true)()
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	n := s.widgetNetwork()
	v.chat(201, chatsPath, fileBody)
	bad := v
	bad.key = "gwv_wrong"
	for range 100 {
		bad.chat(401, visitorPath, "")
	}
	checkWidgetWait(t, bad.ask("GET", visitorPath, ""))
	s.exec("UPDATE sign_in_attempts SET failures=1000000000")
	checkWidgetWait(t, v.ask("POST", visitorPath, ""))
	checkWidgetWait(t, v.ask("POST", chatsPath, strings.Replace(fileBody, "0123456789_a-ZXY", rand.Text(), 1)))
	for _, kind := range []string{"widget-new", "widget-new-day", "widget-guess", "widget-send", "widget-files", "widget-day", "widget-bytes"} {
		s.visitorCheck("SELECT count(*)=0 FROM sign_in_attempts WHERE key=$1", attemptKey(kind, "192.0.2.1"))
		s.visitorCheck("SELECT count(*)=1 FROM sign_in_attempts WHERE key=$1", attemptKey(kind, n))
	}
}

func TestHiddenWidgetNetwork(t *testing.T) {
	s := newSite(t)
	v := s.chatter("")
	h := v.h
	v.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", "192.0.2.1")
		h.ServeHTTP(w, r)
	})
	w := v.ask("POST", visitorPath, "")
	equal(t, "created", w.Code, 201)
	var data map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	v.key = data["secret"]
	for range 5 {
		v.chat(201, chatsPath, strings.Replace(fileBody, "0123456789_a-ZXY", rand.Text(), 1))
	}
	v.chat(429, chatsPath, fileBody)
	for range 600 {
		v.chat(200, unreadPath, "")
	}
	v.chat(429, unreadPath, "")
	s.visitorCheck("SELECT count(*)=4 FROM sign_in_attempts")
	s.visitorCheck("SELECT count(*)=0 FROM widget_key")
}

func TestWidgetReads(t *testing.T) {
	s := newSite(t)
	defer s.checkWidgetLog(false)()
	now := time.Unix(100, 0)
	accounts := &auth.Service{DB: s.db, ReadClock: func() time.Time { return now }}
	h, err := routes(Config{DB: s.db}, accounts)
	if err != nil {
		t.Fatal(err)
	}
	v := chatter{s, h, s.visit(201, "POST", "", "").at("secret").(string), "https://example.org"}
	for _, path := range []string{unreadPath, chatsPath, chatsPath + "/1", filePath + "1", awayPath} {
		equal(t, "preflight", v.ask("OPTIONS", path, "").Code, 204)
	}
	for range 598 {
		v.chat(200, unreadPath, "")
	}
	v.chat(200, chatsPath, "")
	v.chat(404, chatsPath+"/1", "")
	for range 200 {
		v.chat(404, filePath+"1", "")
	}
	for _, path := range []string{chatsPath, chatsPath + "/1", unreadPath, filePath + "1"} {
		equal(t, path, checkWidgetWait(t, v.ask("GET", path, "")), 900)
	}

	// Fill all but one network slot without repeating database reads.
	v.key = s.visit(201, "POST", "", "").at("secret").(string)
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	for _, c := range []struct {
		kind, path    string
		limit, status int
	}{
		{"read", unreadPath, 6000, 200},
		{"read", chatsPath, 6000, 200},
		{"read", chatsPath + "/1", 6000, 404},
		{"file", filePath + "1", 2000, 404},
		{"settings", "/widget/config", 6000, 200},
		{"help", widgetHelpSearch, 6000, 200},
		{"away", awayPath, 6000, 200},
	} {
		if c.kind == "read" {
			now = now.Add(15 * time.Minute)
		}
		for range c.limit - 1 {
			if err := accounts.LimitRead(w, r, c.kind, "", 0, c.limit); err != nil {
				t.Fatal(c.path, err)
			}
		}
		if c.kind != "settings" && c.kind != "help" {
			equal(t, "preflight", v.ask("OPTIONS", c.path, "").Code, 204)
		}
		v.chat(c.status, c.path, "")
		equal(t, c.path, checkWidgetWait(t, v.ask("GET", c.path, "")), 900)
	}
	now = now.Add(10 * time.Minute)
	equal(t, "remaining", checkWidgetWait(t, v.ask("GET", awayPath, "")), 300)
	now = now.Add(5 * time.Minute)
	v.chat(200, awayPath, "")
}

func TestWidgetCounterCleanup(t *testing.T) {
	s := newSite(t)
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	s.exec(`INSERT INTO sign_in_attempts(key,failures,since,ends)
		VALUES ('ended',1,now()-interval '1 hour',now()-interval '45 minutes')`)
	v.startChat()
	s.visitorCheck("SELECT count(*)=1 FROM sign_in_attempts WHERE key='ended'")
	if err := retention.Clean(t.Context(), s.db); err != nil {
		t.Fatal(err)
	}
	s.visitorCheck("SELECT count(*)=0 FROM sign_in_attempts WHERE key='ended'")
	s.visitorCheck("SELECT count(*)=6 FROM sign_in_attempts")
}

// Upgrade a running site with an active counter and an older chat.
func TestWidgetAbuseMigration(t *testing.T) {
	db, err := pgxpool.New(t.Context(), storetest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &site{t: t, db: db}
	files, err := filepath.Glob("../store/migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(path) == "0021_widget_abuse.sql" {
			s.exec(`INSERT INTO sign_in_attempts(key, failures, since) VALUES ('old', 1, now());
				INSERT INTO conversations(delivered_as, state, from_widget)
				VALUES ('customer_initiated', 'open', true), ('customer_initiated', 'open', false)`)
			s.exec(string(sql))
			break
		}
		s.exec(string(sql))
	}
	s.visitorCheck("SELECT ends = since + interval '15 minutes' FROM sign_in_attempts")
	s.exec("UPDATE sign_in_attempts SET failures = 3000000000")
	s.visitorCheck("SELECT count(*)=2 AND bool_and(widget_anonymous=from_widget) FROM conversations")
	s.visitorCheck("SELECT count(*)=1 AND bool_and(reported_at IS NULL) FROM widget_flood")
	s.addUser("ada@example.com", "Ada", true)
	s.exec(`INSERT INTO contacts(id,role) VALUES ('111111111111111111111111','lead');
		INSERT INTO visitor_networks(contact_id,network,mark) SELECT id,'n','mark' FROM contacts;
		INSERT INTO network_blocks(network,contact_id,by,since,until)
			SELECT 'n',contacts.id,users.number,now(),now()+interval '24 hours' FROM contacts,users;
		INSERT INTO notification_settings(person,kind,choice) SELECT number,'flood','list' FROM users;
		INSERT INTO notifications(person,kind,alert) SELECT number,'flood',true FROM users`)
	for _, sql := range []string{
		"INSERT INTO widget_flood DEFAULT VALUES",
		"UPDATE notifications SET kind='message'",
		"UPDATE notifications SET conversation_id=(SELECT min(id) FROM conversations)",
		"INSERT INTO network_blocks(network,contact_id,since,until) SELECT network,contact_id,since,until FROM network_blocks",
	} {
		if _, err := db.Exec(t.Context(), sql); err == nil {
			t.Errorf("accepted %s", sql)
		}
	}
	s.exec("DELETE FROM contacts; DELETE FROM users")
	s.visitorCheck("SELECT count(*)=0 FROM visitor_networks")
	s.visitorCheck("SELECT contact_id IS NULL AND by IS NULL FROM network_blocks")
}

func TestWidgetRefusesPrograms(t *testing.T) {
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	v := s.chatter(s.visit(201, "POST", "", "").at("secret").(string))
	const script = `{"name":"report.pdf","type":"text/plain","data":"IyE="}`
	const plain = `{"name":"report.pdf","type":"text/plain","data":"YQ=="}`
	const exe = `{"name":"a.exe","type":"text/plain","data":"YQ=="}`
	refused := func(path, uploads, positions string) {
		t.Helper()
		before := s.attemptSnapshot()
		r := v.chat(400, path, fmt.Sprintf(`{"sentId":%q,"text":"Keep","files":[%s]}`, rand.Text(), uploads))
		equal(t, "reason", r.at("error", "message"), "program")
		equal(t, "positions", r.at("error", "fields", "files"), positions)
		if before != s.attemptSnapshot() {
			t.Fatal("refusal spent a slot")
		}
		s.visitorCheck("SELECT count(*)=0 FROM conversation_files")
		s.visitorCheck("SELECT count(*)=0 FROM conversation_parts WHERE body_text='Keep'")
	}
	refused(chatsPath, exe+","+plain+","+script, "0,2")
	s.visitorCheck("SELECT count(*)=0 FROM conversations")
	id := v.startChat()
	refused(chatsPath+"/"+id+"/messages", plain+","+script, "1")
	s.visitorCheck("SELECT count(*)=1 FROM widget_messages")

	ada.talk(200, id, "reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Here","attachment_files":[{"name":"report.pdf","content_type":"text/plain","data":"IyE="}]}`)
	s.visitorCheck("SELECT count(*)=1 FROM conversation_files")
	raw := "From: Sam <sam@example.com>\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
		"--x\r\nContent-Type: text/plain\r\n\r\nHere\r\n--x\r\nContent-Type: text/plain\r\n" +
		"Content-Disposition: attachment; filename=report.pdf\r\n\r\n#!\r\n--x--\r\n"
	mail, err := mailbox.ParseRaw([]byte(raw))
	if err != nil || len(mail.Attachments) != 1 || string(mail.Attachments[0].Data) != "#!" {
		t.Fatalf("email attachment missing, error %v", err)
	}
}
