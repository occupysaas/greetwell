package contacts

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"golang.org/x/net/html"
)

type note struct {
	Type      string            `json:"type"`
	ID        string            `json:"id"`
	CreatedAt int64             `json:"created_at"`
	Contact   map[string]string `json:"contact"`
	Author    *auth.Admin       `json:"author"`
	Body      string            `json:"body"`

	seq int64
}

const noteColumns = `n.id, n.contact_id, n.body, n.created_at, u.number, u.name, u.email FROM contact_notes n LEFT JOIN users u ON u.number = n.author`

func scanNote(row pgx.CollectableRow) (note, error) {
	n := note{Type: "note"}
	var contactID, body string
	var at time.Time
	var number *int64
	var name, email *string
	if err := row.Scan(&n.seq, &contactID, &body, &at, &number, &name, &email); err != nil {
		return n, err
	}
	n.ID, n.CreatedAt, n.Body = fmt.Sprint(n.seq), at.Unix(), toHTML(body)
	n.Contact = map[string]string{"type": "contact", "id": contactID}
	if number != nil {
		n.Author = auth.NewAdmin(*number, *name, *email)
	}
	return n, nil
}

func (s *Service) listNotes(w http.ResponseWriter, r *http.Request) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 50)
	if err := q.Err(); err != nil {
		return err
	}
	ctx, id := r.Context(), r.PathValue("contact_id")
	if _, err := getPerson(ctx, s.DB, "c.id = $1", id); err != nil {
		return err
	}
	var total, before int
	if err := s.DB.QueryRow(ctx, "SELECT count(*), count(*) FILTER (WHERE $2 > 0 AND id >= $2) FROM contact_notes WHERE contact_id = $1", id, p.After).Scan(&total, &before); err != nil {
		return err
	}
	offset := 0
	if p.After == 0 {
		offset = (p.Page - 1) * p.Size
		before = offset
	}
	rows, err := s.DB.Query(ctx, "SELECT "+noteColumns+" WHERE n.contact_id = $1 AND ($2 = 0 OR n.id < $2) ORDER BY n.id DESC LIMIT $3 OFFSET $4", id, p.After, p.Size, offset)
	if err != nil {
		return err
	}
	notes, err := pgx.CollectRows(rows, scanNote)
	if err != nil {
		return err
	}
	var last int64
	if len(notes) > 0 {
		last = notes[len(notes)-1].seq
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": append([]note{}, notes...), "total_count": total, "pages": p.Pages(total, before, len(notes), last)})
	return nil
}

func (s *Service) showNote(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, _ := httpapi.ParseID(r.PathValue("note_id")) // 0 is no note
	return s.oneNote(w, r, id)
}

func (s *Service) oneNote(w http.ResponseWriter, r *http.Request, id int64) error {
	rows, err := s.DB.Query(r.Context(), "SELECT "+noteColumns+" WHERE n.id = $1", id)
	if err != nil {
		return err
	}
	n, err := pgx.CollectExactlyOneRow(rows, scanNote)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no such note.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, n)
	return nil
}

const longestNote = 10_000

// createNote writes a note. Only an administrator can write one in someone
// else's name, such as a program that copies notes from elsewhere.
func (s *Service) createNote(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Body    string `json:"body"`
		AdminID any    `json:"admin_id"`
	}](w, r)
	if err != nil {
		return err
	}
	text := toText(body.Body)
	switch {
	case text == "":
		return httpapi.Invalid(map[string]string{"body": "It is missing."})
	case utf8.RuneCountInString(text) > longestNote:
		return httpapi.Invalid(map[string]string{"body": fmt.Sprintf("It can have at most %d characters.", longestNote)})
	}
	author := u.Number
	switch id := body.AdminID.(type) {
	case nil:
	case string:
		author, _ = httpapi.ParseID(id)
	case float64:
		if author = int64(id); float64(author) != id {
			author = 0 // nobody
		}
	default:
		return httpapi.Invalid(map[string]string{"admin_id": "It must be the id of a teammate."})
	}
	if author != u.Number && !u.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can write notes in someone else's name.")
	}
	ctx := r.Context()
	var known bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users WHERE number = $1)", author).Scan(&known); err != nil {
		return err
	}
	if !known {
		return &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such teammate."}
	}
	var id int64
	err = s.DB.QueryRow(ctx, "INSERT INTO contact_notes (contact_id, author, body) SELECT id, $2, $3 FROM contacts WHERE id = $1 RETURNING id",
		r.PathValue("contact_id"), author, text).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errContact
	}
	if err != nil {
		return err
	}
	return s.oneNote(w, r, id)
}

var manyLines = regexp.MustCompile(`\n{3,}`)

// toText turns HTML into plain text. Text without tags stays as it is.
func toText(source string) string {
	var out strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(source))
	hidden := ""
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			break
		}
		token := tokens.Token()
		switch kind {
		case html.TextToken:
			if hidden == "" {
				out.WriteString(token.Data)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			switch token.Data {
			case "br":
				out.WriteString("\n")
			case "script", "style":
				if kind == html.StartTagToken {
					hidden = token.Data
				}
			}
		case html.EndTagToken:
			switch token.Data {
			case hidden:
				hidden = ""
			case "p":
				out.WriteString("\n\n")
			case "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
				out.WriteString("\n")
			}
		}
	}
	text := strings.ReplaceAll(out.String(), "\r\n", "\n")
	return strings.TrimSpace(manyLines.ReplaceAllString(text, "\n\n"))
}

// toHTML is the other way round. It has no tags but p and br.
func toHTML(text string) string {
	var out strings.Builder
	for paragraph := range strings.SplitSeq(text, "\n\n") {
		out.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(paragraph), "\n", "<br>") + "</p>")
	}
	return out.String()
}
