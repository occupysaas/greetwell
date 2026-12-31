package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

const secretsPath = own + "/widget/secrets"

func TestWidgetSecrets(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei, anon := s.signIn("ada@example.com"), s.signIn("mei@example.com"), s.anonymous()
	verification := func(want bool) {
		equal(t, "identity verification", mei.want(200, "GET", "/me", "").at("app", "identity_verification"), want)
	}
	verification(false)
	for method, path := range map[string]string{"GET": secretsPath, "POST": secretsPath, "DELETE": secretsPath + "/1"} {
		anon.want(401, method, path, "")
		mei.want(403, method, path, "")
	}
	first := ada.want(201, "POST", secretsPath, "")
	id := first.at("id").(string)
	secret := first.at("secret").(string)
	raw, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil || len(raw) != 32 {
		t.Fatal("expected 32 random bytes in unpadded base64url")
	}
	var matches bool
	if err := s.db.QueryRow(t.Context(), "SELECT secret = $1 FROM widget_secrets WHERE id = $2", []byte(secret), id).Scan(&matches); err != nil || !matches {
		t.Fatal("stored key must be the displayed text")
	}
	verification(true)
	equal(t, "created", ada.newest(), "widget_secret_created")
	list := ada.want(200, "GET", secretsPath, "")
	entry := list.at("secrets", 0).(map[string]any)
	equal(t, "fields", len(entry), 4)
	equal(t, "id", entry["id"], id)
	equal(t, "creator", entry["createdBy"], ada.want(200, "GET", "/me", "").at("id"))
	if _, ok := entry["usedAt"]; !ok || entry["usedAt"] != nil || entry["createdAt"] == nil {
		t.Fatal("wrong creation or last use")
	}
	second := ada.want(201, "POST", secretsPath, "")
	if second.at("secret") == secret {
		t.Fatal("repeated signing secret")
	}
	conflict := ada.want(409, "POST", secretsPath, "")
	ada.want(404, "DELETE", secretsPath+"/0"+id, "")
	ada.want(204, "DELETE", secretsPath+"/"+id, "")
	ada.want(404, "DELETE", secretsPath+"/"+id, "")
	verification(true)
	ada.want(204, "DELETE", secretsPath+"/"+second.at("id").(string), "")
	verification(false)
	equal(t, "deleted", ada.newest(), "widget_secret_deleted")
	for _, r := range []reply{list, conflict, ada.want(200, "GET", logPath, "")} {
		if strings.Contains(fmt.Sprint(r.body), secret) {
			t.Fatal("signing secret disclosed")
		}
	}
}

func TestWidgetSecretsConcurrent(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	var wg sync.WaitGroup
	statuses := make(chan int, 20)
	start := make(chan struct{})
	for range cap(statuses) {
		wg.Go(func() {
			<-start
			res, err := ada.http.Post(s.url+secretsPath, "application/json", nil)
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
			statuses <- res.StatusCode
		})
	}
	close(start)
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	equal(t, "created", counts[http.StatusCreated], 2)
	equal(t, "conflicts", counts[http.StatusConflict], 18)
	equal(t, "remaining", len(ada.want(200, "GET", secretsPath, "").at("secrets").([]any)), 2)
}
