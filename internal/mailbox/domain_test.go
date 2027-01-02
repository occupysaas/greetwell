package mailbox

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/occupysaas/greetwell/internal/mail"
)

var _ Lookups = (*net.Resolver)(nil)

type domainDNS struct {
	txt      map[string][]string
	mx       []*net.MX
	ip       []net.IPAddr
	failures map[string]error
	check    func(context.Context, string)
}

func (d domainDNS) lookup(ctx context.Context, name string) error {
	if d.check != nil {
		d.check(ctx, name)
	}
	return d.failures[name]
}

func (d domainDNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	return d.txt[name], d.lookup(ctx, name)
}

func (d domainDNS) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	return d.mx, d.lookup(ctx, "MX "+name)
}

func (d domainDNS) LookupIPAddr(ctx context.Context, name string) ([]net.IPAddr, error) {
	return d.ip, d.lookup(ctx, "IP "+name)
}

func TestRecords(t *testing.T) {
	const domain = "mail.example.co.uk"
	const own = "_dmarc." + domain
	const parent = "_dmarc.example.co.uk"
	const reply = "reply.example.com"
	const spf = "v=spf1 -all"
	const strict = "v=DMARC1; p=reject; adkim=s"
	const relaxed = "v=DMARC1; p=none"
	for _, c := range []struct {
		txt          []string
		state, found string
	}{
		{[]string{"other", "v=spf10 all"}, "missing", ""},
		{[]string{"other", spf}, "ok", spf},
		{[]string{spf, "v=spf1 all"}, "several", spf + ", v=spf1 all"},
		{[]string{"V=SpF1 a AlL"}, "anyone", "V=SpF1 a AlL"},
		{[]string{"v=spf1 +ALL"}, "anyone", "v=spf1 +ALL"},
		{[]string{"v=spf1 -all +all"}, "ok", "v=spf1 -all +all"},
		{[]string{"v=spf1 ~all"}, "ok", "v=spf1 ~all"},
		{[]string{spf + "\x00" + strings.Repeat("א", 501)}, "ok", spf + strings.Repeat("א", 489)},
	} {
		r := readRecords(t.Context(), domainDNS{txt: map[string][]string{domain + ".": c.txt}}, domain, reply)
		if r.SPF != (Record{c.state, domain, c.found}) {
			t.Errorf("SPF %q: %+v", c.txt, r.SPF)
		}
	}
	for _, c := range []struct {
		local, org          []string
		state, name, policy string
		strict              bool
	}{
		{[]string{"v = DMARC1; p = reject; adkim = s"}, nil, "ok", own, "reject", true},
		{nil, []string{relaxed + "; sp = reject"}, "ok", parent, "reject", false},
		{nil, []string{strict + "; sp=none"}, "ok", parent, "none", true},
		{nil, []string{strict + "; sp=bad"}, "ok", parent, "reject", true},
		{[]string{strict + "; sp=none"}, nil, "ok", own, "reject", true},
		{nil, nil, "missing", own, "", false},
		{[]string{"other"}, []string{strict}, "ok", parent, "reject", true},
		{[]string{relaxed}, []string{strict}, "ok", own, "none", false},
		{[]string{strict, relaxed}, nil, "several", own, "", false},
		{[]string{"v=DMARC1; p = quarantine; adkim = s"}, nil, "ok", own, "quarantine", true},
	} {
		r := readRecords(t.Context(), domainDNS{txt: map[string][]string{own + ".": c.local, parent + ".": c.org}}, domain, reply)
		if r.DMARC.State != c.state || r.DMARC.Name != c.name || r.Policy != c.policy || r.Strict != c.strict || c.state == "ok" && r.DMARC.Found == "" {
			t.Errorf("DMARC %+v: %+v", c, r)
		}
	}
	for _, c := range []struct {
		mx    []*net.MX
		ip    []net.IPAddr
		state string
	}{
		{[]*net.MX{{Host: "mail.example.com.", Pref: 10}}, nil, "ok"},
		{[]*net.MX{{Host: "mail.example.com."}, {Host: "."}}, nil, "refuses_mail"},
		{[]*net.MX{{Host: "."}}, nil, "refuses_mail"},
		{nil, []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}}, "address_only"},
		{nil, nil, "missing"},
	} {
		r := readRecords(t.Context(), domainDNS{mx: c.mx, ip: c.ip}, domain, reply)
		if r.MX.State != c.state || r.MX.Name != reply || c.state != "missing" && r.MX.Found == "" {
			t.Errorf("MX %s: %+v", c.state, r.MX)
		}
	}
	for _, c := range []struct {
		err   error
		state string
	}{
		{&net.DNSError{IsNotFound: true}, "missing"},
		{errors.New("failure"), "unknown"},
		{context.DeadlineExceeded, "unknown"},
	} {
		d := domainDNS{failures: map[string]error{domain + ".": c.err, own + ".": c.err, "MX " + reply + ".": c.err}}
		r := readRecords(t.Context(), d, domain, reply)
		if r.SPF.State != c.state || r.DMARC.State != c.state || r.MX.State != c.state {
			t.Errorf("%v: %+v", c.err, r)
		}
		d.failures = map[string]error{parent + ".": c.err, "IP " + reply + ".": c.err}
		r = readRecords(t.Context(), d, domain, reply)
		if r.DMARC.State != c.state || r.MX.State != c.state {
			t.Errorf("fallback %v: %+v", c.err, r)
		}
	}
}

func TestRecordsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deadline := time.Now().Add(10 * time.Second)
		d := domainDNS{check: func(ctx context.Context, name string) {
			if end, ok := ctx.Deadline(); !ok || end != deadline {
				t.Errorf("%s deadline %v", name, end)
				return
			}
			if ctx.Err() != nil {
				t.Errorf("%s started after deadline", name)
			}
			<-ctx.Done()
		}, failures: map[string]error{"example.com.": context.DeadlineExceeded, "_dmarc.example.com.": context.DeadlineExceeded, "MX example.com.": context.DeadlineExceeded}}
		r := readRecords(t.Context(), d, "example.com", "example.com")
		if r.SPF.State != "unknown" || r.DMARC.State != "unknown" || r.MX.State != "unknown" {
			t.Fatal(r)
		}
	})
}

func TestSignature(t *testing.T) {
	const raw = "From: support@example.com\r\nSubject: Test\r\n\r\nHello\r\n"
	const domain = "example.com"
	const sub = "mail.example.com"
	const other = "example.org"
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signed := func(name, selector string, k crypto.Signer) string {
		var b bytes.Buffer
		if err := dkim.Sign(&b, strings.NewReader(raw), &dkim.SignOptions{Domain: name, Selector: selector, Signer: k, HeaderKeys: []string{"From", "Subject"}}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	ed := "v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(pub)
	const lookup = "ed._domainkey.example.com."
	d := domainDNS{txt: map[string][]string{
		lookup: {ed}, "ed._domainkey.mail.example.com.": {ed}, "ed._domainkey.example.org.": {ed},
		"rsa._domainkey.example.com.": {"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&rsaKey.PublicKey))},
	}, failures: map[string]error{"gone._domainkey.example.com.": &net.DNSError{IsNotFound: true}, "down._domainkey.example.com.": errors.New("DNS unavailable")}}
	exact := signed(domain, "ed", key)
	related := signed(sub, "ed", key)
	foreign := signed(other, "ed", key)
	gone := signed(domain, "gone", key)
	down := signed(domain, "down", key)
	d.failures["down._domainkey.example.org."] = context.DeadlineExceeded
	header := func(s string) string { return strings.TrimSuffix(s, raw) }
	for _, c := range []struct {
		msg    string
		strict bool
		want   string
	}{
		{header(down) + foreign, false, "unknown"},
		{header(down) + related, true, "unknown"},
		{header(down) + related, false, "ok"},
		{header(down) + exact, true, "ok"},
		{header(signed(other, "down", key)) + foreign, false, "other_domain"},
		{signed(other, "down", key), false, "other_domain"},
	} {
		sig := readSignature(t.Context(), d, []byte(c.msg), domain)
		f := facts{signature: &sig, records: &Records{Strict: c.strict}}
		if _, _, got := f.result(time.Now(), domain); got != c.want {
			t.Errorf("%+v strict %t: got %s want %s", sig, c.strict, got, c.want)
		}
	}
	for _, c := range []struct{ name, msg, state, signer, detail string }{
		{"none", raw, "missing", "", ""},
		{"Ed25519", exact, "valid", domain, ""},
		{"RSA", signed(domain, "rsa", rsaKey), "valid", domain, ""},
		{"other", foreign, "valid", other, ""},
		{"subdomain", related, "valid", sub, ""},
		{"prefer related", header(foreign) + related, "valid", sub, ""},
		{"prefer exact", header(related) + exact, "valid", domain, ""},
		{"keep exact", header(exact) + foreign, "valid", domain, ""},
		{"footer", exact + "Footer\r\n", "invalid", domain, "body hash"},
		{"unsigned From", strings.Replace(exact, "h=From:", "h=", 1), "invalid", domain, "From"},
		{"length", strings.Replace(exact, "v=1;", "v=1; l=1;", 1), "invalid", domain, "length"},
		{"key gone", gone, "invalid", domain, ""},
		{"failure", down, "unknown", domain, ""},
		{"prefer unknown", header(gone) + down, "unknown", domain, ""},
		{"keep valid signer", header(down) + foreign, "valid", other, ""},
		{"fifth counts", strings.Repeat(header(foreign), 4) + exact, "valid", domain, ""},
		{"six", strings.Repeat(header(foreign), 5) + exact, "valid", other, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := readSignature(t.Context(), d, []byte(c.msg), domain)
			if got.State != c.state || got.Domain != c.signer || !strings.Contains(got.Detail, c.detail) {
				t.Errorf("got %+v", got)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		deadline := time.Now().Add(10 * time.Second)
		d.check = func(ctx context.Context, name string) {
			if end, ok := ctx.Deadline(); !ok || end != deadline || ctx.Err() != nil {
				t.Errorf("%s deadline %v", name, end)
				return
			}
			<-ctx.Done()
		}
		d.failures = map[string]error{lookup: context.DeadlineExceeded}
		if got := readSignature(t.Context(), d, []byte(header(exact)+exact), domain); got.State != "unknown" {
			t.Fatal(got)
		}
	})
}

func TestSignatureAlignment(t *testing.T) {
	for _, c := range []struct {
		signer       string
		strict, want bool
	}{
		{"MAIL.EXAMPLE.CO.UK", true, true},
		{"send.example.co.uk", false, true},
		{"send.example.co.uk", true, false},
		{"send.other.co.uk", false, false},
	} {
		if fits(c.signer, "mail.example.co.uk", c.strict) != c.want {
			t.Errorf("alignment %+v", c)
		}
	}
}

func TestResult(t *testing.T) {
	start := time.Unix(0, 0)
	const domain = "example.com"
	good := &Signature{State: "valid", Domain: domain}
	sub := &Signature{State: "valid", Domain: "mail.example.com"}
	rows := func(spf, dmarc, mx string) *Records {
		return &Records{SPF: Record{State: spf}, DMARC: Record{State: dmarc}, MX: Record{State: mx}}
	}
	ok := rows("ok", "ok", "ok")
	strict := *ok
	strict.Strict = true
	arrived := func(sig *Signature, r *Records) facts { return facts{arrived: &start, signature: sig, records: r} }
	for _, c := range []struct {
		name                string
		f                   facts
		seconds             int
		result, letter, sig string
	}{
		{"waiting", facts{records: ok}, 899, "waiting", "waiting", "pending"},
		{"lost", facts{records: ok}, 900, "attention", "lost", "pending"},
		{"late", facts{arrived: new(start.Add(901 * time.Second)), signature: good, records: ok}, 901, "ready", "arrived", "ok"},
		{"refused", facts{sendError: "refused", records: ok}, 0, "attention", "refused", "pending"},
		{"disabled", facts{notSent: "disabled", records: ok}, 0, "incomplete", "not_sent", "pending"},
		{"no server", facts{notSent: "no_server", records: ok}, 0, "incomplete", "not_sent", "pending"},
		{"advice", arrived(good, rows("missing", "missing", "address_only")), 0, "ready", "arrived", "ok"},
		{"empty records", arrived(good, &Records{}), 0, "incomplete", "arrived", "ok"},
		{"no records yet", arrived(good, nil), 0, "incomplete", "arrived", "ok"},
		{"no signature yet", arrived(nil, ok), 0, "incomplete", "arrived", "pending"},
		{"relaxed", arrived(sub, ok), 0, "ready", "arrived", "ok"},
		{"strict", arrived(sub, &strict), 0, "attention", "arrived", "other_domain"},
		{"other", arrived(&Signature{State: "valid", Domain: "example.org"}, ok), 0, "attention", "arrived", "other_domain"},
		{"missing", arrived(&Signature{State: "missing"}, ok), 0, "attention", "arrived", "missing"},
		{"invalid", arrived(&Signature{State: "invalid"}, ok), 0, "attention", "arrived", "invalid"},
		{"unknown", arrived(&Signature{State: "unknown"}, ok), 0, "incomplete", "arrived", "unknown"},
		{"SPF", arrived(good, rows("several", "ok", "ok")), 0, "attention", "arrived", "ok"},
		{"anyone", arrived(good, rows("anyone", "ok", "ok")), 0, "attention", "arrived", "ok"},
		{"DMARC", arrived(good, rows("ok", "several", "ok")), 0, "attention", "arrived", "ok"},
		{"MX", arrived(good, rows("ok", "ok", "missing")), 0, "attention", "arrived", "ok"},
		{"null MX", arrived(good, rows("unknown", "ok", "refuses_mail")), 0, "attention", "arrived", "ok"},
		{"SPF down", arrived(good, rows("unknown", "ok", "ok")), 0, "incomplete", "arrived", "ok"},
		{"DMARC down", arrived(good, rows("ok", "unknown", "ok")), 0, "incomplete", "arrived", "ok"},
		{"MX down", arrived(good, rows("ok", "ok", "unknown")), 0, "incomplete", "arrived", "ok"},
	} {
		c.f.started = start
		result, letter, sig := c.f.result(start.Add(time.Duration(c.seconds)*time.Second), domain)
		if result != c.result || letter != c.letter || sig != c.sig {
			t.Errorf("%s: got %s %s %s", c.name, result, letter, sig)
		}
	}
}

func TestRecordsIDNA(t *testing.T) {
	const name = "bücher.example"
	const ascii = "xn--bcher-kva.example"
	d := domainDNS{txt: map[string][]string{ascii + ".": {"v=spf1 -all"}, "_dmarc." + ascii + ".": {"v=DMARC1; p=reject"}}, check: func(_ context.Context, n string) {
		if !strings.HasSuffix(n, ascii+".") {
			t.Errorf("unexpected lookup %s", n)
		}
	}}
	r := readRecords(t.Context(), d, name, name)
	if r.SPF.State != "ok" || r.SPF.Name != name || r.DMARC.Name != "_dmarc."+name || r.Policy != "reject" || r.MX.Name != name || !fits(ascii, name, true) {
		t.Error(r)
	}
	r = readRecords(t.Context(), d, "bad domain", "bad domain")
	if r.SPF.State != "unknown" || r.MX.State != "unknown" || r.DMARC.State != "unknown" {
		t.Error(r)
	}
}

func TestCheckResolver(t *testing.T) {
	r := new(Service).lookups().(*net.Resolver)
	if !r.StrictErrors || !r.PreferGo {
		t.Error("partial DNS errors may be lost")
	}
}

func TestAbandonedRecords(t *testing.T) {
	start := time.Unix(1, 0)
	f := facts{started: start, arrived: &start, signature: &Signature{State: "valid", Domain: "example.com"}}
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{{119 * time.Second, "pending"}, {2 * time.Minute, "unknown"}} {
		v := f.view(start.Add(tc.age), "example.com", "reply.example.com")
		if v.Letter.State != "arrived" || v.Result != "incomplete" || v.SPF.State != tc.want || v.DMARC.State != tc.want || v.MX.State != tc.want {
			t.Errorf("%+v", v)
		}
	}
}

func TestCheckSendFailure(t *testing.T) {
	for _, err := range []error{
		&net.OpError{Op: "dial", Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 587}, Err: context.DeadlineExceeded},
		errors.New("TLS handshake failed"),
		fmt.Errorf("%w: OAuth endpoint failed", mail.ErrLater),
	} {
		if reason, detail := sendFailure(err, "test"); reason != "failed" || detail != "" {
			t.Errorf("unexpected %q %q", reason, detail)
		}
	}
	err := fmt.Errorf("%w: %w", mail.ErrRefused, &textproto.Error{Code: 554, Msg: "No reply+check-test@example.com"})
	if reason, detail := sendFailure(err, "test"); reason != "" || detail != "554 No reply+check-[redacted]@example.com" {
		t.Error(reason, detail)
	}
}

func TestSameAddress(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Help@Example.com", "help@example.com", true},
		{"help@bücher.example", "help@xn--bcher-kva.example", true},
		{"help@ος.example", "help@οσ.example", false},
		{"help@a_b.example", "help@a_b.example", true},
		{"help@example.com", "help@mail.example.com", false},
	} {
		if sameAddress(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
}

func TestUnknownSignatureNamesNoOther(t *testing.T) {
	f := facts{started: time.Unix(1, 0), signature: &Signature{State: "valid", Domain: "mailer.example.net", UnknownExact: true}}
	if v := f.view(time.Unix(2, 0), "example.com", "example.com"); v.Signature.State != "unknown" || v.Signature.Domain != "" {
		t.Errorf("%+v", v.Signature)
	}
}
