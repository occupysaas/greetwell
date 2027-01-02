package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/occupysaas/greetwell/internal/httpapi"
)

func get(t *testing.T, app fs.FS, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler, err := New(Config{App: app})
	if err != nil {
		t.Fatal(err)
	}
	handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestRoutes(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{
		"index.html":       {Data: []byte("<p>the app</p>")},
		"assets/app-1a.js": {Data: []byte("run()")},
	}
	tests := []struct {
		name, method, path string
		status             int
		body, cache        string
	}{
		{"home", "GET", "/app/", 200, "the app", "no-cache"},
		{"index by name", "GET", "/app/index.html", 200, "the app", "no-cache"},
		{"app route", "GET", "/app/some/page", 200, "the app", "no-cache"},
		{"asset", "GET", "/app/assets/app-1a.js", 200, "run()", "public, max-age=31536000, immutable"},
		{"missing asset", "GET", "/app/assets/old.js", 404, "", ""},
		{"asset directory", "GET", "/app/assets/", 200, "the app", "no-cache"},
		// These belong to the compatible API, the widget and the help center.
		{"compatible API", "GET", "/contacts", 401, `"error.list"`, "no-store"},
		{"compatible API by POST", "POST", "/nothing", 404, `"error.list"`, "no-store"},
		{"widget", "GET", "/widget/x.js", 404, `{"error":`, "no-store"},
		{"help center", "GET", "/help/x", 404, "Page not found", "no-store"},
		{"asset at the root", "GET", "/assets/app-1a.js", 404, `"error.list"`, "no-store"},
		{"almost the app", "GET", "/application", 404, `"error.list"`, "no-store"},
		{"missing API path", "GET", "/api/v1/nothing", 404, `"error.list"`, "no-store"},
		{"missing API path by POST", "POST", "/api/v1/nothing", 404, `"error.list"`, "no-store"},
		{"missing path of our own", "GET", "/api/greetwell/1/nothing", 404, `{"error":`, "no-store"},
		{"page by POST", "POST", "/app/", 405, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := get(t, app, tt.method, tt.path)
			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if !strings.Contains(rec.Body.String(), tt.body) {
				t.Errorf("body = %q, want it to contain %q", rec.Body, tt.body)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.cache {
				t.Errorf("Cache-Control = %q, want %q", got, tt.cache)
			}
			if rec.Header().Get("Content-Security-Policy") == "" {
				t.Error("no Content-Security-Policy")
			}
		})
	}
}

func TestRootLeadsToTheApp(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/", "/app"} {
		rec := get(t, fstest.MapFS{"index.html": {}}, "GET", path)
		if rec.Code/100 != 3 || rec.Header().Get("Location") != "/app/" {
			t.Errorf("%s: %d to %q, want a redirect to /app/", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// The refusal comes before any route, and has the form of the API that was asked.
func TestOtherSitesGetTheRightForm(t *testing.T) {
	t.Parallel()
	handler, err := New(Config{App: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/contacts": `"action_forbidden"`, "/api/greetwell/1/tokens": `{"error":`} {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s, want 403 with %s", path, w.Code, w.Body, want)
		}
	}
}

func TestVersionHeader(t *testing.T) {
	t.Parallel()
	handler, err := New(Config{App: fstest.MapFS{"index.html": {}}})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/contacts": 400, "/app/": 200} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Intercom-Version", "9")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}

func TestSecureHeaders(t *testing.T) {
	t.Parallel()
	for site, want := range map[string]string{"": "", "http://127.0.0.1:8080": "", "https://greetwell.example.com": "max-age=31536000"} {
		handler, err := New(Config{App: fstest.MapFS{"index.html": {}}, URL: site})
		if err != nil {
			t.Fatal(err)
		}
		// Also on errors and API answers.
		for _, path := range []string{"/", "/app/", "/app/assets/missing.js", "/api/v1/nothing"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			if got := rec.Header().Get("Strict-Transport-Security"); got != want {
				t.Errorf("%q %s: Strict-Transport-Security = %q, want %q", site, path, got, want)
			}
			for _, name := range []string{"Content-Security-Policy", "Cross-Origin-Resource-Policy", "Permissions-Policy", "Referrer-Policy", "X-Content-Type-Options"} {
				if rec.Header().Get(name) == "" {
					t.Errorf("%q %s: no %s", site, path, name)
				}
			}
		}
	}
}

func TestWebAppNotBuilt(t *testing.T) {
	t.Parallel()
	rec := get(t, fstest.MapFS{".gitkeep": {}}, "GET", "/app/")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "npm run build") {
		t.Errorf("got %d %q, want 503 that says how to build", rec.Code, rec.Body)
	}
}

func TestHealth(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	equal(t, "status", s.anonymous().want(200, "GET", "/healthz", "").at("status"), "ok")
	s.db.Close()
	s.anonymous().want(503, "GET", "/healthz", "")
}

// Every operation in the contract has a route unless it is planned, and every
// route is in it. What follows Intercom's API names its source.
func TestContract(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Paths map[string]map[string]struct {
			Planned string `json:"x-planned"`
			Source  string `json:"x-source"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	var want []string
	for path, operations := range contract.Paths {
		for method, operation := range operations {
			if httpapi.IsCompatible(path) != (operation.Source != "") {
				t.Errorf("%s %s: operations of the compatible API have an x-source, and no others", method, path)
			}
			if operation.Planned == "" {
				want = append(want, strings.ToUpper(method)+" "+path)
			}
		}
	}
	slices.Sort(want)
	got := slices.Clone(declared(t))
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the server has %v, but api/openapi.json has %v", got, want)
	}
}

// declared reads the routes out of the source, because http.ServeMux doesn't list them.
func declared(t *testing.T) []string {
	t.Helper()
	names := map[string]string{"Path": "/api/greetwell/1", "oidcPath": "/api/greetwell/1/oidc",
		"callbackPath": "/api/greetwell/1/oidc/callback", "signedOutPath": "/api/greetwell/1/oidc/signed-out"}
	route := regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) ([^"]*)"(?:\+(?:auth\.)?(\w+))?(?:\+"([^"]*)")?`)
	var all []string
	for _, pattern := range []string{"*.go", "../auth/*.go", "../articles/*.go", "../contacts/*.go", "../live/*.go", "../conversations/*.go", "../teams/*.go", "../tickets/*.go", "../replies/*.go", "../reports/*.go", "../notifications/*.go", "../sla/*.go", "../search/*.go", "../audit/*.go", "../export/*.go", "../retention/*.go", "../mailbox/*.go", "../widget/*.go", "../widgetauth/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			for _, m := range route.FindAllStringSubmatch(string(source), -1) {
				if m[3] != "" && names[m[3]] == "" {
					t.Errorf("%s: unknown name %s in a route", file, m[3])
				}
				// contacts.contactPart says why these share a route.
				if m[2] == "/contacts/{contact_id}/{part}" {
					all = append(all, "GET /contacts/find_by_external_id/{external_id}", "GET /contacts/{contact_id}/companies", "GET /contacts/{contact_id}/notes", "GET /contacts/{contact_id}/tags", "GET /contacts/{contact_id}/segments")
					continue
				}
				all = append(all, m[1]+" "+m[2]+names[m[3]]+m[4])
			}
		}
	}
	return all
}
