package contacts

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// The operations in this file are Greetwell's own, for the web app.

const appPage = 100

type contactSummary struct {
	ID       string  `json:"id"`
	Role     string  `json:"role"`
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	Phone    *string `json:"phone"`
	Archived bool    `json:"archived"`
	Blocked  bool    `json:"blocked"`

	seq int64
}

const summaryColumns = "c.id, c.role, c.name, c.email, c.phone, c.archived, c.blocked, c.seq"

func scanSummary(row pgx.CollectableRow) (contactSummary, error) {
	var c contactSummary
	err := row.Scan(&c.ID, &c.Role, &c.Name, &c.Email, &c.Phone, &c.Archived, &c.Blocked, &c.seq)
	return c, err
}

// words makes a condition: each word of text is in one of the columns.
func words(q *compat.Query, text string, columns ...string) string {
	condition := "true"
	for _, word := range strings.Fields(text) {
		pattern := q.Arg("%" + compat.Like(word) + "%")
		found := make([]string, len(columns))
		for i, column := range columns {
			found[i] = column + " ILIKE " + pattern
		}
		condition += " AND (" + strings.Join(found, " OR ") + ")"
	}
	return condition
}

const longestSearch = 200

// readSearch reads q and cursor.
func readSearch(q *httpapi.Query) (string, int64) {
	text := q.Text("q")
	if len(text) > longestSearch {
		q.Wrong("q", fmt.Sprintf("It can have at most %d characters.", longestSearch))
	}
	if after := q.Cursor("newest"); after != nil {
		return text, after.ID
	}
	return text, 0
}

func (s *Service) appContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	text, after := readSearch(q)
	view := q.OneOf("view", "users", "leads", "archived")
	tagText, segmentID := q.Text("tag"), q.Text("segment")
	var tagID int64
	if tagText != "" {
		var ok bool
		if tagID, ok = httpapi.ParseID(tagText); !ok {
			q.Wrong("tag", "It must be a tag id.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	search := &compat.Query{}
	condition := words(search, text, "c.name", "c.email", "c.phone")
	if view == "archived" {
		condition += " AND c.archived"
	} else {
		condition += " AND NOT c.archived"
	}
	if view == "users" || view == "leads" {
		condition += " AND c.role = " + search.Arg(strings.TrimSuffix(view, "s"))
	}
	if tagID > 0 {
		condition += " AND EXISTS (SELECT FROM contact_tags ct WHERE ct.contact_id = c.id AND ct.tag_id = " + search.Arg(tagID) + ")"
	}
	if segmentID != "" {
		segCond, err := s.segmentConditionInto(r.Context(), "contact", segmentID, search)
		if err != nil {
			return err
		}
		condition += " AND (" + segCond + ")"
	}
	if after > 0 {
		condition += " AND c.seq < " + search.Arg(after)
	}
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf("SELECT %s FROM contacts c WHERE %s ORDER BY c.seq DESC LIMIT %d", summaryColumns, condition, appPage+1), search.Args...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, scanSummary)
	if err != nil {
		return err
	}
	var next *string
	if len(found) > appPage {
		found = found[:appPage]
		address := q.Next(w, r, httpapi.Cursor{Sort: "newest", ID: found[appPage-1].seq})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"contacts": append([]contactSummary{}, found...), "next": next})
	return nil
}

func (s *Service) appContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	p, err := getPerson(r.Context(), s.DB, "c.id = $1", r.PathValue("id"))
	if err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), "SELECT "+summaryColumns+" FROM contacts c WHERE c.email = $1 AND c.id <> $2 ORDER BY c.seq DESC LIMIT 20", p.email, p.id)
	if err != nil {
		return err
	}
	same, err := pgx.CollectRows(rows, scanSummary)
	if err != nil {
		return err
	}
	var mark *string
	if err := s.DB.QueryRow(r.Context(), "SELECT (SELECT mark FROM visitor_networks WHERE contact_id=$1 AND "+recentNetwork+")", p.id).Scan(&mark); err != nil {
		return err
	}
	var more bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT FROM conversations c JOIN tickets k ON k.conversation_id=c.id
		WHERE (c.internal OR k.company_id IS NOT NULL OR k.fields<>'{}' OR EXISTS(SELECT FROM conversation_parts p WHERE p.conversation_id=c.id AND p.kind='ticket_field' AND NOT p.redacted))
		AND c.id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id=$1 UNION SELECT conversation_id FROM conversation_parts WHERE contact_id=$1)
		AND `+u.Access.ConversationsSQL("c", u.Number)+")", p.id).Scan(&more); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"privateTickets": more, "network": mark, "archived": p.archived, "blocked": p.blocked, "duplicates": append([]contactSummary{}, same...)})
	return nil
}

type companySummary struct {
	ID        string  `json:"id"`
	CompanyID string  `json:"companyId"`
	Name      *string `json:"name"`
	Users     int     `json:"users"`

	seq int64
}

func (s *Service) appCompanies(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	text, after := readSearch(q)
	tagText, segmentID := q.Text("tag"), q.Text("segment")
	var tagID int64
	if tagText != "" {
		var ok bool
		if tagID, ok = httpapi.ParseID(tagText); !ok {
			q.Wrong("tag", "It must be a tag id.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	search := &compat.Query{}
	condition := words(search, text, "f.name", "f.company_id")
	if tagID > 0 {
		condition += " AND EXISTS (SELECT FROM company_tags ct WHERE ct.company_id = f.id AND ct.tag_id = " + search.Arg(tagID) + ")"
	}
	if segmentID != "" {
		segCond, err := s.segmentConditionInto(r.Context(), "company", segmentID, search)
		if err != nil {
			return err
		}
		condition += " AND (" + segCond + ")"
	}
	if after > 0 {
		condition += " AND f.seq < " + search.Arg(after)
	}
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf("SELECT f.id, f.company_id, f.name, %s, f.seq FROM companies f WHERE %s ORDER BY f.seq DESC LIMIT %d", firmUsers, condition, appPage+1), search.Args...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (companySummary, error) {
		var c companySummary
		err := row.Scan(&c.ID, &c.CompanyID, &c.Name, &c.Users, &c.seq)
		return c, err
	})
	if err != nil {
		return err
	}
	var next *string
	if len(found) > appPage {
		found = found[:appPage]
		address := q.Next(w, r, httpapi.Cursor{Sort: "newest", ID: found[appPage-1].seq})
		next = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"companies": append([]companySummary{}, found...), "next": next})
	return nil
}

// addCompany never changes a company that exists, unlike saveCompany: someone who
// types a company_id that is taken should find out.
func (s *Service) addCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name             compat.Field[string] `json:"name"`
		CompanyID        compat.Field[string] `json:"companyId"`
		Website          compat.Field[string] `json:"website"`
		Industry         compat.Field[string] `json:"industry"`
		Plan             compat.Field[string] `json:"plan"`
		Size             compat.Field[int64]  `json:"size"`
		CustomAttributes json.RawMessage      `json:"customAttributes"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	f := firm{id: compat.NewID(), customAttrs: map[string]any{}}
	if err := (companyRequest{Name: body.Name, Website: body.Website, Industry: body.Industry, Plan: body.Plan, Size: body.Size, CustomAttributes: body.CustomAttributes}).apply(r.Context(), s.DB, &f, wrong); err != nil {
		return err
	}
	var companyID *string
	wrong.Text("companyId", body.CompanyID, compat.ShortText, &companyID)
	if f.name == nil && wrong["name"] == "" {
		wrong["name"] = "It is missing."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	if companyID == nil {
		companyID = &f.id
	}
	_, err = s.DB.Exec(r.Context(), "INSERT INTO companies (id, company_id, name, website, industry, plan, size, custom_attributes) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
		f.id, *companyID, f.name, f.website, f.industry, f.plan, f.size, f.customAttrs)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "companies_company_id_key" {
		return httpapi.Fail(http.StatusConflict, "Another company has this company_id.")
	}
	if err != nil {
		return err
	}
	_, _ = s.DB.Exec(r.Context(), "UPDATE segments SET counted_at = NULL WHERE model = 'company' AND counted_at IS NOT NULL")
	httpapi.JSON(w, http.StatusCreated, companySummary{ID: f.id, CompanyID: *companyID, Name: f.name})
	return nil
}

// deletion answers with what goes with a contact.
func (s *Service) deletion(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id := r.PathValue("id")
	if _, err := getPerson(r.Context(), s.DB, "c.id = $1", id); err != nil {
		return err
	}
	var out struct {
		// Conversations go completely. In Shared ones only the contact's texts do.
		Conversations int `json:"conversations"`
		Kept          int `json:"keptTickets"`
		Shared        int `json:"shared"`
	}
	// Use the same exceptions as forget_conversations for work that survives.
	err := s.DB.QueryRow(r.Context(), `SELECT count(*) FILTER (WHERE NOT others AND NOT kept),
    count(*) FILTER (WHERE others), count(*) FILTER (WHERE kept)
  FROM (
    SELECT EXISTS (SELECT FROM conversation_contacts o WHERE o.conversation_id = c.id AND o.contact_id <> $1)
        OR NOT EXISTS (SELECT FROM conversation_contacts m WHERE m.conversation_id = c.id AND m.contact_id = $1) AS others,
      c.internal AND (y.category = 'Tracker' OR EXISTS (
        SELECT FROM ticket_links l JOIN conversation_contacts cc ON cc.conversation_id = l.conversation
        WHERE l.ticket = c.id AND cc.contact_id <> $1)) AS kept
    FROM conversations c LEFT JOIN tickets k ON k.conversation_id = c.id LEFT JOIN ticket_types y ON y.id = k.type
    WHERE c.id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = $1
      UNION SELECT conversation_id FROM conversation_parts WHERE contact_id = $1)
    AND (NOT c.internal OR `+u.Access.ConversationsSQL("c", u.Number)+")) x", id).Scan(&out.Conversations, &out.Shared, &out.Kept)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}
