// Package compat holds what the operations of the compatible API share: values in
// requests, pages and searches.
package compat

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	netmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

// Workspace is the one workspace that a server has.
const Workspace = "greetwell"

// NewID makes an id that nobody can guess.
func NewID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Field is a value in a request that changes something. One that wasn't sent
// leaves things as they are, and null empties them.
type Field[T any] struct {
	Sent  bool
	Value *T
}

func (f *Field[T]) UnmarshalJSON(data []byte) error {
	f.Sent = true
	return json.Unmarshal(data, &f.Value)
}

// Problems collects what is wrong with a request.
type Problems map[string]string

func (p Problems) Err() error {
	if len(p) > 0 {
		return httpapi.Invalid(p)
	}
	return nil
}

// Text puts a text into to. Empty text counts as none.
func (p Problems) Text(name string, f Field[string], most int, to **string) {
	if !f.Sent {
		return
	}
	*to = nil
	if f.Value == nil {
		return
	}
	value := strings.TrimSpace(*f.Value)
	if utf8.RuneCountInString(value) > most {
		p[name] = fmt.Sprintf("It can have at most %d characters.", most)
	} else if value != "" {
		*to = &value
	}
}

const (
	ShortText = 255
	LongText  = 2048
)

func (p Problems) Email(name string, f Field[string], to **string) {
	p.Text(name, f, ShortText, to)
	if f.Sent && *to != nil {
		if a, err := netmail.ParseAddress(**to); err != nil || a.Address != **to {
			p[name] = "It must be an email address."
		}
		lower := strings.ToLower(**to)
		*to = &lower
	}
}

// Link takes only web addresses, because the app shows them as links.
func (p Problems) Link(name string, f Field[string], to **string) {
	p.Text(name, f, LongText, to)
	if f.Sent && *to != nil {
		if u, err := url.Parse(**to); err != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			p[name] = "It must be a web address."
		}
	}
}

// LastSecond is the end of the year 9999.
const LastSecond = 253402300799

func (p Problems) Time(name string, f Field[int64], to **time.Time) {
	if !f.Sent {
		return
	}
	*to = nil
	if f.Value == nil {
		return
	}
	if *f.Value < 0 || *f.Value > LastSecond {
		p[name] = "It must be a time in seconds since 1970."
		return
	}
	at := time.Unix(*f.Value, 0)
	*to = &at
}

func (p Problems) Flag(f Field[bool], to *bool) {
	if f.Sent {
		*to = f.Value != nil && *f.Value
	}
}

func (p Problems) Amount(name string, f Field[int64], to **int64) {
	if !f.Sent {
		return
	}
	if f.Value != nil && (*f.Value < 0 || *f.Value > 1<<53) {
		p[name] = "It must be a whole number from 0."
	}
	*to = f.Value
}

// NoAttributes refuses custom attributes until C2 keeps them. Taking and losing
// them would be worse.
func (p Problems) NoAttributes(raw json.RawMessage) {
	switch string(bytes.Join(bytes.Fields(raw), nil)) {
	case "", "null", "{}":
	default:
		p["custom_attributes"] = "Custom attributes aren't supported yet."
	}
}

// Seconds is how the compatible API writes a time.
func Seconds(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

// Part says which part of a list is wanted: a page by number, or what comes
// after an item. Items are in the order of seq.
type Part struct {
	Size, Page int
	After      int64
}

type Next struct {
	PerPage       int    `json:"per_page"`
	StartingAfter string `json:"starting_after"`
}

type Pages struct {
	Type       string `json:"type"`
	Page       int    `json:"page"`
	Next       *Next  `json:"next,omitempty"`
	PerPage    int    `json:"per_page"`
	TotalPages int    `json:"total_pages"`
}

const LargestPage = 150

// ReadPart reads page, per_page and starting_after.
func ReadPart(q *httpapi.Query, standard int) Part {
	p := Part{Size: q.Int("per_page", standard, 1, LargestPage), Page: q.Int("page", 1, 1, 1_000_000)}
	if text := q.Text("starting_after"); text != "" {
		p.After = p.Cursor(text)
		if p.After == 0 {
			q.Wrong("starting_after", "Use the one from the answer before.")
		} else if q.Has("page") && p.Page > 1 {
			q.Wrong("starting_after", "Send either this or page.")
		}
	}
	return p
}

func (Part) Cursor(text string) int64 {
	seq, ok := httpapi.ParseID(text)
	if !ok {
		return 0
	}
	return seq
}

// Pages describes the part. before is how many items come before it, total how
// many there are, shown how many it has, and last is the seq of its last one.
func (p Part) Pages(total, before, shown int, last int64) *Pages {
	out := &Pages{Type: "pages", Page: before/p.Size + 1, PerPage: p.Size, TotalPages: (total + p.Size - 1) / p.Size}
	if shown > 0 && before+shown < total {
		out.Next = &Next{PerPage: p.Size, StartingAfter: strconv.FormatInt(last, 10)}
	}
	return out
}

// Like makes a pattern for ILIKE that finds text as it is.
func Like(text string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
}
