package articles

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/richtext"
)

const publicCSS = `
:root {
  color-scheme: light dark;
  --bg: light-dark(#ffffff, #121212);
  --ink: light-dark(#111111, #f2f2f2);
  --muted: light-dark(#5a5a5a, #aaaaaa);
  --rule: light-dark(#111111, #f2f2f2);
  --hair: light-dark(#dddddd, #393939);
  --tag: light-dark(#f4f4f4, #222222);
  --accent: light-dark(#d7141a, #ff5257);
  --focus: light-dark(#2563eb, #7aa7ff);
}
* { box-sizing: border-box; }
body {
  margin: 0;
  font-family: system-ui, -apple-system, sans-serif;
  line-height: 1.6;
  background: var(--bg);
  color: var(--ink);
  overflow-wrap: break-word;
}
a { color: var(--accent); text-underline-offset: 2px; }
a:focus-visible, button:focus-visible, input:focus-visible {
  outline: 3px solid var(--focus);
  outline-offset: 2px;
}
.skip {
  position: absolute;
  left: -9999px;
  top: 0;
  background: var(--bg);
  color: var(--accent);
  padding: 0.75rem 1rem;
  font-weight: 700;
}
.skip:focus { left: 0; z-index: 20; }
header {
  border-bottom: 4px solid var(--rule);
  background: #000000;
  color: #ffffff;
  padding: 1rem 1.25rem;
}
.wrap {
  max-width: 56rem;
  margin: 0 auto;
  padding: 0 1.25rem;
}
header .wrap {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0;
}
.brand {
  color: #ffffff;
  text-decoration: none;
  font-weight: 700;
  font-size: 1.25rem;
  letter-spacing: 0.04em;
  min-height: 2.75rem;
  display: inline-flex;
  align-items: center;
}
main { padding: 2rem 0 4rem; }
h1, h2, h3 { line-height: 1.25; margin-top: 0; }
h1 { font-size: 2rem; margin-bottom: 0.75rem; }
.lead { color: var(--muted); margin-top: 0; margin-bottom: 1.5rem; }
.search {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  margin: 1.25rem 0 2rem;
}
.search label { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.search input {
  flex: 1 1 14rem;
  min-height: 2.75rem;
  padding: 0.5rem 0.75rem;
  font: inherit;
  border: 2px solid var(--rule);
  background: var(--bg);
  color: var(--ink);
}
.search button {
  min-height: 2.75rem;
  padding: 0.5rem 1.25rem;
  font: inherit;
  font-weight: 700;
  border: 2px solid var(--accent);
  background: var(--accent);
  color: light-dark(#ffffff, #121212);
  cursor: pointer;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(16rem, 1fr));
  gap: 1rem;
  list-style: none;
  padding: 0;
  margin: 0 0 2rem;
}
.card {
  border: 2px solid var(--hair);
  padding: 1rem;
  background: var(--bg);
}
.card a {
  display: inline-block;
  font-weight: 700;
  font-size: 1.1rem;
  min-height: 1.75rem;
  text-decoration: none;
}
.card a:hover { text-decoration: underline; }
.meta { color: var(--muted); font-size: 0.9rem; margin: 0.35rem 0 0; }
.list {
  list-style: none;
  padding: 0;
  margin: 0;
  border-top: 1px solid var(--hair);
}
.list li {
  border-bottom: 1px solid var(--hair);
  padding: 0.85rem 0;
}
.list a {
  display: inline-block;
  font-weight: 700;
  min-height: 1.75rem;
}
.crumb {
  font-size: 0.95rem;
  color: var(--muted);
  margin-bottom: 1rem;
}
.crumb a { color: var(--accent); }
article.body {
  border-top: 2px solid var(--hair);
  padding-top: 1.25rem;
}
article.body pre {
  background: var(--tag);
  padding: 0.85rem 1rem;
  overflow-x: auto;
  border: 1px solid var(--hair);
}
article.body code {
  background: var(--tag);
  padding: 0.1rem 0.3rem;
}
article.body pre code { background: transparent; padding: 0; }
article.body blockquote {
  border-inline-start: 4px solid var(--rule);
  margin-inline-start: 0;
  padding-inline-start: 1rem;
  color: var(--muted);
}
footer {
  border-top: 1px solid var(--hair);
  padding: 1.5rem 0;
  color: var(--muted);
  font-size: 0.9rem;
}
`

var publicTmpl = template.Must(template.New("help").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.PageTitle}}</title>
  {{- if .MetaDescription}}
  <meta name="description" content="{{.MetaDescription}}">
  {{- end}}
  {{- if .Canonical}}
  <link rel="canonical" href="{{.Canonical}}">
  {{- end}}
  <link rel="stylesheet" href="/help/style.css">
</head>
<body>
  <a class="skip" href="#main">Skip to content</a>
  <header>
    <div class="wrap">
      <a class="brand" href="/help/">{{.SiteName}}</a>
    </div>
  </header>
  <main id="main" tabindex="-1">
    <div class="wrap">
      {{- if eq .Kind "home"}}
      <h1>{{.SiteName}}</h1>
      <form class="search" role="search" method="get" action="/help/">
        <label for="help-q">Search articles</label>
        <input id="help-q" type="search" name="q" value="{{.Query}}" placeholder="Search articles…" maxlength="200">
        <button type="submit">Search</button>
      </form>
      {{- if .Query}}
        <h2>Search results for “{{.Query}}”</h2>
        {{- if .Articles}}
        <ul class="list">
          {{- range .Articles}}
          <li>
            <a href="/help/articles/{{.Slug}}">{{.Title}}</a>
            {{- if .Description}}<p class="meta">{{.Description}}</p>{{else if .Snippet}}<p class="meta">{{.Snippet}}</p>{{end}}
          </li>
          {{- end}}
        </ul>
        {{- else}}
        <p class="lead">No published articles match your search.</p>
        {{- end}}
      {{- else}}
        {{- if .Collections}}
        <h2>Collections</h2>
        <ul class="grid">
          {{- range .Collections}}
          <li class="card">
            <a href="/help/collections/{{.Slug}}">{{.Name}}</a>
            {{- if .Description}}<p class="meta">{{.Description}}</p>{{end}}
            <p class="meta">{{.PublishedCount}} {{if eq .PublishedCount 1}}article{{else}}articles{{end}}</p>
          </li>
          {{- end}}
        </ul>
        {{- end}}
        {{- if .Articles}}
        <h2>Articles</h2>
        <ul class="list">
          {{- range .Articles}}
          <li>
            <a href="/help/articles/{{.Slug}}">{{.Title}}</a>
            {{- if .Description}}<p class="meta">{{.Description}}</p>{{end}}
          </li>
          {{- end}}
        </ul>
        {{- end}}
        {{- if and (not .Collections) (not .Articles)}}
        <p class="lead">No articles have been published yet.</p>
        {{- end}}
      {{- end}}
      {{- else if eq .Kind "collection"}}
      <nav class="crumb" aria-label="Breadcrumb"><a href="/help/">{{.SiteName}}</a> / <span>{{.Collection.Name}}</span></nav>
      <h1>{{.Collection.Name}}</h1>
      {{- if .Collection.Description}}<p class="lead">{{.Collection.Description}}</p>{{end}}
      {{- if .Collections}}
      <h2>Sections</h2>
      <ul class="grid">
        {{- range .Collections}}
        <li class="card">
          <a href="/help/collections/{{.Slug}}">{{.Name}}</a>
          {{- if .Description}}<p class="meta">{{.Description}}</p>{{end}}
        </li>
        {{- end}}
      </ul>
      {{- end}}
      {{- if .Articles}}
      <ul class="list">
        {{- range .Articles}}
        <li>
          <a href="/help/articles/{{.Slug}}">{{.Title}}</a>
          {{- if .Description}}<p class="meta">{{.Description}}</p>{{end}}
        </li>
        {{- end}}
      </ul>
      {{- else}}
      <p class="lead">No published articles in this collection yet.</p>
      {{- end}}
      {{- else if eq .Kind "article"}}
      <nav class="crumb" aria-label="Breadcrumb">
        <a href="/help/">{{.SiteName}}</a>
        {{- if .Collection}} / <a href="/help/collections/{{.Collection.Slug}}">{{.Collection.Name}}</a>{{end}}
      </nav>
      <h1>{{.Article.Title}}</h1>
      {{- if .Article.Description}}<p class="lead">{{.Article.Description}}</p>{{end}}
      <article class="body">{{.BodyHTML}}</article>
      {{- else if eq .Kind "error"}}
      <h1>Something went wrong</h1>
      <p class="lead">Please try again in a moment.</p>
      {{- else}}
      <h1>Page not found</h1>
      <p class="lead">This help center page does not exist or is not published.</p>
      <p><a href="/help/">Back to {{.SiteName}}</a></p>
      {{- end}}
    </div>
  </main>
  <footer>
    <div class="wrap"><a href="/help/">{{.SiteName}}</a></div>
  </footer>
</body>
</html>
`))

type publicArticleItem struct {
	Title       string
	Slug        string
	Description string
	Snippet     string
}

type publicPageData struct {
	Kind            string
	SiteName        string
	PageTitle       string
	MetaDescription string
	Canonical       string
	Query           string
	Collection      *collectionRow
	Collections     []collectionRow
	Article         *articleRow
	BodyHTML        template.HTML
	Articles        []publicArticleItem
}

func (s *Service) publicHandler() http.Handler {
	sub := http.NewServeMux()
	sub.HandleFunc("GET /help/style.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte(publicCSS))
	})
	sub.HandleFunc("GET /help/sitemap.xml", s.publicSitemap)
	sub.HandleFunc("GET /help/{$}", s.publicHome)
	sub.HandleFunc("GET /help/collections/{slug}", s.publicCollection)
	sub.HandleFunc("GET /help/articles/{slug}", s.publicArticle)
	sub.HandleFunc("/", s.publicNotFound)
	return sub
}

func (s *Service) renderPublic(w http.ResponseWriter, status int, data publicPageData) {
	var buf bytes.Buffer
	if err := publicTmpl.Execute(&buf, data); err != nil {
		http.Error(w, "Something went wrong on the server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status == http.StatusOK {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// publicError says that a page can't be shown now. "Not found" would make search engines
// forget it.
func (s *Service) publicError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == nil {
		slog.Error("help center page failed", "path", r.URL.Path, "error", err)
	}
	s.renderPublic(w, http.StatusInternalServerError, publicPageData{Kind: "error", SiteName: "Help Center", PageTitle: "Something went wrong"})
}

func (s *Service) loadOnlineCenter(w http.ResponseWriter, r *http.Request) (helpCenterRow, bool) {
	if s.DB == nil {
		s.renderPublic(w, http.StatusNotFound, publicPageData{Kind: "notfound", SiteName: "Help Center", PageTitle: "Not found · Help Center"})
		return helpCenterRow{}, false
	}
	hc, err := s.loadHelpCenter(r.Context(), defaultHelpCenterID)
	if err != nil && !errors.Is(err, errHelpCenter) {
		s.publicError(w, r, err)
		return helpCenterRow{}, false
	}
	if err != nil || !hc.WebsiteTurnedOn {
		name := "Help Center"
		if err == nil && hc.DisplayName != "" {
			name = hc.DisplayName
		}
		s.renderPublic(w, http.StatusNotFound, publicPageData{Kind: "notfound", SiteName: name, PageTitle: "Not found · " + name})
		return helpCenterRow{}, false
	}
	return hc, true
}

func (s *Service) publicNotFound(w http.ResponseWriter, r *http.Request) {
	name := "Help Center"
	if s.DB != nil {
		if hc, err := s.loadHelpCenter(r.Context(), defaultHelpCenterID); err == nil && hc.DisplayName != "" {
			name = hc.DisplayName
		}
	}
	s.renderPublic(w, http.StatusNotFound, publicPageData{
		Kind:      "notfound",
		SiteName:  name,
		PageTitle: "Not found · " + name,
	})
}

// visibleCollections computes recursive published article counts for all collections in a help center.
// A collection is publicly visible iff it or any descendant collection has at least one published article.
func visibleCollections(all []collectionRow) map[int64]int {
	children := map[int64][]int64{}
	direct := map[int64]int{}
	for _, c := range all {
		direct[c.ID] = c.PublishedCount
		if c.ParentID != nil {
			children[*c.ParentID] = append(children[*c.ParentID], c.ID)
		}
	}
	memo := map[int64]int{}
	var total func(id int64, depth int) int
	total = func(id int64, depth int) int {
		if v, ok := memo[id]; ok {
			return v
		}
		if depth > 32 {
			return 0
		}
		sum := direct[id]
		for _, ch := range children[id] {
			sum += total(ch, depth+1)
		}
		memo[id] = sum
		return sum
	}
	for _, c := range all {
		total(c.ID, 0)
	}
	return memo
}

func (s *Service) publicHome(w http.ResponseWriter, r *http.Request) {
	hc, ok := s.loadOnlineCenter(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	data := publicPageData{
		Kind:            "home",
		SiteName:        hc.DisplayName,
		PageTitle:       hc.DisplayName,
		MetaDescription: hc.DisplayName + " — published guides and answers.",
		Canonical:       s.publicURL(r, "/help/"),
		Query:           query,
	}
	if query != "" {
		words, err := searchWords(r.Context(), s.DB, query)
		var tooLong *httpapi.Error
		if err != nil && !errors.As(err, &tooLong) {
			s.publicError(w, r, err)
			return
		}
		if len(words) > 0 {
			rows, err := s.DB.Query(r.Context(), `SELECT title, slug, description, body_text
				FROM help_articles
				WHERE help_center_id = $1 AND state = 'published'
				  AND search_words @@ $2::text::tsquery
				ORDER BY ts_rank(search_words, $2::text::tsquery) DESC, position, id
				LIMIT 50`, hc.ID, tsQuery(words, " & "))
			if err != nil {
				s.publicError(w, r, err)
				return
			}
			data.Articles, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (publicArticleItem, error) {
				var it publicArticleItem
				var bodyText string
				err := row.Scan(&it.Title, &it.Slug, &it.Description, &bodyText)
				it.Snippet = buildSnippet(bodyText, words)
				return it, err
			})
			if err != nil {
				s.publicError(w, r, err)
				return
			}
		}
		data.PageTitle = "Search · " + hc.DisplayName
		s.renderPublic(w, http.StatusOK, data)
		return
	}

	colls, err := s.listAllCollectionRows(r.Context())
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	totals := visibleCollections(colls)
	for _, c := range colls {
		if c.HelpCenterID == hc.ID && c.ParentID == nil && totals[c.ID] > 0 {
			c.PublishedCount = totals[c.ID]
			data.Collections = append(data.Collections, c)
		}
	}
	data.Articles, err = s.publishedIn(r.Context(), hc.ID, nil)
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	s.renderPublic(w, http.StatusOK, data)
}

// publishedIn are the published articles of a collection, or those without one.
func (s *Service) publishedIn(ctx context.Context, center int64, collection *int64) ([]publicArticleItem, error) {
	rows, err := s.DB.Query(ctx, `SELECT title, slug, description
		FROM help_articles
		WHERE help_center_id = $1 AND collection_id IS NOT DISTINCT FROM $2 AND state = 'published'
		ORDER BY position, id`, center, collection)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (publicArticleItem, error) {
		var it publicArticleItem
		err := row.Scan(&it.Title, &it.Slug, &it.Description)
		return it, err
	})
}

func (s *Service) publicCollection(w http.ResponseWriter, r *http.Request) {
	hc, ok := s.loadOnlineCenter(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	var coll collectionRow
	err := s.DB.QueryRow(r.Context(), `SELECT id, help_center_id, parent_id, name, description, slug, position, created_at, updated_at
		FROM help_collections WHERE help_center_id = $1 AND slug = $2`, hc.ID, slug).Scan(
		&coll.ID, &coll.HelpCenterID, &coll.ParentID, &coll.Name, &coll.Description, &coll.Slug, &coll.Position, &coll.CreatedAt, &coll.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		s.publicNotFound(w, r)
		return
	}
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	allColls, err := s.listAllCollectionRows(r.Context())
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	totals := visibleCollections(allColls)
	var subs []collectionRow
	for _, c := range allColls {
		if c.HelpCenterID == hc.ID && c.ParentID != nil && *c.ParentID == coll.ID && totals[c.ID] > 0 {
			c.PublishedCount = totals[c.ID]
			subs = append(subs, c)
		}
	}
	articles, err := s.publishedIn(r.Context(), hc.ID, &coll.ID)
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	// Never leak empty or draft-only collections to public visitors.
	if len(articles) == 0 && len(subs) == 0 {
		s.publicNotFound(w, r)
		return
	}
	s.renderPublic(w, http.StatusOK, publicPageData{
		Kind:            "collection",
		SiteName:        hc.DisplayName,
		PageTitle:       coll.Name + " · " + hc.DisplayName,
		MetaDescription: coll.Description,
		Canonical:       s.publicURL(r, "/help/collections/"+coll.Slug),
		Collection:      &coll,
		Collections:     subs,
		Articles:        articles,
	})
}

func (s *Service) publicArticle(w http.ResponseWriter, r *http.Request) {
	hc, ok := s.loadOnlineCenter(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	var a articleRow
	err := s.DB.QueryRow(r.Context(), `SELECT id, help_center_id, collection_id, author_id, title, slug, description, body_html, body_text, state, position, published_at, created_at, updated_at
		FROM help_articles
		WHERE help_center_id = $1 AND slug = $2 AND state = 'published'`, hc.ID, slug).Scan(
		&a.ID, &a.HelpCenterID, &a.CollectionID, &a.AuthorID, &a.Title, &a.Slug, &a.Description,
		&a.BodyHTML, &a.BodyText, &a.State, &a.Position, &a.PublishedAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		s.publicNotFound(w, r)
		return
	}
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	var coll *collectionRow
	if a.CollectionID != nil {
		if c, err := s.loadCollectionRow(r.Context(), s.DB, *a.CollectionID); err == nil {
			coll = &c
		}
	}
	// Defense-in-depth: re-sanitize through richtext.Clean before trusting as template.HTML.
	safeHTML := richtext.Clean(a.BodyHTML)
	metaDesc := a.Description
	if metaDesc == "" {
		metaDesc = buildSnippet(a.BodyText, nil)
	}
	s.renderPublic(w, http.StatusOK, publicPageData{
		Kind:            "article",
		SiteName:        hc.DisplayName,
		PageTitle:       a.Title + " · " + hc.DisplayName,
		MetaDescription: metaDesc,
		Canonical:       s.publicURL(r, "/help/articles/"+a.Slug),
		Collection:      coll,
		Article:         &a,
		BodyHTML:        template.HTML(safeHTML),
	})
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (s *Service) publicSitemap(w http.ResponseWriter, r *http.Request) {
	hc, ok := s.loadOnlineCenter(w, r)
	if !ok {
		return
	}
	set := sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs: []sitemapURL{
			{Loc: s.publicURL(r, "/help/"), LastMod: hc.UpdatedAt.UTC().Format(time.RFC3339)},
		},
	}
	colls, err := s.listAllCollectionRows(r.Context())
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	totals := visibleCollections(colls)
	for _, c := range colls {
		if c.HelpCenterID == hc.ID && totals[c.ID] > 0 {
			set.URLs = append(set.URLs, sitemapURL{
				Loc:     s.publicURL(r, "/help/collections/"+c.Slug),
				LastMod: c.UpdatedAt.UTC().Format(time.RFC3339),
			})
		}
	}
	rows, err := s.DB.Query(r.Context(), `SELECT slug, updated_at
		FROM help_articles
		WHERE help_center_id = $1 AND state = 'published'
		ORDER BY position, id`, hc.ID)
	if err != nil {
		s.publicError(w, r, err)
		return
	}
	var slug string
	var updated time.Time
	if _, err := pgx.ForEachRow(rows, []any{&slug, &updated}, func() error {
		set.URLs = append(set.URLs, sitemapURL{
			Loc:     s.publicURL(r, "/help/articles/"+slug),
			LastMod: updated.UTC().Format(time.RFC3339),
		})
		return nil
	}); err != nil {
		s.publicError(w, r, err)
		return
	}
	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		http.Error(w, "Something went wrong on the server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}
