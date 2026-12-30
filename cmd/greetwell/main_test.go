package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func TestRunServesUntilCancelled(t *testing.T) {
	t.Setenv("GREETWELL_ADDR", "127.0.0.1:0")
	t.Setenv("GREETWELL_DATABASE_URL", storetest.URL(t))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	served := false
	err := run(ctx, func(address string) {
		// The listener is open already, so this waits until run serves.
		go func() {
			defer cancel()
			res, err := http.Get(address + "/healthz")
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = res.Body.Close() }()
			served = res.StatusCode == http.StatusOK
		}()
	})
	if err != nil {
		t.Fatalf("run = %v, want a clean stop", err)
	}
	if !served {
		t.Error("the server didn't answer")
	}
}

func TestRunRefusesBadSettings(t *testing.T) {
	tests := []struct{ name, addr, database, url, want string }{
		{"address", "not an address", "postgres://localhost/x", "", "listen"},
		{"no database", "127.0.0.1:0", "", "", "GREETWELL_DATABASE_URL"},
		{"site with a path", "127.0.0.1:0", "postgres://localhost/x", "https://example.com/greetwell", "GREETWELL_URL"},
		{"site without a scheme", "127.0.0.1:0", "postgres://localhost/x", "example.com", "GREETWELL_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GREETWELL_ADDR", tt.addr)
			t.Setenv("GREETWELL_DATABASE_URL", tt.database)
			t.Setenv("GREETWELL_URL", tt.url)
			err := run(t.Context(), func(string) { t.Error("it started") })
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run = %v, want an error about %s", err, tt.want)
			}
		})
	}
}

func TestUnencrypted(t *testing.T) {
	t.Parallel()
	for site, want := range map[string]bool{
		"": false, "https://greetwell.example.com": false, "http://localhost:8080": false, "http://127.0.0.1:8080": false, "http://[::1]:8080": false,
		"http://greetwell.example.com": true, "http://192.168.1.5:8080": true, "http://localhost.example.com": true,
	} {
		if got := unencrypted(site); got != want {
			t.Errorf("unencrypted(%q) = %v, want %v", site, got, want)
		}
	}
}

func TestRunRefusesIncompleteSettings(t *testing.T) {
	for name, tt := range map[string]struct{ variable, value, want string }{
		"provider": {"GREETWELL_OIDC_CLIENT_SECRET", "hidden", "GREETWELL_OIDC_CLIENT_ID"},
		"sign out": {"GREETWELL_OIDC_SIGN_OUT", "perhaps", "GREETWELL_OIDC_SIGN_OUT"},
		"mail":     {"GREETWELL_SMTP_PASSWORD", "hidden", "GREETWELL_SMTP_ADDR"},
		"a proxy":  {"GREETWELL_PROXIES", "10.0.0.1", "GREETWELL_PROXIES"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GREETWELL_ADDR", "127.0.0.1:0")
			t.Setenv("GREETWELL_DATABASE_URL", storetest.URL(t))
			t.Setenv("GREETWELL_URL", "https://greetwell.example.com")
			t.Setenv(tt.variable, tt.value)
			err := run(t.Context(), func(string) { t.Error("it started") })
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "hidden") {
				t.Errorf("run = %v, want an error about %s without the secret", err, tt.want)
			}
		})
	}
}

func TestAddUser(t *testing.T) {
	t.Setenv("GREETWELL_DATABASE_URL", storetest.URL(t))
	add := func(password string, args ...string) error {
		file := filepath.Join(t.TempDir(), "password")
		if err := os.WriteFile(file, []byte(password+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close() }()
		return addUser(t.Context(), args, in, io.Discard)
	}
	if err := add("a long password", "-email", "ada@example.com", "-name", "Ada", "-admin"); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, password, email, display, want string }{
		{"same email in capitals", "a long password", "ADA@example.com", "Ada", "another account"},
		{"short password", "short", "b@example.com", "B", "at least 12"},
		{"bad email", "a long password", "Ada <a@example.com>", "B", "email address"},
		{"no name", "a long password", "b@example.com", " ", "name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := add(tt.password, "-email", tt.email, "-name", tt.display)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("addUser = %v, want an error about %q", err, tt.want)
			}
		})
	}
}

func TestLockSomeoneOut(t *testing.T) {
	t.Setenv("GREETWELL_DATABASE_URL", storetest.URL(t))
	db, err := openStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, u := range []auth.User{{Email: "ada@example.com", Name: "Ada", Administrator: true}, {Email: "mei@example.com", Name: "Mei"}} {
		if _, err := auth.AddUser(t.Context(), db, u, "a long password"); err != nil {
			t.Fatal(err)
		}
	}
	left := func() (text string) {
		t.Helper()
		err := db.QueryRow(t.Context(), `SELECT concat_ws(' ', active, (SELECT count(*) FROM sessions WHERE user_id = u.id), (SELECT count(*) FROM api_tokens WHERE user_id = u.id))
			FROM users u WHERE email = 'mei@example.com'`).Scan(&text)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	fill := func() {
		t.Helper()
		if _, err := db.Exec(t.Context(), `WITH a AS (INSERT INTO sessions (token_hash, user_id, expires_at) SELECT sha256('s'), id, now() + interval '1 day' FROM users WHERE email = 'mei@example.com')
			INSERT INTO api_tokens (user_id, name, token_hash) SELECT id, 'x', sha256('t') FROM users WHERE email = 'mei@example.com'`); err != nil {
			t.Fatal(err)
		}
	}
	fill()
	if err := setActive(t.Context(), "deactivate-user", []string{"-email", "MEI@example.com"}, io.Discard); err != nil || left() != "f 0 0" {
		t.Errorf("deactivated = %v, %s", err, left())
	}
	if err := setActive(t.Context(), "activate-user", []string{"-email", "mei@example.com"}, io.Discard); err != nil || left() != "t 0 0" {
		t.Errorf("activated = %v, %s", err, left())
	}
	for email, want := range map[string]string{"ada@example.com": "last active administrator", "kim@example.com": "no account"} {
		if err := setActive(t.Context(), "deactivate-user", []string{"-email", email}, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("deactivate %s = %v, want %q", email, err, want)
		}
	}
	fill()
	if tokens, err := auth.SetPassword(t.Context(), db, "mei@example.com", "another long one", false); err != nil || tokens != 1 || left() != "t 0 1" {
		t.Errorf("a new password = %d, %v, %s", tokens, err, left())
	}
	if _, err := auth.SetPassword(t.Context(), db, "mei@example.com", "another long one", true); err != nil || left() != "t 0 0" {
		t.Errorf("with -revoke-tokens = %v, %s", err, left())
	}
}

func TestBackupCommands(t *testing.T) {
	var keys strings.Builder
	if err := backupKey(&keys); err != nil {
		t.Fatal(err)
	}
	private, public := "", ""
	for line := range strings.Lines(keys.String()) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "AGE-SECRET-KEY-1") {
			private = line
		} else if strings.HasPrefix(line, "age1") {
			public = line
		}
	}
	file := func(text string) *os.File {
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	out := func() *os.File {
		f, err := os.Create(filepath.Join(t.TempDir(), "out"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	read := func(f *os.File) string {
		text, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	if err := encrypt(nil, file("PGDMP"), out()); err == nil || !strings.Contains(err.Error(), "GREETWELL_BACKUP_KEY") {
		t.Errorf("without a key: %v", err)
	}
	t.Setenv("GREETWELL_BACKUP_KEY", public)
	made, back := out(), out()
	if err := encrypt(nil, file("PGDMP and more"), made); err != nil {
		t.Fatal(err)
	}
	if err := decrypt(nil, file(private+"\n"+read(made)), back); err != nil || read(back) != "PGDMP and more" {
		t.Errorf("decrypt: %v, %q", err, read(back))
	}
	if err := encrypt([]string{"file"}, file("PGDMP"), out()); err == nil {
		t.Error("a word that nothing takes was taken")
	}
}

func TestDeleteContactsAfterRestoring(t *testing.T) {
	url := storetest.URL(t)
	t.Setenv("GREETWELL_DATABASE_URL", url)
	db, err := openStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, other := strings.Repeat("a", 24), strings.Repeat("b", 24)
	if _, err := db.Exec(t.Context(), `WITH u AS (INSERT INTO users (email, name, administrator) VALUES ('ada@example.com', 'Ada', true) RETURNING number),
			c AS (INSERT INTO conversations (delivered_as, state) VALUES ('customer_initiated', 'open') RETURNING id),
			p AS (INSERT INTO conversation_parts (conversation_id, kind, public, author_type, state) SELECT id, 'comment', true, 'bot', 'open' FROM c RETURNING id, conversation_id)
		INSERT INTO notifications (person, conversation_id, kind, part_id, alert, email_at) SELECT u.number, p.conversation_id, 'message', p.id, true, now() FROM u, p`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), "INSERT INTO contacts (id, role) VALUES ($1, 'user'), ($2, 'user')", id, other); err != nil {
		t.Fatal(err)
	}
	left := func() (contacts, emails int) {
		if err := db.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM contacts), (SELECT count(*) FROM notifications WHERE email_at IS NOT NULL)").Scan(&contacts, &emails); err != nil {
			t.Fatal(err)
		}
		return contacts, emails
	}
	var out strings.Builder
	if err := deleteContacts(t.Context(), nil, strings.NewReader(id+"\n"), &out); err != nil || !strings.HasPrefix(out.String(), "Deleted 1 of 1") {
		t.Errorf("delete-contacts = %v, %s", err, out.String())
	}
	if contacts, emails := left(); contacts != 1 || emails != 1 {
		t.Errorf("%d contacts and %d emails are left, want 1 and 1", contacts, emails)
	}
	if err := deleteContacts(t.Context(), []string{"-restored"}, strings.NewReader(id+"\n# 1 contacts\n"), &out); err != nil {
		t.Error(err)
	}
	if contacts, emails := left(); contacts != 1 || emails != 0 {
		t.Errorf("%d contacts and %d emails are left, want 1 and 0", contacts, emails)
	}
}
