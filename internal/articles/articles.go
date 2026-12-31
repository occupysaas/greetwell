// Package articles implements H1: Help center — collections, articles,
// Intercom-compatible API endpoints, Greetwell app endpoints, public SEO pages
// under /help/, and public widget search at /widget/help/search.
package articles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/richtext"
	"github.com/occupysaas/greetwell/internal/search"
)

const (
	defaultHelpCenterID  int64 = 1
	longestTitle               = 255
	longestDescription         = 1000
	longestCollDesc            = 2000
	longestBody                = 200_000
	longestSlug                = 120
	mostCollections            = 500
	mostArticles               = 10_000
	appPageSize                = 50
	compatDefaultPerPage       = 25
	widgetMaxLimit             = 20
	widgetDefaultLimit         = 10
)

// Service answers Help Center API, widget search, and public /help/ requests.
type Service struct {
	DB     *pgxpool.Pool
	Auth   *auth.Service
	Origin func(*http.Request) string
}

// Routes registers all Intercom-compatible, Greetwell app, widget search, and public /help/ routes.
func (s *Service) Routes(mux *http.ServeMux) {
	// Intercom-compatible Help Center & Articles API (13 operations from api/operations.json).
	mux.HandleFunc("GET /articles", s.Auth.Require(s.compatListArticles))
	mux.HandleFunc("POST /articles", s.writers(s.compatCreateArticle))
	mux.HandleFunc("GET /articles/search", s.Auth.Require(s.compatSearchArticles))
	mux.HandleFunc("GET /articles/{article_id}", s.Auth.Require(s.compatRetrieveArticle))
	mux.HandleFunc("PUT /articles/{article_id}", s.writers(s.compatUpdateArticle))
	mux.HandleFunc("DELETE /articles/{article_id}", s.writers(s.compatDeleteArticle))

	mux.HandleFunc("GET /help_center/collections", s.Auth.Require(s.compatListCollections))
	mux.HandleFunc("POST /help_center/collections", s.writers(s.compatCreateCollection))
	mux.HandleFunc("GET /help_center/collections/{collection_id}", s.Auth.Require(s.compatRetrieveCollection))
	mux.HandleFunc("PUT /help_center/collections/{collection_id}", s.writers(s.compatUpdateCollection))
	mux.HandleFunc("DELETE /help_center/collections/{collection_id}", s.writers(s.compatDeleteCollection))

	mux.HandleFunc("GET /help_center/help_centers", s.Auth.Require(s.compatListHelpCenters))
	mux.HandleFunc("GET /help_center/help_centers/{help_center_id}", s.Auth.Require(s.compatRetrieveHelpCenter))

	// Public widget search (unauthenticated, published articles only).
	mux.HandleFunc("GET /widget/help/search", httpapi.Handle(s.widgetSearch))

	// Greetwell's own Help Center app API.
	mux.HandleFunc("GET "+auth.Path+"/help/center", s.Auth.Require(s.appGetCenter))
	mux.HandleFunc("PUT "+auth.Path+"/help/center", s.writers(s.appUpdateCenter))

	mux.HandleFunc("GET "+auth.Path+"/help/collections", s.Auth.Require(s.appListCollections))
	mux.HandleFunc("POST "+auth.Path+"/help/collections", s.writers(s.appCreateCollection))
	mux.HandleFunc("PUT "+auth.Path+"/help/collections/order", s.writers(s.appOrderCollections))
	mux.HandleFunc("PUT "+auth.Path+"/help/collections/{id}", s.writers(s.appUpdateCollection))
	mux.HandleFunc("DELETE "+auth.Path+"/help/collections/{id}", s.writers(s.appDeleteCollection))

	mux.HandleFunc("GET "+auth.Path+"/help/articles", s.Auth.Require(s.appListArticles))
	mux.HandleFunc("POST "+auth.Path+"/help/articles", s.writers(s.appCreateArticle))
	mux.HandleFunc("PUT "+auth.Path+"/help/articles/order", s.writers(s.appOrderArticles))
	mux.HandleFunc("GET "+auth.Path+"/help/articles/{id}", s.Auth.Require(s.appGetArticle))
	mux.HandleFunc("PUT "+auth.Path+"/help/articles/{id}", s.writers(s.appUpdateArticle))
	mux.HandleFunc("DELETE "+auth.Path+"/help/articles/{id}", s.writers(s.appDeleteArticle))

	// Public SEO Help Center site (mounted with mux.Handle, separate from JSON API contract).
	mux.Handle("/help", http.RedirectHandler("/help/", http.StatusMovedPermanently))
	mux.Handle("/help/", s.publicHandler())
}

func (s *Service) writers(h func(http.ResponseWriter, *http.Request, auth.User) error) http.HandlerFunc {
	return s.Auth.Require(func(w http.ResponseWriter, r *http.Request, u auth.User) error {
		if err := u.Access.Need(access.WriteHelpCenter); err != nil {
			return err
		}
		return h(w, r, u)
	})
}

func canWrite(u auth.User) bool {
	return u.Access.Need(access.WriteHelpCenter) == nil
}

func (s *Service) origin(r *http.Request) string {
	if s.Origin != nil {
		return strings.TrimRight(s.Origin(r), "/")
	}
	if r != nil && r.Host != "" {
		return "http://" + r.Host
	}
	return ""
}

func (s *Service) publicURL(r *http.Request, p string) string {
	return s.origin(r) + (&url.URL{Path: p}).EscapedPath()
}

var (
	errHelpCenter = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such help center."}
	errCollection = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such collection."}
	errArticle    = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such article."}
)

type helpCenterRow struct {
	ID              int64
	Identifier      string
	DisplayName     string
	WebsiteTurnedOn bool
	DefaultLocale   string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type collectionRow struct {
	ID             int64
	HelpCenterID   int64
	ParentID       *int64
	Name           string
	Description    string
	Slug           string
	Position       int
	PublishedCount int
	ArticleCount   int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type articleRow struct {
	ID             int64
	HelpCenterID   int64
	CollectionID   *int64
	CollectionName *string
	AuthorID       int64
	AuthorName     string
	Title          string
	Slug           string
	Description    string
	BodyHTML       string
	BodyText       string
	State          string
	Position       int
	PublishedAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (s *Service) loadHelpCenter(ctx context.Context, id int64) (helpCenterRow, error) {
	var hc helpCenterRow
	err := s.DB.QueryRow(ctx, `SELECT id, identifier, display_name, website_turned_on, default_locale, created_at, updated_at
		FROM help_centers WHERE id = $1`, id).Scan(
		&hc.ID, &hc.Identifier, &hc.DisplayName, &hc.WebsiteTurnedOn, &hc.DefaultLocale, &hc.CreatedAt, &hc.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return hc, errHelpCenter
	}
	return hc, err
}

func (s *Service) listAllCollectionRows(ctx context.Context) ([]collectionRow, error) {
	rows, err := s.DB.Query(ctx, `SELECT c.id, c.help_center_id, c.parent_id, c.name, c.description, c.slug, c.position,
			(SELECT count(*) FROM help_articles a WHERE a.collection_id = c.id AND a.state = 'published')::int,
			(SELECT count(*) FROM help_articles a WHERE a.collection_id = c.id)::int,
			c.created_at, c.updated_at
		FROM help_collections c
		ORDER BY c.position, c.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (collectionRow, error) {
		var c collectionRow
		err := row.Scan(&c.ID, &c.HelpCenterID, &c.ParentID, &c.Name, &c.Description, &c.Slug, &c.Position,
			&c.PublishedCount, &c.ArticleCount, &c.CreatedAt, &c.UpdatedAt)
		return c, err
	})
}

func (s *Service) loadCollectionRow(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int64) (collectionRow, error) {
	var c collectionRow
	err := q.QueryRow(ctx, `SELECT c.id, c.help_center_id, c.parent_id, c.name, c.description, c.slug, c.position,
			(SELECT count(*) FROM help_articles a WHERE a.collection_id = c.id AND a.state = 'published')::int,
			(SELECT count(*) FROM help_articles a WHERE a.collection_id = c.id)::int,
			c.created_at, c.updated_at
		FROM help_collections c WHERE c.id = $1`, id).Scan(
		&c.ID, &c.HelpCenterID, &c.ParentID, &c.Name, &c.Description, &c.Slug, &c.Position,
		&c.PublishedCount, &c.ArticleCount, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errCollection
	}
	return c, err
}

func (s *Service) loadArticleRow(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int64, includeDrafts bool) (articleRow, error) {
	var a articleRow
	filter := ""
	if !includeDrafts {
		filter = " AND a.state = 'published'"
	}
	err := q.QueryRow(ctx, `SELECT a.id, a.help_center_id, a.collection_id, c.name, a.author_id, u.name,
			a.title, a.slug, a.description, a.body_html, a.body_text, a.state, a.position,
			a.published_at, a.created_at, a.updated_at
		FROM help_articles a
		LEFT JOIN help_collections c ON c.id = a.collection_id
		JOIN users u ON u.number = a.author_id
		WHERE a.id = $1`+filter, id).Scan(
		&a.ID, &a.HelpCenterID, &a.CollectionID, &a.CollectionName, &a.AuthorID, &a.AuthorName,
		&a.Title, &a.Slug, &a.Description, &a.BodyHTML, &a.BodyText, &a.State, &a.Position,
		&a.PublishedAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errArticle
	}
	return a, err
}

// lockArticle keeps others from changing an article until tx ends, so that what is
// left out of a change isn't written back from an older version.
func lockArticle(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, "SELECT FROM help_articles WHERE id = $1 FOR UPDATE", id)
	return err
}

func (s *Service) collectionAncestors(ctx context.Context, collectionID *int64) ([]int64, error) {
	if collectionID == nil {
		return []int64{}, nil
	}
	rows, err := s.DB.Query(ctx, `WITH RECURSIVE chain(id, parent_id, depth) AS (
			SELECT id, parent_id, 0 FROM help_collections WHERE id = $1
			UNION ALL
			SELECT c.id, c.parent_id, chain.depth + 1
			FROM help_collections c JOIN chain ON c.id = chain.parent_id
			WHERE chain.depth < 32
		)
		SELECT id FROM chain ORDER BY depth DESC`, *collectionID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []int64{}, nil
	}
	return ids, nil
}

// checkCollectionParent verifies parentID exists in helpCenterID and does not form a cycle with selfID.
func checkCollectionParent(ctx context.Context, tx pgx.Tx, helpCenterID int64, selfID int64, parentID *int64) error {
	if parentID == nil {
		return nil
	}
	if selfID != 0 && *parentID == selfID {
		return httpapi.Invalid(map[string]string{"parent_id": "A collection can't be inside itself."})
	}
	var cur *int64
	// Two changes at once could each be fine and form a loop together.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('help_collections'))"); err != nil {
		return err
	}
	id := *parentID
	seen := map[int64]bool{selfID: selfID != 0}
	for depth := 0; depth < 32; depth++ {
		if seen[id] {
			return httpapi.Invalid(map[string]string{"parent_id": "Collections can't form a loop."})
		}
		seen[id] = true
		var hc int64
		err := tx.QueryRow(ctx, "SELECT help_center_id, parent_id FROM help_collections WHERE id = $1", id).Scan(&hc, &cur)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && hc != helpCenterID) {
			return httpapi.Invalid(map[string]string{"parent_id": "There is no such collection."})
		}
		if err != nil {
			return err
		}
		if cur == nil {
			return nil
		}
		id = *cur
	}
	return httpapi.Invalid(map[string]string{"parent_id": "Collections are nested too deeply."})
}

func checkCollectionExists(ctx context.Context, tx pgx.Tx, helpCenterID int64, collectionID *int64, field string) error {
	if collectionID == nil {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM help_collections WHERE id = $1 AND help_center_id = $2)", *collectionID, helpCenterID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return httpapi.Invalid(map[string]string{field: "There is no such collection."})
	}
	return nil
}

// cleanLine trims whitespace and collapses newlines into single spaces.
func cleanLine(s string) string {
	s = stripBidi(s)
	return strings.Join(strings.Fields(s), " ")
}

// stripBidi removes Unicode bidi override/isolate controls and NUL bytes.
func stripBidi(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0 || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F {
			return -1
		}
		return r
	}, s)
}

var slugHyphens = regexp.MustCompile(`-+`)

// makeSlug turns a title or collection name into a URL-safe slug (supports Latin and non-Latin Unicode letters).
func makeSlug(title, fallback string) string {
	var b strings.Builder
	prevHyphen := true
	for _, r := range strings.ToLower(strings.TrimSpace(stripBidi(title))) {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevHyphen = false
		} else if !prevHyphen {
			b.WriteByte('-')
			prevHyphen = true
		}
	}
	out := strings.Trim(slugHyphens.ReplaceAllString(b.String(), "-"), "-")
	if out == "" {
		return fallback
	}
	// Truncate cleanly on rune boundaries.
	if utf8.RuneCountInString(out) > longestSlug-12 {
		runes := []rune(out)
		out = strings.TrimRight(string(runes[:longestSlug-12]), "-")
		if out == "" {
			return fallback
		}
	}
	return out
}

func uniqueSlug(ctx context.Context, tx pgx.Tx, table string, helpCenterID, excludeID int64, base string) (string, error) {
	var checkSQL string
	switch table {
	case "help_articles":
		checkSQL = "SELECT EXISTS (SELECT FROM help_articles WHERE help_center_id = $1 AND slug = $2 AND id <> $3)"
	case "help_collections":
		checkSQL = "SELECT EXISTS (SELECT FROM help_collections WHERE help_center_id = $1 AND slug = $2 AND id <> $3)"
	default:
		return "", fmt.Errorf("unknown table %q", table)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('help_slug:' || $1), $2::int)", table, helpCenterID); err != nil {
		return "", err
	}
	candidate := base
	for n := 2; n < 10_000; n++ {
		var exists bool
		err := tx.QueryRow(ctx, checkSQL, helpCenterID, candidate, excludeID).Scan(&exists)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano()), nil
}

func sanitizeBody(raw string) (bodyHTML, bodyText string) {
	cleaned := richtext.Clean(stripBidi(raw))
	return cleaned, richtext.Text(cleaned)
}

func hasNonEmptyJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) && !bytes.Equal(trimmed, []byte("{}"))
}

// flexID accepts either a JSON integer (123) or a JSON string ("123") or null.
type flexID struct {
	Sent  bool
	Value *int64
}

func (f *flexID) UnmarshalJSON(data []byte) error {
	f.Sent = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte(`""`)) {
		f.Value = nil
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			f.Value = nil
			return nil
		}
		id, ok := httpapi.ParseID(s)
		if !ok {
			return errors.New("invalid id")
		}
		f.Value = &id
		return nil
	}
	var id int64
	if err := json.Unmarshal(trimmed, &id); err != nil {
		return err
	}
	if id <= 0 {
		return errors.New("invalid id")
	}
	f.Value = &id
	return nil
}

func tsQuery(words []string, sep string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = "'" + w + "':*"
	}
	return strings.Join(parts, sep)
}

func searchWords(ctx context.Context, db *pgxpool.Pool, phrase string) ([]string, error) {
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(phrase) > search.Longest {
		return nil, httpapi.Invalid(map[string]string{"q": fmt.Sprintf("It can have at most %d characters.", search.Longest)})
	}
	var words []string
	err := db.QueryRow(ctx, "SELECT words_of($1)", strings.ReplaceAll(phrase, "\x00", " ")).Scan(&words)
	if err != nil {
		return nil, err
	}
	if len(words) > search.MostWords {
		words = words[:search.MostWords]
	}
	return words, nil
}

// buildSnippet returns a concise plain-text excerpt of text centered around the first matching word.
func buildSnippet(text string, words []string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= 180 {
		return text
	}
	lower := strings.ToLower(text)
	// Small letters can take another number of bytes, but not another number of characters.
	startRune := 0
	for _, w := range words {
		if idx := strings.Index(lower, w); idx >= 0 {
			startRune = utf8.RuneCountInString(lower[:idx])
			break
		}
	}
	from := max(0, startRune-40)
	to := min(len(runes), from+180)
	prefix := ""
	if from > 0 {
		prefix = "…"
	}
	suffix := ""
	if to < len(runes) {
		suffix = "…"
	}
	return prefix + strings.TrimSpace(string(runes[from:to])) + suffix
}

func parsePathID(r *http.Request, name string) (int64, bool) {
	return httpapi.ParseID(r.PathValue(name))
}

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
