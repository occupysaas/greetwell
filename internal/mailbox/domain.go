package mailbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"golang.org/x/net/publicsuffix"
)

type Lookups interface {
	LookupTXT(context.Context, string) ([]string, error)
	LookupMX(context.Context, string) ([]*net.MX, error)
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

type Record struct{ State, Name, Found string }

type Records struct {
	SPF, DMARC, MX Record
	Policy         string
	Strict         bool
}

func notFound(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

func organization(domain string) string {
	org, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(domain))
	if err != nil {
		return strings.ToLower(domain)
	}
	return org
}

func readRecords(ctx context.Context, l Lookups, domain, replyDomain string) Records {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var r Records
	var parent Record
	var mx []*net.MX
	var ip []net.IPAddr
	var mxErr, ipErr error
	var wg sync.WaitGroup
	wg.Go(func() { r.SPF = readTXT(ctx, l, domain, "v=spf1") })
	wg.Go(func() { r.DMARC = readTXT(ctx, l, "_dmarc."+domain, "v=dmarc1") })
	if org := organization(domain); !strings.EqualFold(org, domain) {
		wg.Go(func() { parent = readTXT(ctx, l, "_dmarc."+org, "v=dmarc1") })
	}
	wg.Go(func() { mx, mxErr = l.LookupMX(ctx, replyDomain+".") })
	wg.Go(func() { ip, ipErr = l.LookupIPAddr(ctx, replyDomain+".") })
	wg.Wait()

	if r.DMARC.State == "missing" && parent.Name != "" && parent.State != "missing" {
		r.DMARC = parent
	}
	if r.DMARC.State == "ok" {
		for tag := range strings.SplitSeq(strings.ToLower(r.DMARC.Found), ";") {
			k, v, _ := strings.Cut(tag, "=")
			v = strings.TrimSpace(v)
			switch strings.TrimSpace(k) {
			case "p":
				if v == "reject" || v == "none" || v == "quarantine" {
					r.Policy = v
				}
			case "adkim":
				r.Strict = v == "s"
			}
		}
	}
	r.DMARC.Found = cleanHeaderLine(r.DMARC.Found, 500)
	r.SPF.Found = cleanHeaderLine(r.SPF.Found, 500)
	r.MX = receivingRecord(replyDomain, mx, mxErr, ip, ipErr)
	return r
}

func receivingRecord(replyDomain string, mx []*net.MX, mxErr error, ip []net.IPAddr, ipErr error) Record {
	r := Record{Name: replyDomain, State: "missing"}
	switch {
	case mxErr != nil && !notFound(mxErr):
		r.State = "unknown"
	case len(mx) > 0:
		r.State = "ok"
		if len(mx) == 1 && mx[0].Host == "." {
			r.State = "refuses_mail"
		}
		var hosts []string
		for _, m := range mx {
			hosts = append(hosts, fmt.Sprintf("%d %s", m.Pref, m.Host))
		}
		r.Found = cleanHeaderLine(strings.Join(hosts, ", "), 500)
	case ipErr != nil && !notFound(ipErr):
		r.State = "unknown"
	case len(ip) > 0:
		r.State = "address_only"
		r.Found = ip[0].IP.String()
	}
	return r
}

func readTXT(ctx context.Context, l Lookups, name, version string) Record {
	txt, err := l.LookupTXT(ctx, name+".")
	if err != nil && !notFound(err) {
		return Record{State: "unknown", Name: name}
	}
	var found []string
	state := "missing"
	for _, s := range txt {
		if version == "v=spf1" {
			fields := strings.Fields(strings.ToLower(s))
			if len(fields) == 0 || fields[0] != version {
				continue
			}
			state = "ok"
			for _, term := range fields[1:] {
				if term == "all" || term == "+all" {
					state = "anyone"
				}
			}
		} else {
			first, _, _ := strings.Cut(s, ";")
			if !strings.EqualFold(strings.TrimSpace(first), version) {
				continue
			}
			state = "ok"
		}
		found = append(found, s)
	}
	if len(found) > 1 {
		state = "several"
	}
	return Record{state, name, strings.Join(found, ", ")}
}

type Signature struct{ State, Domain, Detail string }

func fits(signer, domain string, strict bool) bool {
	return strings.EqualFold(signer, domain) || !strict && organization(signer) == organization(domain)
}

func readSignature(ctx context.Context, l Lookups, raw []byte, domain string) Signature {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	checks, err := dkim.VerifyWithOptions(bytes.NewReader(raw), &dkim.VerifyOptions{
		MaxVerifications: 5,
		LookupTXT: func(name string) ([]string, error) {
			txt, err := l.LookupTXT(ctx, name+".")
			if notFound(err) {
				return nil, nil
			}
			// The verifier only treats temporary network errors as inconclusive.
			if err != nil {
				return nil, &net.DNSError{Err: "lookup failed", IsTemporary: true}
			}
			return txt, nil
		},
	})
	if err != nil && !errors.Is(err, dkim.ErrTooManySignatures) {
		return Signature{State: "invalid", Detail: cleanHeaderLine(err.Error(), 500)}
	}
	best := Signature{State: "missing"}
	// DMARC can arrive later. Keep an exact match even under relaxed alignment.
	const (
		missing = iota
		invalid
		unknown
		foreign
		related
		exact
	)
	rank := missing
	for _, v := range checks {
		s := Signature{State: "valid", Domain: cleanHeaderLine(v.Domain, 500)}
		score := foreign
		switch {
		case v.Err != nil:
			s.State = "invalid"
			score = invalid
			if dkim.IsTempFail(v.Err) {
				s.State = "unknown"
				score = unknown
			}
			s.Detail = cleanHeaderLine(v.Err.Error(), 500)
		case fits(v.Domain, domain, true):
			score = exact
		case fits(v.Domain, domain, false):
			score = related
		}
		if score > rank {
			best, rank = s, score
		}
	}
	return best
}

type facts struct {
	started            time.Time
	arrived            *time.Time
	notSent, sendError string
	signature          *Signature
	records            *Records
}

func (f facts) result(now time.Time, domain string) (result, letter, signature string) {
	switch {
	case f.arrived != nil:
		letter = "arrived"
	case f.notSent != "":
		letter = "not_sent"
	case f.sendError != "":
		letter = "refused"
	case now.Before(f.started.Add(15 * time.Minute)):
		letter = "waiting"
	default:
		letter = "lost"
	}
	r := f.records
	signature = "pending"
	if s := f.signature; s != nil {
		signature = s.State
		if s.State == "valid" {
			signature = "other_domain"
			if fits(s.Domain, domain, r != nil && r.Strict) {
				signature = "ok"
			}
		}
	}
	switch {
	case letter == "lost" || letter == "refused",
		signature == "missing" || signature == "invalid" || signature == "other_domain":
		result = "attention"
	case r != nil && (r.SPF.State == "several" || r.SPF.State == "anyone" ||
		r.DMARC.State == "several" || r.MX.State == "missing" || r.MX.State == "refuses_mail"):
		result = "attention"
	case letter == "waiting":
		result = "waiting"
	case letter == "arrived" && signature == "ok" && r != nil &&
		(r.SPF.State == "ok" || r.SPF.State == "missing") &&
		(r.DMARC.State == "ok" || r.DMARC.State == "missing") &&
		(r.MX.State == "ok" || r.MX.State == "address_only"):
		result = "ready"
	default:
		result = "incomplete"
	}
	return
}
