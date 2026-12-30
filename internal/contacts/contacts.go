// Package contacts keeps the people who write to us and their companies.
package contacts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	netmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Service answers the operations about contacts and companies.
type Service struct {
	DB   *pgxpool.Pool
	Auth *auth.Service
}

// action is something that a teammate may or may not do.
type action int

const (
	see action = iota
	edit
	remove
)

// allow is the one place that decides who may do what with contacts and
// companies. Roles (A1) will change it.
func allow(u auth.User, a action) error {
	if a == remove && !u.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can delete.")
	}
	return nil
}

// CanSee returns an error if u may not see the contact, or there is none.
func (s *Service) CanSee(ctx context.Context, u auth.User, id string) error {
	if err := allow(u, see); err != nil {
		return err
	}
	var known bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", id).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errContact
	}
	return nil
}

type handler func(http.ResponseWriter, *http.Request, auth.User) error

// may is h for someone who may do a.
func (s *Service) may(a action, h handler) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := allow(u, a); err != nil {
			return err
		}
		return h(w, r, u)
	})
}

// Routes adds the operations.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /contacts", s.may(see, s.listContacts))
	mux.HandleFunc("POST /contacts", s.may(edit, s.createContact))
	mux.HandleFunc("POST /contacts/search", s.may(see, s.searchContacts))
	mux.HandleFunc("POST /contacts/merge", s.may(edit, s.mergeContact))
	mux.HandleFunc("GET /contacts/{contact_id}", s.may(see, s.showContact))
	mux.HandleFunc("PUT /contacts/{contact_id}", s.may(edit, s.updateContact))
	mux.HandleFunc("DELETE /contacts/{contact_id}", s.may(remove, s.deleteContact))
	mux.HandleFunc("GET /contacts/{contact_id}/{part}", s.may(see, s.contactPart))
	mux.HandleFunc("POST /contacts/{contact_id}/archive", s.may(edit, s.mark("archived", true)))
	mux.HandleFunc("POST /contacts/{contact_id}/unarchive", s.may(edit, s.mark("archived", false)))
	mux.HandleFunc("POST /contacts/{contact_id}/block", s.may(edit, s.mark("blocked", true)))
	mux.HandleFunc("POST /contacts/{contact_id}/companies", s.may(edit, s.attachCompany))
	mux.HandleFunc("DELETE /contacts/{contact_id}/companies/{company_id}", s.may(edit, s.detachCompany))
	mux.HandleFunc("POST /contacts/{contact_id}/notes", s.may(edit, s.createNote))
	mux.HandleFunc("GET /notes/{note_id}", s.may(see, s.showNote))

	mux.HandleFunc("POST /companies", s.may(edit, s.saveCompany))
	mux.HandleFunc("GET /companies", s.may(see, s.findCompany))
	mux.HandleFunc("POST /companies/list", s.may(see, s.listCompanies))
	mux.HandleFunc("GET /companies/scroll", s.may(see, s.scrollCompanies))
	mux.HandleFunc("GET /companies/{company_id}", s.may(see, s.showCompany))
	mux.HandleFunc("PUT /companies/{company_id}", s.may(edit, s.updateCompany))
	mux.HandleFunc("DELETE /companies/{company_id}", s.may(remove, s.deleteCompany))
	mux.HandleFunc("GET /companies/{company_id}/contacts", s.may(see, s.companyContacts))

	mux.HandleFunc("GET "+auth.Path+"/contacts", s.may(see, s.appContacts))
	mux.HandleFunc("GET "+auth.Path+"/contacts/{id}", s.may(see, s.appContact))
	mux.HandleFunc("DELETE "+auth.Path+"/contacts/{id}/block", s.may(edit, s.unblock))
	mux.HandleFunc("GET "+auth.Path+"/companies", s.may(see, s.appCompanies))
	mux.HandleFunc("POST "+auth.Path+"/companies", s.may(edit, s.addCompany))
}

// contactPart shares one route, because http.ServeMux can't tell
// /contacts/find_by_external_id/{external_id} from /contacts/{contact_id}/notes.
func (s *Service) contactPart(w http.ResponseWriter, r *http.Request, u auth.User) error {
	part := r.PathValue("part")
	switch {
	case r.PathValue("contact_id") == "find_by_external_id":
		return s.showByExternalID(w, r, part)
	case part == "companies":
		return s.contactCompanies(w, r)
	case part == "notes":
		return s.listNotes(w, r)
	}
	return httpapi.Fail(http.StatusNotFound, "There is nothing at this address.")
}

// workspace is the one workspace that a server has.
const workspace = "greetwell"

// newID makes an id that nobody can guess.
func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var (
	errContact = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such contact."}
	errCompany = &httpapi.Error{Status: http.StatusNotFound, Code: "company_not_found", Message: "There is no such company."}
)

// field is a value in a request that changes something. One that wasn't sent
// leaves things as they are, and null empties them.
type field[T any] struct {
	sent  bool
	value *T
}

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.sent = true
	return json.Unmarshal(data, &f.value)
}

// problems collects what is wrong with a request.
type problems map[string]string

func (p problems) err() error {
	if len(p) > 0 {
		return httpapi.Invalid(p)
	}
	return nil
}

// text puts a text into to. Empty text counts as none.
func (p problems) text(name string, f field[string], most int, to **string) {
	if !f.sent {
		return
	}
	*to = nil
	if f.value == nil {
		return
	}
	value := strings.TrimSpace(*f.value)
	if utf8.RuneCountInString(value) > most {
		p[name] = fmt.Sprintf("It can have at most %d characters.", most)
	} else if value != "" {
		*to = &value
	}
}

const (
	shortText = 255
	longText  = 2048
)

func (p problems) email(name string, f field[string], to **string) {
	p.text(name, f, shortText, to)
	if f.sent && *to != nil {
		if a, err := netmail.ParseAddress(**to); err != nil || a.Address != **to {
			p[name] = "It must be an email address."
		}
		lower := strings.ToLower(**to)
		*to = &lower
	}
}

// link takes only web addresses, because the app shows them as links.
func (p problems) link(name string, f field[string], to **string) {
	p.text(name, f, longText, to)
	if f.sent && *to != nil {
		if u, err := url.Parse(**to); err != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			p[name] = "It must be a web address."
		}
	}
}

// lastSecond is the end of the year 9999.
const lastSecond = 253402300799

func (p problems) time(name string, f field[int64], to **time.Time) {
	if !f.sent {
		return
	}
	*to = nil
	if f.value == nil {
		return
	}
	if *f.value < 0 || *f.value > lastSecond {
		p[name] = "It must be a time in seconds since 1970."
		return
	}
	at := time.Unix(*f.value, 0)
	*to = &at
}

func (p problems) flag(f field[bool], to *bool) {
	if f.sent {
		*to = f.value != nil && *f.value
	}
}

func (p problems) amount(name string, f field[int64], to **int64) {
	if !f.sent {
		return
	}
	if f.value != nil && (*f.value < 0 || *f.value > 1<<53) {
		p[name] = "It must be a whole number from 0."
	}
	*to = f.value
}

// noAttributes refuses custom attributes until C2 keeps them. Taking and losing
// them would be worse.
func (p problems) noAttributes(raw json.RawMessage) {
	switch string(bytes.Join(bytes.Fields(raw), nil)) {
	case "", "null", "{}":
	default:
		p["custom_attributes"] = "Custom attributes aren't supported yet."
	}
}

// seconds is how the compatible API writes a time.
func seconds(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

// part says which part of a list is wanted: a page by number, or what comes
// after an item. Items are in the order of seq.
type part struct {
	size, page int
	after      int64
}

type next struct {
	PerPage       int    `json:"per_page"`
	StartingAfter string `json:"starting_after"`
}

type pages struct {
	Type       string `json:"type"`
	Page       int    `json:"page"`
	Next       *next  `json:"next,omitempty"`
	PerPage    int    `json:"per_page"`
	TotalPages int    `json:"total_pages"`
}

const largestPage = 150

// readPart reads page, per_page and starting_after.
func readPart(q *httpapi.Query, standard int) part {
	p := part{size: q.Int("per_page", standard, 1, largestPage), page: q.Int("page", 1, 1, 1_000_000)}
	if text := q.Text("starting_after"); text != "" {
		p.after = p.cursor(text)
		if p.after == 0 {
			q.Wrong("starting_after", "Use the one from the answer before.")
		} else if q.Has("page") && p.page > 1 {
			q.Wrong("starting_after", "Send either this or page.")
		}
	}
	return p
}

func (part) cursor(text string) int64 {
	seq, ok := httpapi.ParseID(text)
	if !ok {
		return 0
	}
	return seq
}

// pages describes the part. before is how many items come before it, total how
// many there are, shown how many it has, and last is the seq of its last one.
func (p part) pages(total, before, shown int, last int64) *pages {
	out := &pages{Type: "pages", Page: before/p.size + 1, PerPage: p.size, TotalPages: (total + p.size - 1) / p.size}
	if shown > 0 && before+shown < total {
		out.Next = &next{PerPage: p.size, StartingAfter: strconv.FormatInt(last, 10)}
	}
	return out
}

// like makes a pattern for ILIKE that finds text as it is.
func like(text string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
}
