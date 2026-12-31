package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	longestSegmentName = 100
	segmentCountTTL    = 60 * time.Second
)

var errSegment = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such segment."}

type segmentRow struct {
	id          string
	seq         int64
	model       string
	personType  string
	name        string
	query       json.RawMessage
	cachedCount int
	countedAt   *time.Time
	createdAt   time.Time
	updatedAt   time.Time
}

// ShownSegment is a segment as the compatible API returns it.
type ShownSegment struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	PersonType string `json:"person_type"`
	Count      *int   `json:"count,omitempty"`
}

// SavedSegment is a segment as Greetwell's own API returns it.
type SavedSegment struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Model      string          `json:"model"`
	PersonType string          `json:"personType"`
	Query      json.RawMessage `json:"query"`
	Count      int             `json:"count"`
	CountedAt  *int64          `json:"countedAt"`
	CreatedAt  int64           `json:"createdAt"`
	UpdatedAt  int64           `json:"updatedAt"`
}

func (r segmentRow) compat(includeCount bool) ShownSegment {
	out := ShownSegment{
		Type:       "segment",
		ID:         r.id,
		Name:       r.name,
		CreatedAt:  r.createdAt.Unix(),
		UpdatedAt:  r.updatedAt.Unix(),
		PersonType: r.personType,
	}
	if includeCount {
		c := r.cachedCount
		out.Count = &c
	}
	return out
}

func (r segmentRow) saved() SavedSegment {
	return SavedSegment{
		ID:         r.id,
		Name:       r.name,
		Model:      r.model,
		PersonType: r.personType,
		Query:      r.query,
		Count:      r.cachedCount,
		CountedAt:  compat.Seconds(r.countedAt),
		CreatedAt:  r.createdAt.Unix(),
		UpdatedAt:  r.updatedAt.Unix(),
	}
}

const segmentColumns = `id, seq, model, person_type, name, query, cached_count, counted_at, created_at, updated_at`

func scanSegment(row pgx.CollectableRow) (segmentRow, error) {
	var r segmentRow
	err := row.Scan(&r.id, &r.seq, &r.model, &r.personType, &r.name, &r.query, &r.cachedCount, &r.countedAt, &r.createdAt, &r.updatedAt)
	return r, err
}

func pgxCollectSegment(rows pgx.Rows) (segmentRow, error) {
	seg, err := pgx.CollectExactlyOneRow(rows, scanSegment)
	if errors.Is(err, pgx.ErrNoRows) {
		return segmentRow{}, errSegment
	}
	return seg, err
}

// companySearchable are the allowlisted fields for company segments.
// Notice: zero conversation fields exist in either contactSegmentFields or companySearchable,
// so segment membership and cached_count can NEVER depend on conversations a reader cannot open.
var companySearchable = map[string]compat.SearchField{
	"id":                {Column: "f.id", Kind: compat.Text, Lower: true},
	"company_id":        {Column: "f.company_id", Kind: compat.Text},
	"name":              {Column: "f.name", Kind: compat.Text},
	"plan":              {Column: "f.plan", Kind: compat.Text},
	"industry":          {Column: "f.industry", Kind: compat.Text},
	"website":           {Column: "f.website", Kind: compat.Text},
	"size":              {Column: "f.size", Kind: compat.Number},
	"monthly_spend":     {Column: "f.monthly_spend", Kind: compat.Number},
	"created_at":        {Column: "f.created_at", Kind: compat.Date},
	"updated_at":        {Column: "f.updated_at", Kind: compat.Date},
	"remote_created_at": {Column: "f.remote_created_at", Kind: compat.Date},
	"tag_id":            {Column: "ft.tag_id", Kind: compat.Number, Within: "EXISTS (SELECT FROM company_tags ft WHERE ft.company_id = f.id AND %s)"},
}

// contactSegmentFields are the allowlisted fields for contact segments (no conversation fields).
func contactSegmentFields() map[string]compat.SearchField {
	fields := make(map[string]compat.SearchField, len(searchable)+1)
	for k, v := range searchable {
		fields[k] = v
	}
	fields["tag_id"] = compat.SearchField{
		Column: "ct.tag_id",
		Kind:   compat.Number,
		Within: "EXISTS (SELECT FROM contact_tags ct WHERE ct.contact_id = c.id AND %s)",
	}
	return fields
}

func compileSegment(ctx context.Context, db querier, model, personType string, rawQuery json.RawMessage) (string, []any, error) {
	q := &compat.Query{}
	cond, err := compileSegmentInto(ctx, db, model, personType, rawQuery, q)
	return cond, q.Args, err
}

func compileSegmentInto(ctx context.Context, db querier, model, personType string, rawQuery json.RawMessage, q *compat.Query) (string, error) {
	var f compat.Filter
	if err := json.Unmarshal(rawQuery, &f); err != nil {
		return "", compat.WrongQuery("It must be a valid filter object.")
	}
	defs, err := LoadAttributes(ctx, db, model)
	if err != nil {
		return "", err
	}
	var fields map[string]compat.SearchField
	alias := "c"
	if model == "company" {
		fields = companySearchable
		alias = "f"
	} else {
		fields = contactSegmentFields()
	}
	prevFields, prevLookup := q.Fields, q.Lookup
	q.Fields = fields
	q.Lookup = func(q *compat.Query, name string) (compat.SearchField, bool) {
		return AttributeSearchField(defs, alias, name, q)
	}
	cond, err := q.Compile(f)
	q.Fields, q.Lookup = prevFields, prevLookup
	if err != nil {
		return "", err
	}
	if model == "contact" {
		base := "NOT c.archived"
		if personType == "user" {
			base += " AND c.role = 'user'"
		}
		cond = base + " AND (" + cond + ")"
	}
	return cond, nil
}

func (s *Service) segmentConditionInto(ctx context.Context, model, id string, q *compat.Query) (string, error) {
	rows, err := s.DB.Query(ctx, "SELECT "+segmentColumns+" FROM segments WHERE id = $1 AND model = $2", id, model)
	if err != nil {
		return "", err
	}
	seg, err := pgx.CollectExactlyOneRow(rows, scanSegment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errSegment
	}
	if err != nil {
		return "", err
	}
	return compileSegmentInto(ctx, s.DB, seg.model, seg.personType, seg.query, q)
}

// invalidateSegmentCounts marks cached counts stale inside the caller's write transaction.
func invalidateSegmentCounts(ctx context.Context, tx pgx.Tx, model string) error {
	_, err := tx.Exec(ctx, "UPDATE segments SET counted_at = NULL WHERE model = $1 AND counted_at IS NOT NULL", model)
	return err
}

func (s *Service) refreshSegmentCount(ctx context.Context, seg *segmentRow) error {
	if seg.countedAt != nil && time.Since(*seg.countedAt) < segmentCountTTL {
		return nil
	}
	cond, args, err := compileSegment(ctx, s.DB, seg.model, seg.personType, seg.query)
	if err != nil {
		return err
	}
	table := "contacts c"
	if seg.model == "company" {
		table = "companies f"
	}
	var count int
	if err := s.DB.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE "+cond, args...).Scan(&count); err != nil {
		return err
	}
	now := time.Now().UTC()
	_, _ = s.DB.Exec(ctx, "UPDATE segments SET cached_count = $2, counted_at = $3 WHERE id = $1", seg.id, count, now)
	seg.cachedCount = count
	seg.countedAt = &now
	return nil
}

func (s *Service) segmentCondition(ctx context.Context, model, id string) (string, []any, error) {
	rows, err := s.DB.Query(ctx, "SELECT "+segmentColumns+" FROM segments WHERE id = $1 AND model = $2", id, model)
	if err != nil {
		return "", nil, err
	}
	seg, err := pgx.CollectExactlyOneRow(rows, scanSegment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, errSegment
	}
	if err != nil {
		return "", nil, err
	}
	return compileSegment(ctx, s.DB, seg.model, seg.personType, seg.query)
}

func (s *Service) listSegments(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	includeCount := q.Bool("include_count")
	if err := q.Err(); err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), "SELECT "+segmentColumns+" FROM segments ORDER BY lower(name), id")
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, scanSegment)
	if err != nil {
		return err
	}
	shown := make([]ShownSegment, 0, len(all))
	for i := range all {
		if includeCount {
			if err := s.refreshSegmentCount(r.Context(), &all[i]); err != nil {
				return err
			}
		}
		shown = append(shown, all[i].compat(includeCount))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "segment.list", "segments": shown, "pages": map[string]any{}})
	return nil
}

func (s *Service) retrieveSegment(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	rows, err := s.DB.Query(r.Context(), "SELECT "+segmentColumns+" FROM segments WHERE id = $1", r.PathValue("segment_id"))
	if err != nil {
		return err
	}
	seg, err := pgx.CollectExactlyOneRow(rows, scanSegment)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSegment
	}
	if err != nil {
		return err
	}
	if err := s.refreshSegmentCount(r.Context(), &seg); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, seg.compat(true))
	return nil
}

func (s *Service) matchingSegments(ctx context.Context, model, entityID string) ([]ShownSegment, error) {
	rows, err := s.DB.Query(ctx, "SELECT "+segmentColumns+" FROM segments WHERE model = $1 ORDER BY lower(name), id", model)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, scanSegment)
	if err != nil {
		return nil, err
	}
	matched := []ShownSegment{}
	table, alias := "contacts c", "c"
	if model == "company" {
		table, alias = "companies f", "f"
	}
	for _, seg := range all {
		cond, args, err := compileSegment(ctx, s.DB, seg.model, seg.personType, seg.query)
		if err != nil {
			return nil, err
		}
		n := len(args) + 1
		var ok bool
		if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM "+table+" WHERE "+alias+".id = $"+strconv.Itoa(n)+" AND ("+cond+"))", append(args, entityID)...).Scan(&ok); err != nil {
			return nil, err
		}
		if ok {
			matched = append(matched, seg.compat(false))
		}
	}
	return matched, nil
}

func (s *Service) listContactSegments(w http.ResponseWriter, r *http.Request) error {
	contactID := r.PathValue("contact_id")
	if _, err := getPerson(r.Context(), s.DB, "c.id = $1", contactID); err != nil {
		return err
	}
	matched, err := s.matchingSegments(r.Context(), "contact", contactID)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": matched})
	return nil
}

func (s *Service) listCompanySegments(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	companyID := r.PathValue("company_id")
	if _, err := getFirm(r.Context(), s.DB, "f.id = $1", companyID); err != nil {
		return err
	}
	matched, err := s.matchingSegments(r.Context(), "company", companyID)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": matched})
	return nil
}

func (s *Service) appSegments(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	model := q.OneOf("model", "contact", "company")
	if err := q.Err(); err != nil {
		return err
	}
	var rows pgx.Rows
	var err error
	if model != "" {
		rows, err = s.DB.Query(r.Context(), "SELECT "+segmentColumns+" FROM segments WHERE model = $1 ORDER BY lower(name), id", model)
	} else {
		rows, err = s.DB.Query(r.Context(), "SELECT "+segmentColumns+" FROM segments ORDER BY model, lower(name), id")
	}
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, scanSegment)
	if err != nil {
		return err
	}
	out := make([]SavedSegment, 0, len(all))
	for i := range all {
		if err := s.refreshSegmentCount(r.Context(), &all[i]); err != nil {
			return err
		}
		out = append(out, all[i].saved())
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"segments": out})
	return nil
}

func (s *Service) saveSegment(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id := r.PathValue("id")
	body, err := httpapi.ReadKnown[struct {
		Name       string          `json:"name"`
		Model      string          `json:"model"`
		PersonType string          `json:"personType"`
		Query      json.RawMessage `json:"query"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestSegmentName {
		wrong["name"] = "It can have at most 100 characters."
	}
	if body.Model != "contact" && body.Model != "company" {
		wrong["model"] = "It must be contact or company."
	}
	personType := body.PersonType
	if body.Model == "company" {
		if personType == "" {
			personType = "company"
		} else if personType != "company" {
			wrong["personType"] = "Company segments must have personType company."
		}
	} else if body.Model == "contact" {
		if personType == "" {
			personType = "contact"
		} else if personType != "contact" && personType != "user" {
			wrong["personType"] = "Contact segments must have personType contact or user."
		}
	}
	if len(body.Query) == 0 {
		wrong["query"] = "It is missing."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	// Validate query AST strictly against contact/company fields only (never conversations).
	if _, _, err := compileSegment(r.Context(), s.DB, body.Model, personType, body.Query); err != nil {
		return err
	}

	var seg segmentRow
	if id == "" {
		newID := compat.NewID()
		rows, err := s.DB.Query(r.Context(), `INSERT INTO segments (id, model, person_type, name, query)
			VALUES ($1, $2, $3, $4, $5) RETURNING `+segmentColumns, newID, body.Model, personType, name, body.Query)
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.ConstraintName == "segments_model_name" {
				return httpapi.Fail(http.StatusConflict, "Another segment already has this name.")
			}
			return err
		}
		seg, err = pgx.CollectExactlyOneRow(rows, scanSegment)
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.ConstraintName == "segments_model_name" {
				return httpapi.Fail(http.StatusConflict, "Another segment already has this name.")
			}
			return err
		}
	} else {
		rows, err := s.DB.Query(r.Context(), `UPDATE segments SET name = $2, person_type = $3, query = $4, counted_at = NULL, updated_at = now()
			WHERE id = $1 AND model = $5 RETURNING `+segmentColumns, id, name, personType, body.Query, body.Model)
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.ConstraintName == "segments_model_name" {
				return httpapi.Fail(http.StatusConflict, "Another segment already has this name.")
			}
			return err
		}
		seg, err = pgx.CollectExactlyOneRow(rows, scanSegment)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSegment
		}
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.ConstraintName == "segments_model_name" {
				return httpapi.Fail(http.StatusConflict, "Another segment already has this name.")
			}
			return err
		}
	}
	if err := s.refreshSegmentCount(r.Context(), &seg); err != nil {
		return err
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	httpapi.JSON(w, status, seg.saved())
	return nil
}

func (s *Service) deleteSegment(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	res, err := s.DB.Exec(r.Context(), "DELETE FROM segments WHERE id = $1", r.PathValue("id"))
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return errSegment
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
