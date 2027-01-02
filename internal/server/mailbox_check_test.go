package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mail/mailtest"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

const boxes = "/api/greetwell/1/mailboxes"
const supportBox = `{"name":"Support","address":"support@example.com","reply_domain":"mail.example.com"}`

type checkDNS struct {
	key  string
	down bool
	hold chan struct{}
}

func (d *checkDNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	if d.down {
		return nil, context.DeadlineExceeded
	}
	if strings.Contains(name, "._domainkey.") {
		return []string{d.key}, nil
	}
	if name == "_dmarc.example.com." {
		if d.hold != nil {
			select {
			case <-d.hold:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return []string{"v=DMARC1; p=reject; adkim=s"}, nil
	}
	return nil, nil
}

func (d *checkDNS) LookupMX(context.Context, string) ([]*net.MX, error) {
	if d.down {
		return nil, context.DeadlineExceeded
	}
	return []*net.MX{{Host: "mx.example.com."}}, nil
}

func (d *checkDNS) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	if d.down {
		return nil, context.DeadlineExceeded
	}
	return nil, nil
}

type checkSite struct {
	*site
	admin, in *client
	path      string
	smtp      *mailtest.Server
	sender    *mail.Sender
	key       ed25519.PrivateKey
	seconds   atomic.Int64
}

func newCheckSite(t *testing.T, d *checkDNS, send bool) *checkSite {
	t.Helper()
	c := &checkSite{site: &site{t: t, db: storetest.New(t)}, smtp: mailtest.New(t)}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c.key = key
	d.key = "v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(pub)
	if send {
		c.sender, err = mail.New(mail.Config{Addr: c.smtp.Addr, From: "notifications@example.com", TLS: "off"}, "https://help.example.com")
		if err != nil {
			t.Fatal(err)
		}
	}
	c.seconds.Store(1798761600)
	handler, err := New(Config{App: fstest.MapFS{}, DB: c.db, Live: running(t, c.db), Email: send, Mail: c.sender, Lookups: d, MailboxNow: func() time.Time { return time.Unix(c.seconds.Load(), 0) }})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c.url = srv.URL
	c.addUser("ada@example.com", "Ada Bello", true)
	c.admin = c.signIn("ada@example.com")
	mb := c.admin.want(201, "POST", boxes, supportBox)
	if b, ok := mb.body.(map[string]any)["check"]; !ok || b != nil {
		t.Fatal("expected null check")
	}
	c.path = boxes + "/" + mb.at("id").(string)
	c.in = c.anonymous()
	c.in.header.Set("Authorization", "Bearer "+mb.at("ingest_token").(string))
	c.in.header.Set("Content-Type", "message/rfc822")
	return c
}

func (c *checkSite) sign(raw, domain string) string {
	var b bytes.Buffer
	if err := dkim.Sign(&b, strings.NewReader(raw), &dkim.SignOptions{Signer: c.key, Selector: "test", Domain: domain}); err != nil {
		c.t.Fatal(err)
	}
	return b.String()
}

func (c *checkSite) check() reply {
	return reply{c.t, c.admin.want(200, "GET", boxes, "").at("mailboxes", 0, "check")}
}

func (c *checkSite) deliver(raw, want string) reply {
	c.t.Helper()
	r := c.in.want(200, "POST", c.path+"/inbound", raw)
	if r.at("status") != want {
		c.t.Fatalf("inbound = %v, want %s", r.body, want)
	}
	return r
}

func (c *checkSite) empty(ignored int) {
	c.t.Helper()
	var total, redacted int
	err := c.db.QueryRow(c.t.Context(), `SELECT count(*), count(*) FILTER
   (WHERE to_address = 'reply+check-[redacted]@mail.example.com') FROM ignored_emails`).Scan(&total, &redacted)
	if err != nil || total != ignored || redacted != ignored {
		c.t.Fatalf("ignored emails: %d, redacted: %d, want %d, %v", total, redacted, ignored, err)
	}
	for _, table := range []string{"contacts", "conversations", "notifications", "email_outbox"} {
		var count int
		if err := c.db.QueryRow(c.t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			c.t.Fatalf("%s: %d, %v", table, count, err)
		}
	}
}

func TestMailboxCheckLetter(t *testing.T) {
	for _, tc := range []struct{ name, domain, signature, result string }{
		{"signed", "example.com", "ok", "ready"},
		{"late", "example.com", "ok", "ready"},
		{"unsigned", "", "missing", "attention"},
		{"footer", "example.com", "invalid", "attention"},
		{"other", "mailer.example.net", "other_domain", "attention"},
		{"dns", "example.com", "unknown", "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCheckSite(t, &checkDNS{down: tc.name == "dns"}, true)
			entries := c.entries()
			start := c.admin.want(200, "POST", c.path+"/check", "")
			if start.at("check", "result") != "waiting" || start.at("check", "started_at") != float64(1798761600) {
				t.Fatal(start.body)
			}
			m := c.smtp.Messages()[0]
			parts := regexp.MustCompile(`^reply\+check-([a-z2-7]{26})@mail\.example\.com$`).FindStringSubmatch(m.To)
			parsed, err := mailbox.ParseRaw([]byte(m.Data))
			if err != nil || parts == nil || m.From != "support@example.com" || parsed.FromAddress != m.From || parsed.Headers.Get("Reply-To") != "" || parsed.Headers.Get("Auto-Submitted") != "auto-generated" {
				t.Fatal("wrong check envelope or headers", err)
			}
			code := parts[1]
			hash := sha256.Sum256([]byte(code))
			var stored []byte
			if err := c.db.QueryRow(t.Context(), "SELECT code_hash FROM mailbox_checks").Scan(&stored); err != nil || !bytes.Equal(stored, hash[:]) {
				t.Fatal("expected hashed code", err)
			}
			raw := m.Data
			if tc.domain != "" {
				raw = c.sign(raw, tc.domain)
			}
			if tc.name == "footer" {
				raw += "Footer\r\n"
			}
			if tc.name == "late" {
				c.seconds.Add(901)
				if c.check().at("letter", "state") != "lost" {
					t.Fatal("expected lost letter")
				}
			}
			inbound := c.deliver(raw, "checked")
			got := c.check()
			if got.at("result") != tc.result || got.at("signature", "state") != tc.signature || got.at("signature", "domain") != tc.domain || got.at("letter", "state") != "arrived" {
				t.Fatal(got.body)
			}
			if tc.name == "dns" {
				for _, row := range []string{"spf", "dmarc", "mx"} {
					if got.at(row, "state") != "unknown" {
						t.Fatal(got.body)
					}
				}
			} else if got.at("spf", "state") != "missing" || got.at("spf", "name") != "example.com" || got.at("dmarc", "policy") != "reject" || got.at("dmarc", "name") != "_dmarc.example.com" || got.at("mx", "name") != "mail.example.com" || got.at("mx", "found") != "0 mx.example.com." {
				t.Fatal(got.body)
			}
			if c.entries() != entries {
				t.Fatal("check wrote an audit entry")
			}
			c.empty(0)
			again := c.deliver(m.Data, "ignored")
			if again.at("reason") != "self_sender" || c.check().at("signature", "state") != tc.signature {
				t.Fatal("replayed letter changed result")
			}
			c.empty(1)
			for _, r := range []reply{start, inbound, got, again, c.admin.want(200, "GET", boxes+"/ignored", "")} {
				data, _ := json.Marshal(r.body)
				if strings.Contains(string(data), code) {
					t.Fatal("check code exposed")
				}
			}
			if tc.name == "dns" || tc.name == "unsigned" {
				conv := c.deliver("From: rosa@example.org\r\nTo: support@example.com\r\nSubject: Hello\r\n\r\nHelp me\r\n", "created").at("conversation_id").(string)
				c.admin.want(200, "POST", "/conversations/"+conv+"/reply", `{"message_type":"comment","type":"admin","admin_id":"1","body":"Here to help"}`)
				w := mailbox.Worker{DB: c.db, Mail: c.sender}
				if err := w.SendDue(t.Context()); err != nil {
					t.Fatal(err)
				}
				if msgs := c.smtp.Messages(); len(msgs) != 2 || msgs[1].To != "rosa@example.org" || !strings.Contains(msgs[1].Data, "Here to help") {
					t.Fatal("customer answer missing")
				}
			}
		})
	}
}

func TestMailboxCheckCodes(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	c.admin.want(200, "POST", c.path+"/check", "")
	old := c.smtp.Messages()[0].Data
	c.seconds.Add(59)
	c.admin.want(429, "POST", c.path+"/check", "")
	c.seconds.Add(1)
	c.admin.want(200, "POST", c.path+"/check", "")
	raw := c.smtp.Messages()[1].Data
	c.deliver(old, "ignored")
	other := c.admin.want(201, "POST", boxes, `{"name":"Other","address":"other@example.com","reply_domain":"mail.example.com"}`)
	in := c.anonymous()
	in.header.Set("Authorization", "Bearer "+other.at("ingest_token").(string))
	if in.want(200, "POST", boxes+"/"+other.at("id").(string)+"/inbound", raw).at("status") != "ignored" {
		t.Fatal("accepted at wrong mailbox")
	}
	disabled := `{"name":"Support","address":"support@example.com","reply_domain":"mail.example.com","enabled":false}`
	if c.admin.want(200, "PUT", c.path, disabled).at("check", "result") != "waiting" {
		t.Fatal("update lost check")
	}
	c.in.want(409, "POST", c.path+"/inbound", raw)
	c.admin.want(200, "PUT", c.path, strings.Replace(disabled, "false", "true", 1))
	c.seconds.Add(86401)
	c.deliver(raw, "ignored")
	if c.check().at("letter", "state") != "lost" {
		t.Fatal("expired code accepted")
	}
	c.empty(3)
	if c.admin.want(200, "POST", c.path+"/rotate-token", "").at("check", "result") != "attention" {
		t.Fatal("rotation lost check")
	}
	c.admin.want(200, "PUT", c.path, disabled)
	got := c.admin.want(200, "POST", c.path+"/check", "")
	if got.at("check", "letter", "reason") != "disabled" || got.at("check", "mx", "state") != "ok" || len(c.smtp.Messages()) != 2 {
		t.Fatal(got.body)
	}
	if c.admin.want(200, "PUT", c.path, strings.Replace(supportBox, "mail.", "new.", 1)).at("check") != nil || c.check().body != nil {
		t.Fatal("reply domain change kept check")
	}
}

func TestMailboxCheckNoServer(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, false)
	got := c.admin.want(200, "POST", c.path+"/check", "")
	if got.at("check", "result") != "incomplete" || got.at("check", "letter", "state") != "not_sent" || got.at("check", "letter", "reason") != "no_server" || got.at("check", "mx", "state") != "ok" {
		t.Fatal(got.body)
	}
	c.admin.want(204, "DELETE", c.path, "")
	var count int
	if err := c.db.QueryRow(t.Context(), "SELECT count(*) FROM mailbox_checks").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestMailboxCheckRefused(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	c.smtp.Answer("RCPT", "550 No such address\t"+strings.Repeat("x", 600))
	got := c.admin.want(200, "POST", c.path+"/check", "")
	detail := got.at("check", "letter", "detail").(string)
	if got.at("check", "result") != "attention" || got.at("check", "letter", "state") != "refused" || !strings.Contains(detail, "No such address") || len(detail) != 500 || strings.Contains(detail, "\t") {
		t.Fatal(got.body)
	}
	c.empty(0)
}

func TestMailboxCheckInFlight(t *testing.T) {
	for _, edit := range []bool{false, true} {
		hold := make(chan struct{})
		c := newCheckSite(t, &checkDNS{hold: hold}, true)
		release := sync.OnceFunc(func() { close(hold) })
		defer release()
		done := make(chan *http.Response, 1)
		go func() {
			res, err := c.admin.http.Post(c.url+c.path+"/check", "", nil)
			if err != nil {
				t.Error(err)
			}
			done <- res
		}()
		select {
		case <-c.smtp.FirstMessage():
		case <-done:
			t.Fatal("check ended before SMTP delivery")
		}
		c.admin.want(429, "POST", c.path+"/check", "")
		if edit {
			c.admin.want(200, "PUT", c.path, strings.Replace(supportBox, "support@", "new@", 1))
			c.deliver(c.smtp.Messages()[0].Data, "ignored")
		} else {
			c.deliver(c.sign(c.smtp.Messages()[0].Data, "mail.example.com"), "checked")
			if c.check().at("letter", "state") != "arrived" || c.check().at("result") != "incomplete" {
				t.Fatal("lost early arrival")
			}
		}
		release()
		res := <-done
		if res == nil {
			t.Fatal("missing response")
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || len(c.smtp.Messages()) != 1 {
			t.Fatal(res.StatusCode, err)
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		if edit {
			if body["check"] != nil || c.check().body != nil {
				t.Fatal("stale check after address change")
			}
		} else if (reply{t, body}).at("check", "signature", "state") != "other_domain" || c.check().at("result") != "attention" {
			t.Fatal(body)
		}
		if edit {
			c.empty(1)
		} else {
			c.empty(0)
		}
	}
}

// A mail server that is busy or can't be reached is no problem of the domain.
func TestMailboxCheckNotSent(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	c.smtp.Answer("RCPT", "451 Try later")
	got := c.admin.want(200, "POST", c.path+"/check", "")
	if got.at("check", "result") != "incomplete" || got.at("check", "letter", "state") != "not_sent" || got.at("check", "letter", "reason") != "failed" || !strings.Contains(got.at("check", "letter", "detail").(string), "Try later") {
		t.Fatal(got.body)
	}
	// Refusing the sender is what a check is for.
	c.seconds.Add(60)
	c.smtp.Answer("RCPT", "ok")
	c.smtp.Answer("MAIL", "553 Sender not allowed")
	if got := c.admin.want(200, "POST", c.path+"/check", ""); got.at("check", "letter", "state") != "refused" {
		t.Fatal(got.body)
	}
	c.empty(0)
}

func TestMailboxCheckHebrew(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	if _, err := c.db.Exec(t.Context(), "UPDATE users SET language = 'he'"); err != nil {
		t.Fatal(err)
	}
	c.admin.want(200, "POST", c.path+"/check", "")
	raw := c.smtp.Messages()[0].Data
	if strings.ContainsFunc(raw, func(r rune) bool { return r > 127 }) {
		t.Fatal("not plain ASCII")
	}
	if m, err := mailbox.ParseRaw([]byte(raw)); err != nil || !strings.Contains(m.BodyText, "לבדוק את דומיין") {
		t.Fatal(m.BodyText, err)
	}
}

func TestMailboxCheckSender(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	for i, from := range []string{"rosa@example.org", "support@example.com, rosa@example.org", "support@example.com\r\nFrom: rosa@example.org", "support@example.com\r\nFrom : rosa@example.org"} {
		c.seconds.Add(60)
		c.admin.want(200, "POST", c.path+"/check", "")
		m := c.smtp.Messages()[2*i]
		raw := "From: " + from + "\r\nTo: " + m.To + "\r\n\r\nHelp\r\n"
		if got := c.in.want(200, "POST", c.path+"/inbound", raw).at("status"); got == "checked" || i == 0 && got != "created" {
			t.Errorf("consumed ordinary mail from %s", from)
		}
		c.seconds.Add(60)
		c.admin.want(200, "POST", c.path+"/check", "")
		raw = strings.Replace(raw, m.To, c.smtp.Messages()[2*i+1].To, 1)
		c.deliver(c.sign("Auto-Submitted: Auto-Generated; owner=test\r\n"+raw, "example.com"), "checked")
		got := c.check()
		if got.at("signature", "state") != "invalid" || got.at("signature", "detail") != "The sender was changed." {
			t.Error(got.body)
		}
	}
}

func TestMailboxCheckLimits(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	for i := range 2 {
		c.seconds.Add(60)
		c.admin.want(200, "POST", c.path+"/check", "")
		m := c.smtp.Messages()[i]
		raw := m.Data + strings.Repeat("a", 256<<10)
		if i == 1 {
			raw = "X-Long: " + strings.Repeat("a", 64<<10) + "\r\n" + m.Data
		}
		c.deliver(raw, "ignored")
		c.deliver("From: support@example.com\r\nTo: "+m.To+"\r\n\r\nTest", "checked")
	}
}

func TestMailboxCheckRedaction(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	const addr = "reply+check-abcdefghijklmnopqrstuvwxyz@example.org"
	const safe = "reply+check-[redacted]@example.org"
	c.deliver("From: "+addr+"\r\nTo: "+addr+"\r\nSubject: "+addr+"\r\nMessage-ID: <"+addr+">\r\nAuto-Submitted: auto-generated\r\n\r\nHelp", "ignored")
	c.deliver("From: support@example.com\r\n"+addr+"\r\n\r\nHelp", "ignored")
	// The subject is cut off at 500 characters, within the code.
	c.deliver("From: support@example.com\r\nSubject: "+strings.Repeat("x", 463)+addr+"\r\n\r\nHelp", "ignored")
	var left int
	if err := c.db.QueryRow(t.Context(), "SELECT count(*) FROM ignored_emails WHERE strpos(subject, 'abcdef') > 0").Scan(&left); err != nil || left != 0 {
		t.Error(left, err)
	}
	var count int
	if err := c.db.QueryRow(t.Context(), `SELECT count(*) FROM ignored_emails WHERE
		(from_address=$1 AND to_address=$1 AND subject=$1 AND message_id=$1) OR
		(reason='parse_error' AND strpos(detail,$1)>0)`, safe).Scan(&count); err != nil || count != 2 {
		t.Error(count, err)
	}
}

func TestMailboxCheckSMTP(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	for _, tc := range []struct{ command, answer string }{
		{"connect", "554 Unavailable"},
		{"connect", ""},
		{"MAIL", "530 Login required"},
		{"RCPT", "534 Login required"},
		{"DATA", "535 Login required"},
		{"MAIL", "538 Login required"},
		{"RCPT", "451 Busy"},
	} {
		c.seconds.Add(60)
		c.smtp.Answer(tc.command, tc.answer)
		got := c.admin.want(200, "POST", c.path+"/check", "")
		if got.at("check", "letter", "state") != "not_sent" || got.at("check", "letter", "reason") != "failed" || got.at("check", "letter", "detail") != tc.answer {
			t.Error(got.at("check", "letter"))
		}
		c.smtp.Answer(tc.command, "ok")
	}
}

func TestMailboxCheckIDNA(t *testing.T) {
	c := newCheckSite(t, &checkDNS{}, true)
	c.admin.want(200, "PUT", c.path, `{"name":"Help","address":"help@bücher.example","reply_domain":""}`)
	c.admin.want(200, "POST", c.path+"/check", "")
	m := c.smtp.Messages()[0]
	if m.From != "help@bücher.example" || !strings.HasSuffix(m.To, "@bücher.example") {
		t.Fatal("changed envelope")
	}
	const ascii = "xn--bcher-kva.example"
	raw := strings.ReplaceAll(m.Data, "bücher.example", ascii)
	c.deliver(c.sign(raw, ascii), "checked")
	if c.check().at("signature", "state") != "ok" {
		t.Error("ASCII return did not match")
	}
}
