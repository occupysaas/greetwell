package widgetauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func signed(key, alg, body string) string {
	encode := base64.RawURLEncoding.EncodeToString
	input := encode([]byte(`{"alg":"`+alg+`"}`)) + "." + encode([]byte(body))
	if alg == "none" {
		return input + "."
	}
	hash := sha256.New
	if alg == "HS512" {
		hash = sha512.New
	}
	mac := hmac.New(hash, []byte(key))
	mac.Write([]byte(input))
	return input + "." + encode(mac.Sum(nil))
}

func TestToken(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := Service{DB: storetest.New(t)}
	now := time.Unix(1800000000, 0)
	first, second := rand.Text()+rand.Text(), rand.Text()+rand.Text()
	good := `{"user_id":"Rosa","exp":1800003600}`
	check := func(raw, id, reason string) {
		t.Helper()
		got, err := s.token(ctx, raw, now)
		if reason != "" {
			e, ok := err.(*httpapi.Error)
			if !ok || e.Status != 401 || e.Message != reason {
				t.Errorf("want 401 %s, got %v", reason, err)
			}
		} else if err != nil || got.ExternalID != id {
			t.Errorf("want %q, got %q, %v", id, got.ExternalID, err)
		}
	}
	const bad = "token_invalid"
	check(signed(first, "HS256", good), "", bad)
	if _, err := s.DB.Exec(ctx, "INSERT INTO widget_secrets (secret) VALUES ($1), ($2)", []byte(first), []byte(second)); err != nil {
		t.Fatal(err)
	}
	check(signed(second, "HS256", good), "Rosa", "")
	var matched bool
	if err := s.DB.QueryRow(ctx, "SELECT bool_and((used_at IS NOT NULL) = (secret = $1)) FROM widget_secrets", []byte(second)).Scan(&matched); err != nil || !matched {
		t.Fatal("wrong signing secret marked used")
	}
	check(signed(first, "HS256", good), "Rosa", "")
	if _, err := s.DB.Exec(ctx, "DELETE FROM widget_secrets WHERE secret=$1", []byte(second)); err != nil {
		t.Fatal(err)
	}
	check(signed(second, "HS256", good), "", bad)
	check(signed(rand.Text(), "HS256", good), "", bad)
	for _, alg := range []string{"none", "HS512", "RS256"} {
		check(signed(first, alg, good), "", bad)
	}
	for _, id := range []string{"42", "9007199254740993", "-2"} {
		for _, value := range []string{id, fmt.Sprintf("%q", id)} {
			check(signed(first, "HS256", `{"user_id":`+value+`,"exp":1800003600,"iat":1800000059}`), id, "")
		}
	}
	check(signed(first, "HS256", `{"user_id":"a","exp":1800086459}`), "a", "")
	check(signed(first, "HS256", `{"user_id":"a","exp":1800086460.1}`), "", bad)
	check(signed(first, "HS256", `{"user_id":"a","exp":1799999939.9}`), "", "token_expired")
	check(signed(first, "HS256", `{"user_id":"a","exp":1799999939}`), "", "token_expired")
	for _, body := range []string{
		`{"user_id":"a"}`, `{"exp":1800003600}`, `{"USER_ID":"a","exp":1800003600}`, `{"user_id":"a","EXP":1800003600}`,
		`{"user_id":"a","exp":1800086520}`, `{"user_id":"a","exp":1800003600,"nbf":1800000120}`,
		`{"user_id":"a","exp":1800003600,"iat":1800000120}`,
	} {
		check(signed(first, "HS256", body), "", bad)
	}
	for _, value := range []string{`""`, `"a\u0000"`, "1.5", "1e3", "true", "null", `"` + strings.Repeat("x", 256) + `"`, strings.Repeat("1", 256)} {
		check(signed(first, "HS256", `{"user_id":`+value+`,"exp":1800003600}`), "", bad)
	}
	for _, field := range []string{"exp", "iat", "nbf"} {
		withDate := func(v string) string {
			body := `{"user_id":42,"` + field + `":` + v
			if field != "exp" {
				body += `,"exp":1800003600`
			}
			return signed(first, "HS256", body+"}")
		}
		check(withDate("1800000059.75"), "42", "")
		for _, v := range []string{"1e400", "1e300", "-1e300", "9223372036854775808", "18446744073709551617", `"1800000000"`, "null", "true"} {
			check(withDate(v), "", bad)
		}
	}
	for _, extra := range []string{`"email":"bad","name":1`, `"email":false,"name":"\u0000"`, `"email":"a\u0000@example.com","name":"` + strings.Repeat("y", 256) + `"`} {
		got, err := s.token(ctx, signed(first, "HS256", `{"user_id":42,"exp":1800003600,`+extra+"}"), now)
		if err != nil || got.Name != "" || got.Email != "" {
			t.Error("invalid optional details should be ignored")
		}
	}
	details := signed(first, "HS256", `{"user_id":" Rosa ","exp":1800003600,"name":" Rosa ","email":"Rosa@example.com"}`)
	got, err := s.token(ctx, details, now)
	if err != nil || got != (claims{ExternalID: " Rosa ", Name: "Rosa", Email: "rosa@example.com"}) {
		t.Error("expected exact ID and contact details")
	}
	// A 6096-byte payload gives 8193 bytes including header and signature.
	check(signed(first, "HS256", good+strings.Repeat(" ", 6095-len(good))), "Rosa", "")
	large := signed(first, "HS256", good+strings.Repeat(" ", 6096-len(good)))
	if len(large) != 8193 {
		t.Fatal(len(large))
	}
	check(large, "", bad)
}

func TestSignedVisitor(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	s := Service{DB: db, Auth: &auth.Service{DB: db}}
	key := rand.Text() + rand.Text()
	if _, err := db.Exec(t.Context(), "INSERT INTO widget_secrets (secret) VALUES ($1)", []byte(key)); err != nil {
		t.Fatal(err)
	}
	raw := signed(key, "HS256", fmt.Sprintf(`{"user_id":42,"email":"rosa@example.com","name":"Rosa","exp":%d}`, time.Now().Unix()+3600))
	check := func(status int, id string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/widget/visitor", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		s.Require(func(w http.ResponseWriter, r *http.Request, v Visitor) error {
			if status != 200 || !v.User || v.Contact != id || v.ExternalID != "42" || v.Name != "Rosa" {
				t.Error("wrong visitor")
			}
			return nil
		})(w, r)
		if w.Code != status {
			t.Errorf("status %d, want %d", w.Code, status)
		}
	}
	check(200, "")
	const id = "000000000000000000000042"
	if _, err := db.Exec(t.Context(), "INSERT INTO contacts (id,role,external_id,name) VALUES ($1,'user','42','Rosa')", id); err != nil {
		t.Fatal(err)
	}
	check(200, id)
	if _, err := db.Exec(t.Context(), "UPDATE contacts SET blocked=true"); err != nil {
		t.Fatal(err)
	}
	check(403, "")
}
