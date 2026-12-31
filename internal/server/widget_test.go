package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/occupysaas/greetwell/internal/api"
)

func TestWidgetSettingsAccessAndValidation(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	mei := s.signIn("mei@example.com")
	anon := s.anonymous()

	// Anonymous -> 401; non-administrator -> 403 on admin settings.
	anon.want(401, "GET", widgetPath, "")
	anon.want(401, "PUT", widgetPath, `{}`)
	mei.want(403, "GET", widgetPath, "")
	mei.want(403, "PUT", widgetPath, `{"enabled":false,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hello","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`)

	// Admin reads defaults.
	got := as[api.WidgetSettings](ada.want(200, "GET", widgetPath, ""))
	equal(t, "enabled", got.at("enabled"), true)
	equal(t, "accent", got.at("accent_color"), "#1a56db")
	equal(t, "position", got.at("position"), "right")
	equal(t, "default_language", got.at("default_language"), "en")
	equal(t, "intercom_compat", got.at("intercom_compat"), false)

	// Invalid payloads -> 400.
	for name, body := range map[string]string{
		"bad hex":               `{"enabled":true,"accent_color":"red","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"bad bg hex":            `{"enabled":true,"accent_color":"#1a56db","background_color":"#fff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"bad position":          `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"top","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"padding too high":      `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":250,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"padding negative":      `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":-1,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"empty title":           `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"   ","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"bidi control in title": `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support\u202eevil","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"bad default language":  `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"xx","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"default not enabled":   `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"de","languages":["en"],"allowed_origins":[],"intercom_compat":false}`,
		"empty languages":       `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":[],"allowed_origins":[],"intercom_compat":false}`,
		"origin with path":      `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":["https://shop.example.com/path"],"intercom_compat":false}`,
		"wildcard origin":       `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":["https://*.example.com"],"intercom_compat":false}`,
		"javascript origin":     `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi","default_language":"en","languages":["en"],"allowed_origins":["javascript:alert(1)"],"intercom_compat":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			ada.want(400, "PUT", widgetPath, body)
		})
	}

	// Valid update saves, normalizes hex/origin case, and writes exactly one audit entry.
	beforeLog := s.entries()
	payload := `{"enabled":true,"accent_color":"#0A66C2","background_color":"#F8FAFC","position":"left","horizontal_padding":32,"vertical_padding":28,"title":"Help Desk","greeting":"Ask us anything.","default_language":"he","languages":["en","he"],"allowed_origins":["https://Shop.Example.com"],"intercom_compat":true}`
	updated := as[api.WidgetSettings](ada.want(200, "PUT", widgetPath, payload))
	equal(t, "accent normalized", updated.at("accent_color"), "#0a66c2")
	equal(t, "origin normalized", updated.at("allowed_origins", 0), "https://shop.example.com")
	equal(t, "intercom_compat", updated.at("intercom_compat"), true)
	equal(t, "audit written", s.entries(), beforeLog+1)

	// No-op update writes zero additional audit entries.
	ada.want(200, "PUT", widgetPath, payload)
	equal(t, "no-op audit", s.entries(), beforeLog+1)
}

func TestWidgetPublicConfigAndCORS(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")

	// Default (empty allowed_origins): public GET /widget/config succeeds with ACAO: * and never leaks allowed_origins.
	req, err := http.NewRequest("GET", s.url+"/widget/config", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://any-customer.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	equal(t, "public config status", resp.StatusCode, 200)
	equal(t, "ACAO wildcard", resp.Header.Get("Access-Control-Allow-Origin"), "*")
	equal(t, "CORP cross-origin", resp.Header.Get("Cross-Origin-Resource-Policy"), "cross-origin")
	equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), "nosniff")
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, leaked := raw["allowed_origins"]; leaked {
		t.Fatal("public /widget/config must never expose allowed_origins")
	}

	// Restrict allowed_origins -> matching origin allowed, non-matching origin gets 403.
	ada.want(200, "PUT", widgetPath, `{"enabled":true,"accent_color":"#1a56db","background_color":"#ffffff","position":"right","horizontal_padding":20,"vertical_padding":20,"title":"Support","greeting":"Hi!","default_language":"en","languages":["en","he"],"allowed_origins":["https://trusted.example.com"],"intercom_compat":false}`)

	reqAllowed, _ := http.NewRequest("GET", s.url+"/widget/config", nil)
	reqAllowed.Header.Set("Origin", "https://trusted.example.com")
	respAllowed, err := http.DefaultClient.Do(reqAllowed)
	if err != nil {
		t.Fatal(err)
	}
	_ = respAllowed.Body.Close()
	equal(t, "allowed origin status", respAllowed.StatusCode, 200)
	equal(t, "allowed origin ACAO", respAllowed.Header.Get("Access-Control-Allow-Origin"), "https://trusted.example.com")
	if !strings.Contains(respAllowed.Header.Get("Vary"), "Origin") {
		t.Errorf("Vary = %q, want Origin", respAllowed.Header.Get("Vary"))
	}

	reqBlocked, _ := http.NewRequest("GET", s.url+"/widget/config", nil)
	reqBlocked.Header.Set("Origin", "https://evil.example.net")
	respBlocked, err := http.DefaultClient.Do(reqBlocked)
	if err != nil {
		t.Fatal(err)
	}
	_ = respBlocked.Body.Close()
	equal(t, "disallowed origin status", respBlocked.StatusCode, 403)
	equal(t, "disallowed origin ACAO empty", respBlocked.Header.Get("Access-Control-Allow-Origin"), "")
}

func TestWidgetAssetsHeadersAndIsolation(t *testing.T) {
	t.Parallel()
	app := fstest.MapFS{"index.html": {Data: []byte("<p>app</p>")}}
	widgetFiles := fstest.MapFS{
		"loader.js": {Data: []byte("console.log('loader');")},
		"widget.js": {Data: []byte("console.log('widget');")},
	}
	handler, err := New(Config{App: app, Widget: widgetFiles})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/widget/loader.js", "/widget/widget.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		equal(t, path+" status", rec.Code, 200)
		equal(t, path+" corp", rec.Header().Get("Cross-Origin-Resource-Policy"), "cross-origin")
		equal(t, path+" nosniff", rec.Header().Get("X-Content-Type-Options"), "nosniff")
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/javascript") {
			t.Errorf("%s Content-Type = %q", path, rec.Header().Get("Content-Type"))
		}
	}

	// POST is rejected with 405; unknown file returns 404; /app/ keeps same-origin CORP.
	recPost := httptest.NewRecorder()
	handler.ServeHTTP(recPost, httptest.NewRequest("POST", "/widget/loader.js", nil))
	equal(t, "POST loader", recPost.Code, 405)

	recMissing := httptest.NewRecorder()
	handler.ServeHTTP(recMissing, httptest.NewRequest("GET", "/widget/secret.js", nil))
	equal(t, "unknown widget asset", recMissing.Code, 404)

	recApp := httptest.NewRecorder()
	handler.ServeHTTP(recApp, httptest.NewRequest("GET", "/app/", nil))
	equal(t, "app CORP stays same-origin", recApp.Header().Get("Cross-Origin-Resource-Policy"), "same-origin")
}
