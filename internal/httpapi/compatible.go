package httpapi

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// Version is the version of Intercom's API that the compatible API follows.
const Version = "2.14"

// versions are those that Intercom's description lists. A program may ask for any
// of them and gets Version.
var versions = strings.Fields("1.0 1.1 1.2 1.3 1.4 2.0 2.1 2.2 2.3 2.4 2.5 2.6 2.7 2.8 2.9 2.10 2.11 2.12 2.13 2.14 2.15 2.16 2.17 2.18 2.19")

// IsCompatible says whether a path belongs to the API that follows Intercom's. It
// has the root of the site, except for the web app and what is only ours.
func IsCompatible(path string) bool {
	for _, ours := range []string{"/app", "/api/greetwell", "/healthz", "/help", "/widget"} {
		if path == ours || strings.HasPrefix(path, ours+"/") {
			return false
		}
	}
	return path != "/"
}

// Compatible says on each answer of the compatible API which version it follows,
// and refuses versions that don't exist.
func Compatible(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsCompatible(r.URL.Path) {
			w.Header().Set("X-Greetwell-API-Version", Version)
			for _, asked := range r.Header.Values("Intercom-Version") {
				if asked != "" && !slices.Contains(versions, asked) {
					WriteError(w, r, Fail(http.StatusBadRequest, "There is no such Intercom-Version. This server follows "+Version+"."))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// codes are the ones in Intercom's description for errors without one of their own.
// It has none for a failure of the server.
var codes = map[int]string{
	http.StatusUnauthorized:        "unauthorized",
	http.StatusForbidden:           "action_forbidden",
	http.StatusNotFound:            "not_found",
	http.StatusTooManyRequests:     "rate_limit_exceeded",
	http.StatusInternalServerError: "server_error",
	http.StatusServiceUnavailable:  "server_error",
}

type errorList struct {
	Type      string        `json:"type"`
	RequestID string        `json:"request_id"`
	Errors    []listedError `json:"errors"`
}

type listedError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// list gives e the form of Intercom's errors, with an entry for each field.
func (e *Error) list(requestID string) errorList {
	out := errorList{Type: "error.list", RequestID: requestID}
	for _, field := range slices.Sorted(maps.Keys(e.Fields)) {
		out.Errors = append(out.Errors, listedError{"parameter_invalid", e.Fields[field], field})
	}
	if out.Errors == nil {
		out.Errors = []listedError{{Code: cmp.Or(e.Code, codes[e.Status], "bad_request"), Message: e.Message}}
	}
	return out
}

// newRequestID makes a random UUID, which the log has too if the server failed.
func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
