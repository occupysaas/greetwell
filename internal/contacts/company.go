package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// firm is a company as the database has it.
type firm struct {
	id, companyID                 string
	seq                           int64
	name, plan, website, industry *string
	size, spend                   *int64
	remoteCreated                 *time.Time
	created, updated              time.Time
	customAttrs                   map[string]any
	users                         int
	tags                          []TagBasic
	segments                      []ShownSegment
}

// firmUsers counts the users of a company f that aren't archived.
const firmUsers = `(SELECT count(*) FROM contact_companies l JOIN contacts c ON c.id = l.contact_id
	WHERE l.company_id = f.id AND c.role = 'user' AND NOT c.archived)`

const firmColumns = `f.id, f.company_id, f.seq, f.name, f.plan, f.website, f.industry, f.size, f.monthly_spend,
	f.remote_created_at, f.created_at, f.updated_at, f.custom_attributes, ` + firmUsers + `,
	coalesce((SELECT jsonb_agg(jsonb_build_object('type', 'tag', 'id', t.id::text, 'name', t.name) ORDER BY lower(t.name), t.id)
		FROM company_tags ct JOIN tags t ON t.id = ct.tag_id WHERE ct.company_id = f.id), '[]')`

func scanFirm(row pgx.CollectableRow) (firm, error) {
	var f firm
	var rawAttrs []byte
	err := row.Scan(&f.id, &f.companyID, &f.seq, &f.name, &f.plan, &f.website, &f.industry, &f.size, &f.spend,
		&f.remoteCreated, &f.created, &f.updated, &rawAttrs, &f.users, &f.tags)
	f.customAttrs = ParseStoredAttributes(rawAttrs)
	return f, err
}

func getFirm(ctx context.Context, db querier, condition string, args ...any) (firm, error) {
	rows, err := db.Query(ctx, "SELECT "+firmColumns+" FROM companies f WHERE "+condition, args...)
	if err != nil {
		return firm{}, err
	}
	f, err := pgx.CollectExactlyOneRow(rows, scanFirm)
	if errors.Is(err, pgx.ErrNoRows) {
		return firm{}, errCompany
	}
	return f, err
}

type plan struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// company is a firm as the compatible API shows one.
type company struct {
	Type             string         `json:"type"`
	ID               string         `json:"id"`
	CompanyID        string         `json:"company_id"`
	AppID            string         `json:"app_id"`
	Name             *string        `json:"name,omitempty"`
	Plan             any            `json:"plan"`
	Size             *int64         `json:"size,omitempty"`
	Website          *string        `json:"website,omitempty"`
	Industry         *string        `json:"industry,omitempty"`
	MonthlySpend     int64          `json:"monthly_spend"`
	RemoteCreatedAt  *int64         `json:"remote_created_at,omitempty"`
	CreatedAt        int64          `json:"created_at"`
	UpdatedAt        int64          `json:"updated_at"`
	SessionCount     int            `json:"session_count"`
	UserCount        int            `json:"user_count"`
	CustomAttributes map[string]any `json:"custom_attributes"`
	Tags             map[string]any `json:"tags"`
	Segments         map[string]any `json:"segments"`
}

func (f firm) company() company {
	attrs := f.customAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	tags := f.tags
	if tags == nil {
		tags = []TagBasic{}
	}
	segs := f.segments
	if segs == nil {
		segs = []ShownSegment{}
	}
	c := company{
		Type: "company", ID: f.id, CompanyID: f.companyID, AppID: compat.Workspace, Name: f.name, Plan: struct{}{}, Size: f.size,
		Website: f.website, Industry: f.industry, RemoteCreatedAt: compat.Seconds(f.remoteCreated), CreatedAt: f.created.Unix(),
		UpdatedAt: f.updated.Unix(), UserCount: f.users,
		CustomAttributes: attrs,
		Tags:             map[string]any{"type": "tag.list", "tags": tags},
		Segments:         map[string]any{"type": "segment.list", "segments": segs},
	}
	if f.spend != nil {
		c.MonthlySpend = *f.spend
	}
	if f.plan != nil {
		// Plans are only names here.
		c.Plan = plan{"plan", *f.plan, *f.plan}
	}
	return c
}

type companyList struct {
	Type        string        `json:"type"`
	Data        []company     `json:"data"`
	TotalCount  *int          `json:"total_count"`
	Pages       *compat.Pages `json:"pages"`
	ScrollParam string        `json:"scroll_param,omitempty"`
}

// firms returns a part of the companies for which condition is true, newest
// first or with asc oldest first, and how many there are and come before it.
func (s *Service) firms(ctx context.Context, p compat.Part, asc bool, condition string, args ...any) (found []firm, total, before int, err error) {
	direction, later, earlier := "DESC", "<", ">="
	if asc {
		direction, later, earlier = "ASC", ">", "<="
	}
	n := len(args)
	err = s.DB.QueryRow(ctx, fmt.Sprintf("SELECT count(*), count(*) FILTER (WHERE $%d > 0 AND f.seq %s $%d) FROM companies f WHERE %s", n+1, earlier, n+1, condition),
		append(slices.Clone(args), p.After)...).Scan(&total, &before)
	if err != nil {
		return
	}
	offset := 0
	if p.After == 0 {
		offset = (p.Page - 1) * p.Size
		before = offset
	}
	rows, err := s.DB.Query(ctx, fmt.Sprintf("SELECT %s FROM companies f WHERE %s AND ($%d = 0 OR f.seq %s $%d) ORDER BY f.seq %s LIMIT $%d OFFSET $%d",
		firmColumns, condition, n+1, later, n+1, direction, n+2, n+3), append(slices.Clone(args), p.After, p.Size, offset)...)
	if err != nil {
		return
	}
	found, err = pgx.CollectRows(rows, scanFirm)
	return
}

func (s *Service) companies(w http.ResponseWriter, r *http.Request, p compat.Part, asc bool, condition string, args ...any) error {
	found, total, before, err := s.firms(r.Context(), p, asc, condition, args...)
	if err != nil {
		return err
	}
	out := companyList{Type: "list", Data: []company{}, TotalCount: &total}
	var last int64
	for _, f := range found {
		out.Data = append(out.Data, f.company())
		last = f.seq
	}
	out.Pages = p.Pages(total, before, len(found), last)
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

// withUsers are the companies that the compatible API lists.
const withUsers = `EXISTS (SELECT FROM contact_companies l JOIN contacts c ON c.id = l.contact_id
	WHERE l.company_id = f.id AND c.role = 'user' AND NOT c.archived)`

// findCompany finds one company, also without users, or lists them.
func (s *Service) findCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 15)
	name, companyID := q.Text("name"), q.Text("company_id")
	tagIDText, segmentID := q.Text("tag_id"), q.Text("segment_id")
	var tagID int64
	if tagIDText != "" {
		var ok bool
		if tagID, ok = httpapi.ParseID(tagIDText); !ok {
			q.Wrong("tag_id", "It must be a tag id.")
		}
	}
	if name != "" && companyID != "" {
		q.Wrong("name", "Send either this or company_id.")
	}
	if err := q.Err(); err != nil {
		return err
	}
	if tagID > 0 || segmentID != "" {
		search := &compat.Query{}
		cond := "true"
		if tagID > 0 {
			cond += " AND EXISTS (SELECT FROM company_tags ct WHERE ct.company_id = f.id AND ct.tag_id = " + search.Arg(tagID) + ")"
		}
		if segmentID != "" {
			segCond, err := s.segmentConditionInto(r.Context(), "company", segmentID, search)
			if err != nil {
				return err
			}
			cond += " AND (" + segCond + ")"
		}
		return s.companies(w, r, p, false, cond, search.Args...)
	}
	if name == "" && companyID == "" {
		return s.companies(w, r, p, false, withUsers)
	}
	condition, value := "lower(f.name) = lower($1)", name
	if companyID != "" {
		condition, value = "f.company_id = $1", companyID
	}
	var known bool
	if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM companies f WHERE "+condition+")", value).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errCompany
	}
	return s.companies(w, r, p, false, condition, value)
}

func (s *Service) listCompanies(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 15)
	asc := q.OneOf("order", "asc", "desc") == "asc"
	if err := q.Err(); err != nil {
		return err
	}
	return s.companies(w, r, p, asc, withUsers)
}

// scrollCompanies gives all companies in parts of 100. The parameter is the last
// one's place, so any number of programs can scroll, for as long as they like.
func (s *Service) scrollCompanies(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.Part{Size: 100, Page: 1}
	scroll := q.Text("scroll_param")
	if scroll != "" {
		if p.After = p.Cursor(scroll); p.After == 0 {
			q.Wrong("scroll_param", "Use the one from the answer before.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	found, _, _, err := s.firms(r.Context(), p, false, withUsers)
	if err != nil {
		return err
	}
	out := companyList{Type: "list", Data: []company{}, ScrollParam: scroll}
	for _, f := range found {
		out.Data = append(out.Data, f.company())
		out.ScrollParam = strconv.FormatInt(f.seq, 10)
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) showCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	f, err := getFirm(r.Context(), s.DB, "f.id = $1", r.PathValue("company_id"))
	if err != nil {
		return err
	}
	if f.segments, err = s.matchingSegments(r.Context(), "company", f.id); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, f.company())
	return nil
}

type companyRequest struct {
	Name             compat.Field[string] `json:"name"`
	Plan             compat.Field[string] `json:"plan"`
	Size             compat.Field[int64]  `json:"size"`
	Website          compat.Field[string] `json:"website"`
	Industry         compat.Field[string] `json:"industry"`
	MonthlySpend     compat.Field[int64]  `json:"monthly_spend"`
	CustomAttributes json.RawMessage      `json:"custom_attributes"`
}

func (c companyRequest) apply(ctx context.Context, db querier, f *firm, wrong compat.Problems) error {
	wrong.Text("name", c.Name, compat.ShortText, &f.name)
	wrong.Text("plan", c.Plan, compat.ShortText, &f.plan)
	wrong.Text("industry", c.Industry, compat.ShortText, &f.industry)
	wrong.Link("website", c.Website, &f.website)
	wrong.Amount("size", c.Size, &f.size)
	wrong.Amount("monthly_spend", c.MonthlySpend, &f.spend)
	attrs, changed, err := ValidateAttributes(ctx, db, "company", c.CustomAttributes, f.customAttrs, wrong)
	if err != nil {
		return err
	}
	if changed {
		f.customAttrs = attrs
	}
	return nil
}

func (f firm) store(ctx context.Context, tx pgx.Tx) error {
	attrs := f.customAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	rawAttrs, err := json.Marshal(attrs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE companies SET name = $2, plan = $3, size = $4, website = $5, industry = $6, monthly_spend = $7,
		remote_created_at = $8, custom_attributes = $9, updated_at = now() WHERE id = $1`,
		f.id, f.name, f.plan, f.size, f.website, f.industry, f.spend, f.remoteCreated, rawAttrs)
	if err != nil {
		return err
	}
	return invalidateSegmentCounts(ctx, tx, "company")
}

// saveCompany creates the company with this company_id, or changes it.
func (s *Service) saveCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		companyRequest
		CompanyID       compat.Field[string] `json:"company_id"`
		RemoteCreatedAt compat.Field[int64]  `json:"remote_created_at"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	var companyID *string
	wrong.Text("company_id", body.CompanyID, compat.ShortText, &companyID)
	if companyID == nil && wrong["company_id"] == "" {
		wrong["company_id"] = "It is missing."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	return s.changeCompany(w, r, func(ctx context.Context, tx pgx.Tx) (firm, error) {
		if _, err := tx.Exec(ctx, "INSERT INTO companies (id, company_id) VALUES ($1, $2) ON CONFLICT (company_id) DO NOTHING", compat.NewID(), *companyID); err != nil {
			return firm{}, err
		}
		f, err := getFirm(ctx, tx, "f.company_id = $1 FOR UPDATE", *companyID)
		if err != nil {
			return f, err
		}
		if err := body.apply(ctx, tx, &f, wrong); err != nil {
			return f, err
		}
		wrong.Time("remote_created_at", body.RemoteCreatedAt, &f.remoteCreated)
		return f, wrong.Err()
	})
}

func (s *Service) updateCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[companyRequest](w, r)
	if err != nil {
		return err
	}
	return s.changeCompany(w, r, func(ctx context.Context, tx pgx.Tx) (firm, error) {
		f, err := getFirm(ctx, tx, "f.id = $1 FOR UPDATE", r.PathValue("company_id"))
		if err != nil {
			return f, err
		}
		wrong := compat.Problems{}
		if err := body.apply(ctx, tx, &f, wrong); err != nil {
			return f, err
		}
		return f, wrong.Err()
	})
}

// changeCompany stores what get returns, and answers with it.
func (s *Service) changeCompany(w http.ResponseWriter, r *http.Request, get func(context.Context, pgx.Tx) (firm, error)) error {
	ctx := r.Context()
	var f firm
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		if f, err = get(ctx, tx); err != nil {
			return err
		}
		if err := f.store(ctx, tx); err != nil {
			return err
		}
		f, err = getFirm(ctx, tx, "f.id = $1", f.id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, f.company())
	return nil
}

func (s *Service) deleteCompany(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id := r.PathValue("company_id")
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), "DELETE FROM companies WHERE id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errCompany
		}
		if err := invalidateSegmentCounts(r.Context(), tx, "company"); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, u.Actor(), audit.Entry{Action: audit.CompanyDeleted, Subject: id})
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"id": r.PathValue("company_id"), "object": "company", "deleted": true})
	return nil
}

// companyContacts leaves out those that are archived, like every list.
func (s *Service) companyContacts(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 50)
	if err := q.Err(); err != nil {
		return err
	}
	id := r.PathValue("company_id")
	if _, err := getFirm(r.Context(), s.DB, "f.id = $1", id); err != nil {
		return err
	}
	return s.people(w, r, p, "NOT c.archived AND c.id IN (SELECT contact_id FROM contact_companies WHERE company_id = $1)", id)
}

// contactCompanies has its own form of pages: next is an address.
func (s *Service) contactCompanies(w http.ResponseWriter, r *http.Request) error {
	q := httpapi.ReadQuery(r)
	p := compat.ReadPart(q, 50)
	if err := q.Err(); err != nil {
		return err
	}
	id := r.PathValue("contact_id")
	if _, err := getPerson(r.Context(), s.DB, "c.id = $1", id); err != nil {
		return err
	}
	found, total, before, err := s.firms(r.Context(), p, false, "f.id IN (SELECT company_id FROM contact_companies WHERE contact_id = $1)", id)
	if err != nil {
		return err
	}
	companies := []company{}
	for _, f := range found {
		companies = append(companies, f.company())
	}
	var following *string
	if len(found) > 0 && before+len(found) < total {
		address := fmt.Sprintf("%s/contacts/%s/companies?per_page=%d&starting_after=%d", s.Auth.Origin(r), id, p.Size, found[len(found)-1].seq)
		following = &address
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "companies": companies, "total_count": total, "pages": map[string]any{
		"type": "pages", "page": before/p.Size + 1, "per_page": p.Size, "total_pages": (total + p.Size - 1) / p.Size, "next": following,
	}})
	return nil
}

const mostCompanies = 1000

func (s *Service) attachCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		ID string `json:"id"`
	}](w, r)
	if err != nil {
		return err
	}
	if body.ID == "" {
		return &httpapi.Error{Status: http.StatusBadRequest, Code: "parameter_not_found", Message: "Send the id of the company."}
	}
	return s.link(w, r, body.ID, func(ctx context.Context, tx pgx.Tx, p person) error {
		if p.companies >= mostCompanies {
			return &httpapi.Error{Status: http.StatusBadRequest, Code: "contact_company_limit_exceeded",
				Message: fmt.Sprintf("A contact can have at most %d companies.", mostCompanies)}
		}
		_, err := tx.Exec(ctx, "INSERT INTO contact_companies VALUES ($1, $2) ON CONFLICT DO NOTHING", p.id, body.ID)
		return err
	})
}

func (s *Service) detachCompany(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id := r.PathValue("company_id")
	return s.link(w, r, id, func(ctx context.Context, tx pgx.Tx, p person) error {
		tag, err := tx.Exec(ctx, "DELETE FROM contact_companies WHERE contact_id = $1 AND company_id = $2", p.id, id)
		if err == nil && tag.RowsAffected() == 0 {
			return errCompany
		}
		return err
	})
}

// link locks the contact, runs do, and answers with the company after it.
func (s *Service) link(w http.ResponseWriter, r *http.Request, companyID string, do func(context.Context, pgx.Tx, person) error) error {
	ctx := r.Context()
	var f firm
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		p, err := getPerson(ctx, tx, "c.id = $1 FOR UPDATE", r.PathValue("contact_id"))
		if err != nil {
			return err
		}
		if _, err := getFirm(ctx, tx, "f.id = $1 FOR SHARE", companyID); err != nil {
			return err
		}
		if err := do(ctx, tx, p); err != nil {
			return err
		}
		f, err = getFirm(ctx, tx, "f.id = $1", companyID)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, f.company())
	return nil
}
