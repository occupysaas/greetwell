package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	helpCenterPath      = "/api/greetwell/1/help/center"
	helpCollectionsPath = "/api/greetwell/1/help/collections"
	helpArticlesPath    = "/api/greetwell/1/help/articles"
	widgetHelpSearch    = "/widget/help/search"
)

func (c *client) wantRaw(status int, method, path string) (string, http.Header) {
	t := c.site.t
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, c.site.url+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range c.header {
		req.Header[name] = values
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, data, status)
	}
	return string(data), res.Header
}

func TestHelpCenterPermissions(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei, anon := s.signIn("ada@example.com"), s.signIn("mei@example.com"), s.anonymous()

	// Unauthenticated requests to API endpoints fail with 401.
	anon.want(401, "GET", "/articles", "")
	anon.want(401, "GET", "/help_center/collections", "")
	anon.want(401, "GET", "/help_center/help_centers", "")
	anon.want(401, "GET", helpCenterPath, "")
	anon.want(401, "GET", helpArticlesPath, "")

	// Default Member role (Mei) does NOT have write_help_center (decision 72).
	mei.want(403, "POST", helpCollectionsPath, `{"name":"Billing"}`)
	mei.want(403, "POST", helpArticlesPath, `{"title":"Secret","state":"published"}`)
	mei.want(403, "PUT", helpCenterPath, `{"displayName":"Hacked","websiteTurnedOn":false}`)
	mei.want(403, "POST", "/help_center/collections", `{"name":"Billing"}`)
	mei.want(403, "POST", "/articles", `{"title":"Secret","author_id":2,"state":"published"}`)

	// Admin (Ada) creates a collection, a draft article, and a published article.
	coll := ada.want(201, "POST", helpCollectionsPath, `{"name":"Getting Started","description":"First steps"}`)
	collID := coll.at("id").(string)
	draft := ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Internal Draft Roadmap","description":"Unpublished secret","bodyHtml":"<p>Classified launch date</p>","state":"draft","collectionId":%q}`, collID))
	draftID := draft.at("id").(string)
	draftSlug := draft.at("slug").(string)
	pub := ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Reset Password","description":"How to reset","bodyHtml":"<p>Click reset on the sign-in screen.</p>","state":"published","collectionId":%q}`, collID))
	pubID := pub.at("id").(string)

	// Mei (without write_help_center) can read published articles, NEVER drafts (404), and NEVER mutate.
	mei.want(200, "GET", helpArticlesPath+"/"+pubID, "")
	mei.want(404, "GET", helpArticlesPath+"/"+draftID, "")
	mei.want(200, "GET", "/articles/"+pubID, "")
	mei.want(404, "GET", "/articles/"+draftID, "")
	mei.want(403, "PUT", helpArticlesPath+"/"+pubID, `{"title":"Tampered","state":"published"}`)
	mei.want(403, "DELETE", helpArticlesPath+"/"+pubID, "")
	mei.want(403, "PUT", "/articles/"+pubID, `{"title":"Tampered"}`)
	mei.want(403, "DELETE", "/articles/"+pubID, "")
	mei.want(403, "PUT", helpCollectionsPath+"/"+collID, `{"name":"Tampered"}`)
	mei.want(403, "DELETE", helpCollectionsPath+"/"+collID, "")
	mei.want(403, "PUT", "/help_center/collections/"+collID, `{"name":"Tampered"}`)
	mei.want(403, "DELETE", "/help_center/collections/"+collID, "")
	mei.want(403, "PUT", helpCollectionsPath+"/order", fmt.Sprintf(`{"ids":[%q]}`, collID))
	mei.want(403, "PUT", helpArticlesPath+"/order", fmt.Sprintf(`{"ids":[%q]}`, pubID))

	// Lists and search for Mei omit drafts completely.
	equal(t, "mei app list count", len(mei.want(200, "GET", helpArticlesPath, "").at("articles").([]any)), 1)
	equal(t, "mei app draft filter", len(mei.want(200, "GET", helpArticlesPath+"?state=draft", "").at("articles").([]any)), 0)
	equal(t, "mei compat list count", mei.want(200, "GET", "/articles", "").at("total_count"), float64(1))
	equal(t, "mei compat search draft", mei.want(200, "GET", "/articles/search?phrase=Classified&state=draft", "").at("total_count"), float64(0))
	equal(t, "mei compat search all", mei.want(200, "GET", "/articles/search?phrase=Classified", "").at("total_count"), float64(0))

	// Collection counts for Mei do not reveal draft count.
	meiColls := mei.want(200, "GET", helpCollectionsPath, "")
	equal(t, "mei collection articleCount hides draft", meiColls.at("collections", 0, "articleCount"), float64(1))
	adaColls := ada.want(200, "GET", helpCollectionsPath, "")
	equal(t, "ada collection articleCount includes draft", adaColls.at("collections", 0, "articleCount"), float64(2))

	// Unauthenticated public site and widget search NEVER leak drafts.
	anon.wantRaw(404, "GET", "/help/articles/"+draftSlug)
	homeHTML, _ := anon.wantRaw(200, "GET", "/help/")
	if strings.Contains(homeHTML, "Internal Draft Roadmap") || strings.Contains(homeHTML, "Classified") {
		t.Fatalf("draft leaked on /help/: %s", homeHTML)
	}
	sitemapXML, _ := anon.wantRaw(200, "GET", "/help/sitemap.xml")
	if strings.Contains(sitemapXML, draftSlug) {
		t.Fatalf("draft slug leaked in /help/sitemap.xml: %s", sitemapXML)
	}
	widgetRes := anon.want(200, "GET", widgetHelpSearch+"?q=Classified", "")
	equal(t, "widget search omits draft", len(widgetRes.at("articles").([]any)), 0)

	// Granting write_help_center to Mei's role unlocks writing, drafts, and publishing (independent of conversations).
	s.role(ada, "none", "write_help_center")
	mei.want(200, "GET", helpArticlesPath+"/"+draftID, "")
	published := mei.want(200, "PUT", helpArticlesPath+"/"+draftID, fmt.Sprintf(`{"title":"Public Roadmap","description":"Now public","bodyHtml":"<p>Published launch guide.</p>","state":"published","collectionId":%q}`, collID))
	equal(t, "mei published state", published.at("state"), "published")
	anon.wantRaw(200, "GET", "/help/articles/"+draftSlug)
}

func TestHelpCenterXSSAndPublicSEO(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, anon := s.signIn("ada@example.com"), s.anonymous()

	coll := ada.want(201, "POST", helpCollectionsPath, `{"name":"Security Guide","description":"Keeping accounts safe"}`)
	collID := coll.at("id").(string)
	collSlug := coll.at("slug").(string)

	// Submit dangerous XSS payloads through both app API and compatible API.
	xssBody := `<h2>Overview</h2><script>alert('xss')</script><img src="x" onerror="alert(1)"><svg onload="alert(2)"></svg><p><a href="javascript:alert(3)">bad link</a> <a href="https://example.com/safe">safe link</a></p><p onclick="evil()">Keep this text.</p>`
	created := ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Two-Factor Setup","description":"Enable 2FA safely","bodyHtml":%q,"state":"published","collectionId":%q}`, xssBody, collID))
	artSlug := created.at("slug").(string)
	sanitized := created.at("bodyHtml").(string)
	for _, bad := range []string{"<script", "onerror", "onload", "javascript:", "onclick", "<svg"} {
		if strings.Contains(strings.ToLower(sanitized), bad) {
			t.Fatalf("sanitized body still contains %q: %s", bad, sanitized)
		}
	}
	if !strings.Contains(sanitized, "https://example.com/safe") || !strings.Contains(sanitized, "Keep this text.") {
		t.Fatalf("sanitized body lost safe content: %s", sanitized)
	}

	// Verify /help/ public HTML SEO metadata, CSP, and clean rendering.
	artHTML, hdr := anon.wantRaw(200, "GET", "/help/articles/"+artSlug)
	for _, bad := range []string{"<script", "onerror", "onload", "javascript:", "onclick"} {
		if strings.Contains(strings.ToLower(artHTML), bad) {
			t.Fatalf("public article HTML contains %q: %s", bad, artHTML)
		}
	}
	for _, want := range []string{
		"<title>Two-Factor Setup · Help Center</title>",
		`<meta name="description" content="Enable 2FA safely">`,
		`<link rel="canonical" href="`,
		`/help/articles/` + artSlug,
		"Keep this text.",
		"Security Guide",
	} {
		if !strings.Contains(artHTML, want) {
			t.Errorf("public article HTML missing %q", want)
		}
	}
	if !strings.Contains(hdr.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("missing strict CSP header: %q", hdr.Get("Content-Security-Policy"))
	}

	// Verify /help/style.css, collection page, home search, and sitemap.xml.
	css, cssHdr := anon.wantRaw(200, "GET", "/help/style.css")
	if !strings.Contains(cssHdr.Get("Content-Type"), "text/css") || !strings.Contains(css, "color-scheme") {
		t.Errorf("unexpected /help/style.css: %s", cssHdr.Get("Content-Type"))
	}
	collHTML, _ := anon.wantRaw(200, "GET", "/help/collections/"+collSlug)
	if !strings.Contains(collHTML, "Two-Factor Setup") {
		t.Errorf("collection page missing published article")
	}
	searchHTML, _ := anon.wantRaw(200, "GET", "/help/?q=Two-Factor")
	if !strings.Contains(searchHTML, "Two-Factor Setup") {
		t.Errorf("/help/?q= missing matching published article")
	}
	sitemapXML, smHdr := anon.wantRaw(200, "GET", "/help/sitemap.xml")
	if !strings.Contains(smHdr.Get("Content-Type"), "application/xml") || !strings.Contains(sitemapXML, "/help/articles/"+artSlug) || !strings.Contains(sitemapXML, "/help/collections/"+collSlug) {
		t.Errorf("unexpected sitemap: %s", sitemapXML)
	}

	// Widget search returns published match with URL, snippet, and cross-origin headers for embeds.
	wBody, wHdr := anon.wantRaw(200, "GET", widgetHelpSearch+"?q=Two-Factor&limit=5")
	if wHdr.Get("Access-Control-Allow-Origin") != "*" || wHdr.Get("Cross-Origin-Resource-Policy") != "cross-origin" {
		t.Errorf("widget search missing cross-origin headers: ACAO=%q CORP=%q", wHdr.Get("Access-Control-Allow-Origin"), wHdr.Get("Cross-Origin-Resource-Policy"))
	}
	if !strings.Contains(wBody, "Two-Factor Setup") || !strings.Contains(wBody, "Security Guide") {
		t.Errorf("unexpected widget search body: %s", wBody)
	}
	wRes := anon.want(200, "GET", widgetHelpSearch+"?q=Two-Factor&limit=5", "")
	equal(t, "widget match count", len(wRes.at("articles").([]any)), 1)
	equal(t, "widget match title", wRes.at("articles", 0, "title"), "Two-Factor Setup")
	equal(t, "widget match collection", wRes.at("articles", 0, "collectionName"), "Security Guide")

	// Empty and draft-only collections return 404 on /help/collections/{slug}, while a parent whose
	// published article lives inside a child collection remains visible on /help/, collection, and sitemap.
	draftOnlyColl := ada.want(201, "POST", helpCollectionsPath, `{"name":"Internal Only","description":"Draft secrets"}`)
	draftOnlyID := draftOnlyColl.at("id").(string)
	draftOnlySlug := draftOnlyColl.at("slug").(string)
	ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Unpublished Note","state":"draft","collectionId":%q}`, draftOnlyID))
	anon.wantRaw(404, "GET", "/help/collections/"+draftOnlySlug)

	parentColl := ada.want(201, "POST", helpCollectionsPath, `{"name":"Parent Hub","description":"Top section"}`)
	parentID := parentColl.at("id").(string)
	parentSlug := parentColl.at("slug").(string)
	childColl := ada.want(201, "POST", helpCollectionsPath, fmt.Sprintf(`{"name":"Child Section","parentId":%q}`, parentID))
	childID := childColl.at("id").(string)
	childSlug := childColl.at("slug").(string)
	ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Nested Guide","state":"published","collectionId":%q}`, childID))

	homeWithParent, _ := anon.wantRaw(200, "GET", "/help/")
	if !strings.Contains(homeWithParent, "Parent Hub") {
		t.Errorf("/help/ missing parent collection with published child article")
	}
	parentHTML, _ := anon.wantRaw(200, "GET", "/help/collections/"+parentSlug)
	if !strings.Contains(parentHTML, "Child Section") {
		t.Errorf("parent collection page missing child sub-collection")
	}
	sitemapWithParent, _ := anon.wantRaw(200, "GET", "/help/sitemap.xml")
	if !strings.Contains(sitemapWithParent, "/help/collections/"+parentSlug) || !strings.Contains(sitemapWithParent, "/help/collections/"+childSlug) {
		t.Errorf("sitemap missing nested visible collections: %s", sitemapWithParent)
	}
	if strings.Contains(sitemapWithParent, draftOnlySlug) {
		t.Errorf("sitemap leaked draft-only collection: %s", sitemapWithParent)
	}

	// Turning website off hides /help/, /help/sitemap.xml, and empties widget search.
	ada.want(200, "PUT", helpCenterPath, `{"displayName":"Support Docs","websiteTurnedOn":false}`)
	anon.wantRaw(404, "GET", "/help/")
	anon.wantRaw(404, "GET", "/help/collections/"+collSlug)
	anon.wantRaw(404, "GET", "/help/articles/"+artSlug)
	anon.wantRaw(404, "GET", "/help/sitemap.xml")
	equal(t, "widget search empty when offline", len(anon.want(200, "GET", widgetHelpSearch+"?q=Two-Factor", "").at("articles").([]any)), 0)

	// Turning website back on restores public access with updated display name.
	ada.want(200, "PUT", helpCenterPath, `{"displayName":"Support Docs","websiteTurnedOn":true}`)
	reopened, _ := anon.wantRaw(200, "GET", "/help/")
	if !strings.Contains(reopened, "Support Docs") {
		t.Errorf("reopened /help/ missing updated displayName")
	}
}

func TestHelpCenterCompatAPIAndOrdering(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")

	// Help centers list and retrieve.
	hcs := ada.want(200, "GET", "/help_center/help_centers", "")
	equal(t, "help_centers type", hcs.at("type"), "list")
	equal(t, "help_centers count", len(hcs.at("data").([]any)), 1)
	hc1 := ada.want(200, "GET", "/help_center/help_centers/1", "")
	equal(t, "help_center id", hc1.at("id"), "1")
	equal(t, "help_center website_turned_on", hc1.at("website_turned_on"), true)
	ada.want(404, "GET", "/help_center/help_centers/999", "")

	// Collections CRUD, nesting, cycle rejection, and translated_content 400.
	c1 := ada.want(200, "POST", "/help_center/collections", `{"name":"Billing","description":"Invoices and payments"}`)
	c1ID := c1.at("id").(string)
	c2 := ada.want(200, "POST", "/help_center/collections", fmt.Sprintf(`{"name":"Refunds","parent_id":%q}`, c1ID))
	c2ID := c2.at("id").(string)
	equal(t, "child parent_id", c2.at("parent_id"), c1ID)

	// Reject self-parenting and cycle (c1 -> c2 -> c1) and translated_content.
	ada.want(400, "PUT", "/help_center/collections/"+c1ID, fmt.Sprintf(`{"parent_id":%q}`, c1ID))
	ada.want(400, "PUT", "/help_center/collections/"+c1ID, fmt.Sprintf(`{"parent_id":%q}`, c2ID))
	ada.want(400, "POST", "/help_center/collections", `{"name":"Intl","translated_content":{"fr":{"name":"Facturation"}}}`)

	// Reorder collections and verify order persists.
	ada.want(204, "PUT", helpCollectionsPath+"/order", fmt.Sprintf(`{"ids":[%q,%q]}`, c2ID, c1ID))
	listedColls := ada.want(200, "GET", "/help_center/collections", "")
	equal(t, "reordered first collection", listedColls.at("data", 0, "id"), c2ID)
	equal(t, "reordered second collection", listedColls.at("data", 1, "id"), c1ID)

	// Articles CRUD via compatible API.
	a1 := ada.want(200, "POST", "/articles", fmt.Sprintf(`{"title":"Invoice PDF","description":"Download monthly invoices","body":"<p>Open billing settings to download PDFs.</p>","author_id":1,"state":"published","parent_id":%s,"parent_type":"collection"}`, c2ID))
	a1ID := a1.at("id").(string)
	equal(t, "article type", a1.at("type"), "article")
	equal(t, "article parent_ids chain length", len(a1.at("parent_ids").([]any)), 2)

	a2 := ada.want(200, "POST", "/articles", fmt.Sprintf(`{"title":"Refund Policy","description":"30 day guarantee","body":"<p>Request a refund within 30 days.</p>","author_id":1,"state":"published","parent_id":%s,"parent_type":"collection"}`, c2ID))
	a2ID := a2.at("id").(string)

	// Reorder articles and verify app list reflects new order.
	ada.want(204, "PUT", helpArticlesPath+"/order", fmt.Sprintf(`{"ids":[%q,%q]}`, a2ID, a1ID))
	ordered := ada.want(200, "GET", helpArticlesPath+"?collectionId="+c2ID, "")
	equal(t, "reordered first article", ordered.at("articles", 0, "id"), a2ID)
	equal(t, "reordered second article", ordered.at("articles", 1, "id"), a1ID)

	// Compat search with highlight=true.
	sr := ada.want(200, "GET", "/articles/search?phrase=refund&state=published&help_center_id=1&highlight=true", "")
	equal(t, "search total_count", sr.at("total_count"), float64(1))
	equal(t, "search article id", sr.at("data", "articles", 0, "id"), a2ID)
	equal(t, "search highlight article_id", sr.at("data", "highlights", 0, "article_id"), a2ID)

	// Compat update & delete.
	upd := ada.want(200, "PUT", "/articles/"+a1ID, `{"title":"Invoice PDF Guide","state":"draft"}`)
	equal(t, "updated title", upd.at("title"), "Invoice PDF Guide")
	equal(t, "updated url nil for draft", upd.at("url"), nil)

	del := ada.want(200, "DELETE", "/articles/"+a1ID, "")
	equal(t, "deleted article", del.at("deleted"), true)
	ada.want(404, "GET", "/articles/"+a1ID, "")

	delC := ada.want(200, "DELETE", "/help_center/collections/"+c2ID, "")
	equal(t, "deleted collection", delC.at("deleted"), true)
	ada.want(404, "GET", "/help_center/collections/"+c2ID, "")
}

func TestHelpArticlesKeepWhatAChangeLeavesOut(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, anon := s.signIn("ada@example.com"), s.anonymous()
	coll := ada.want(201, "POST", helpCollectionsPath, `{"name":"Care"}`).at("id").(string)
	a := ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"דף עזרה","description":"Short","bodyHtml":"<p>Long</p>","collectionId":%q}`, coll))
	id := a.at("id").(string)
	got := ada.want(200, "PUT", helpArticlesPath+"/"+id, `{"title":"דף עזרה","state":"published"}`)
	equal(t, "body", got.at("bodyHtml"), "<p>Long</p>")
	equal(t, "description", got.at("description"), "Short")
	equal(t, "collection", got.at("collectionId"), coll)

	// Addresses can have only ASCII.
	address := got.at("url").(string)
	if !strings.HasSuffix(address, "/help/articles/%D7%93%D7%A3-%D7%A2%D7%96%D7%A8%D7%94") {
		t.Errorf("the address is %s", address)
	}
	path := address[strings.Index(address, "/help/"):]
	page, _ := anon.wantRaw(200, "GET", path)
	sitemap, _ := anon.wantRaw(200, "GET", "/help/sitemap.xml")
	if !strings.Contains(page, path+`"`) || !strings.Contains(sitemap, path+"<") {
		t.Error("the page or the sitemap has another address")
	}
}

func TestHelpArticlesOrderOfAPart(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	coll := ada.want(201, "POST", helpCollectionsPath, `{"name":"Care"}`).at("id").(string)
	var ids []string
	for i := range 55 {
		in := "null"
		if i%2 == 1 {
			in = `"` + coll + `"`
		}
		ids = append(ids, ada.want(201, "POST", helpArticlesPath, fmt.Sprintf(`{"title":"Article %d","collectionId":%s}`, i, in)).at("id").(string))
	}
	list := func(query string) (all []string) {
		next := helpArticlesPath + query
		for next != "" {
			page := ada.want(200, "GET", next, "")
			for _, a := range page.at("articles").([]any) {
				all = append(all, a.(map[string]any)["id"].(string))
			}
			next, _ = page.at("next").(string)
			if at := strings.Index(next, "/api/"); at > 0 {
				next = next[at:]
			}
		}
		return all
	}
	order := func(ids ...string) {
		ada.want(204, "PUT", helpArticlesPath+"/order", fmt.Sprintf(`{"ids":["%s"]}`, strings.Join(ids, `","`)))
	}
	order(ids...)
	equal(t, "all pages", strings.Join(list(""), " "), strings.Join(ids, " "))

	// Two of one collection change places. Everything else stays, also on the other page.
	order(ids[3], ids[1], "999999")
	ids[1], ids[3] = ids[3], ids[1]
	equal(t, "after a change", strings.Join(list(""), " "), strings.Join(ids, " "))
	equal(t, "in the collection", strings.Join(list("?collectionId=" + coll)[:3], " "), strings.Join([]string{ids[1], ids[3], ids[5]}, " "))
}
