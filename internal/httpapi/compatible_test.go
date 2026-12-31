package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsCompatible(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/contacts": true, "/conversations/1/reply": true, "/nothing": true, "/application": true,
		"/api/greetwellx": true, "/api/v1/x": true, "/healthzz": true,
		"/": false, "/app": false, "/app/": false, "/app/contacts": false, "/healthz": false,
		"/help": false, "/help/": false, "/help/articles/a": false, "/widget/help/search": false,
		"/help_center/collections": true, "/help_center/help_centers": true, "/articles": true,
		"/api/greetwell": false, "/api/greetwell/1/session": false,
		"/widget": false, "/widget/config": false, "/widget/loader.js": false, "/widgetx": true,
	} {
		if got := IsCompatible(path); got != want {
			t.Errorf("IsCompatible(%q) = %v, want %v", path, got, want)
		}
	}
}

func ask(path string, versions []string, err error) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.Header["Intercom-Version"] = versions
	w := httptest.NewRecorder()
	Compatible(Handle(func(w http.ResponseWriter, _ *http.Request) error {
		if err == nil {
			JSON(w, 200, map[string]string{"type": "list"})
		}
		return err
	})).ServeHTTP(w, r)
	return w
}

func TestVersion(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		path     string
		versions []string
		status   int
		answered string
	}{
		{"/contacts", nil, 200, "2.14"},
		{"/contacts", []string{""}, 200, "2.14"},
		{"/contacts", []string{"2.14"}, 200, "2.14"},
		{"/contacts", []string{"1.0"}, 200, "2.14"},
		{"/contacts", []string{"2.19"}, 200, "2.14"},
		{"/contacts", []string{"2.20"}, 400, "2.14"},
		{"/contacts", []string{"Unstable"}, 400, "2.14"},
		{"/contacts", []string{"2.14", "9"}, 400, "2.14"},
		{"/app/contacts", []string{"9"}, 200, ""},
		{"/api/greetwell/1/session", []string{"9"}, 200, ""},
	} {
		w := ask(tt.path, tt.versions, nil)
		if w.Code != tt.status || w.Header().Get("X-Greetwell-API-Version") != tt.answered {
			t.Errorf("%s with %q: %d in version %q, want %d in %q", tt.path, tt.versions, w.Code, w.Header().Get("X-Greetwell-API-Version"), tt.status, tt.answered)
		}
	}
}

func TestErrorForms(t *testing.T) {
	t.Parallel()
	type entry struct{ Code, Message, Field string }
	for _, tt := range []struct {
		err    error
		status int
		want   []entry
	}{
		{Fail(404, "No such contact."), 404, []entry{{"not_found", "No such contact.", ""}}},
		{Fail(401, "Sign in."), 401, []entry{{"unauthorized", "Sign in.", ""}}},
		{Fail(418, "Odd."), 418, []entry{{"bad_request", "Odd.", ""}}},
		{Invalid(map[string]string{"name": "It is missing.", "email": "It is wrong."}), 400,
			[]entry{{"parameter_invalid", "It is wrong.", "email"}, {"parameter_invalid", "It is missing.", "name"}}},
		{errors.New("password=secret"), 500, []entry{{"server_error", "Something went wrong on the server.", ""}}},
	} {
		w := ask("/contacts", nil, tt.err)
		var got struct {
			Type      string
			RequestID string `json:"request_id"`
			Errors    []entry
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != tt.status || got.Type != "error.list" || len(got.RequestID) != 36 || len(got.Errors) != len(tt.want) {
			t.Errorf("%v: %d %s", tt.err, w.Code, w.Body)
			continue
		}
		for i := range tt.want {
			if got.Errors[i] != tt.want[i] {
				t.Errorf("%v: %+v, want %+v", tt.err, got.Errors[i], tt.want[i])
			}
		}
	}
	// Our own API keeps its form.
	if w := ask("/api/greetwell/1/x", nil, Fail(404, "Nothing.")); !strings.Contains(w.Body.String(), `{"error":{"message":"Nothing."}}`) {
		t.Errorf("own error = %s", w.Body)
	}
}
