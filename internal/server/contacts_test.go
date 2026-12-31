package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/occupysaas/greetwell/internal/api"
)

// as checks that the answer has only fields of the contract, with their types.
func as[T any](r reply) reply {
	r.t.Helper()
	data, err := json.Marshal(r.body)
	if err != nil {
		r.t.Fatal(err)
	}
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		r.t.Fatalf("not a %T: %v in %s", value, err, data)
	}
	return r
}

func (c *client) contact(body string) string {
	c.site.t.Helper()
	return as[api.Contact](c.want(200, "POST", "/contacts", body)).at("id").(string)
}

func (c *client) company(companyID string) string {
	c.site.t.Helper()
	return as[api.Company](c.want(200, "POST", "/companies", fmt.Sprintf(`{"company_id":%q}`, companyID))).at("id").(string)
}

func (c *client) attach(contact, company string) {
	c.site.t.Helper()
	as[api.Company](c.want(200, "POST", "/contacts/"+contact+"/companies", fmt.Sprintf(`{"id":%q}`, company)))
}

// ids lists the ids in an answer.
func (r reply) ids(list string) []string {
	r.t.Helper()
	out := []string{}
	for _, one := range r.at(list).([]any) {
		out = append(out, one.(map[string]any)["id"].(string))
	}
	return out
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	equal(t, what, strings.Join(got, " "), strings.Join(want, " "))
}

func TestContacts(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")

	r := as[api.Contact](mei.want(200, "POST", "/contacts", `{"email":" Rosa@Example.com ","name":"Rosa Almeida","external_id":"c-1","owner_id":1,"signed_up_at":1700000000,"avatar":"https://example.com/r.png","custom_attributes":{}}`))
	id := r.at("id").(string)
	equal(t, "id length", len(id), 24)
	equal(t, "role", r.at("role"), "user")
	equal(t, "email", r.at("email"), "rosa@example.com")
	equal(t, "domain", r.at("email_domain"), "example.com")
	equal(t, "owner", r.at("owner_id"), 1.0)
	equal(t, "avatar", r.at("avatar", "image_url"), "https://example.com/r.png")

	// What isn't sent stays, and null empties.
	r = as[api.Contact](mei.want(200, "PUT", "/contacts/"+id, `{"phone":"+1 555","owner_id":null,"name":""}`))
	equal(t, "email stays", r.at("email"), "rosa@example.com")
	equal(t, "phone", r.at("phone"), "+1 555")
	equal(t, "owner", r.at("owner_id"), nil)
	equal(t, "name", r.at("name"), nil)
	equal(t, "by external id", mei.want(200, "GET", "/contacts/find_by_external_id/c-1", "").at("id"), id)

	for _, body := range []string{`{}`, `{"name":"x"}`, `{"role":"admin"}`, `{"role":null}`, `{"email":"nobody"}`, `{"email":"Rosa <rosa@example.com>"}`,
		`{"email":"a@example.com","owner_id":99}`, `{"email":"a@example.com","signed_up_at":-1}`, `{"email":"a@example.com","signed_up_at":99999999999999}`,
		`{"email":"a@example.com","avatar":"javascript:alert(1)"}`, `{"email":"a@example.com","custom_attributes":{"x":1}}`, `{"email":"a@example.com","colour":"red"}`,
		`{"email":5}`, `{"email":"a@example.com","name":"` + strings.Repeat("é", 256) + `"}`, `[]`, `{"email":"a@example.com","name":"a\u0000b"}`} {
		as[api.ErrorList](mei.want(400, "POST", "/contacts", body))
	}
	mei.want(200, "GET", "/contacts/find_by_external_id/c-1", "")
	mei.want(404, "GET", "/contacts/find_by_external_id/companies", "")
	mei.want(404, "GET", "/contacts/"+id+"/nothing", "")

	// Archived contacts are only found by id.
	equal(t, "archived", as[api.ContactArchived](mei.want(200, "POST", "/contacts/"+id+"/archive", "")).at("archived"), true)
	same(t, "list", mei.want(200, "GET", "/contacts", "").ids("data"))
	same(t, "search", mei.want(200, "POST", "/contacts/search", `{"query":{"field":"external_id","operator":"=","value":"c-1"}}`).ids("data"))
	mei.want(200, "GET", "/contacts/"+id, "")
	equal(t, "archived", as[api.ContactUnarchived](mei.want(200, "POST", "/contacts/"+id+"/unarchive", "")).at("archived"), false)
	same(t, "list", as[api.ContactList](mei.want(200, "GET", "/contacts", "")).ids("data"), id)

	equal(t, "blocked", as[api.ContactBlocked](mei.want(200, "POST", "/contacts/"+id+"/block", "")).at("blocked"), true)
	equal(t, "blocked", as[api.ContactDetails](mei.want(200, "GET", "/api/greetwell/1/contacts/"+id, "")).at("blocked"), true)
	mei.want(204, "DELETE", "/api/greetwell/1/contacts/"+id+"/block", "")
	equal(t, "blocked", mei.want(200, "GET", "/api/greetwell/1/contacts/"+id, "").at("blocked"), false)

	// Only administrators delete.
	equal(t, "code", mei.want(403, "DELETE", "/contacts/"+id, "").at("errors", 0, "code"), "action_forbidden")
	equal(t, "deleted", as[api.ContactDeleted](ada.want(200, "DELETE", "/contacts/"+id, "")).at("deleted"), true)
	for _, request := range [][2]string{{"GET", ""}, {"PUT", ""}, {"GET", "/notes"}, {"GET", "/companies"}, {"POST", "/archive"}, {"POST", "/block"}} {
		mei.want(404, request[0], "/contacts/"+id+request[1], "{}")
	}
}

func TestContactsNeedSomeoneSignedIn(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.signIn("ada@example.com").contact(`{"email":"rosa@example.com"}`)
	nobody := s.anonymous()
	for _, route := range declared(t) {
		method, path, _ := strings.Cut(route, " ")
		ours := strings.HasPrefix(path, "/api/greetwell/1/contacts") || strings.HasPrefix(path, "/api/greetwell/1/companies")
		if !ours && !strings.HasPrefix(path, "/contacts") && !strings.HasPrefix(path, "/companies") && !strings.HasPrefix(path, "/notes") && path != "/admins" {
			continue
		}
		path = strings.NewReplacer("{contact_id}", id, "{id}", id, "{company_id}", id, "{note_id}", "1", "{external_id}", "x").Replace(path)
		nobody.want(401, method, path, "{}")
	}
}

func TestSamePersonTwice(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	first := c.contact(`{"email":"rosa@example.com"}`)
	r := as[api.ErrorList](c.want(409, "POST", "/contacts", `{"email":"ROSA@example.com"}`))
	equal(t, "code", r.at("errors", 0, "code"), "conflict")
	if !strings.Contains(r.at("errors", 0, "message").(string), first) {
		t.Errorf("no id in %v", r.body)
	}
	// Leads share addresses, and so do users that the customer's product tells apart.
	c.contact(`{"email":"rosa@example.com","role":"lead"}`)
	lead := c.contact(`{"email":"rosa@example.com","role":"lead"}`)
	c.contact(`{"email":"rosa@example.com","external_id":"c-1"}`)
	c.want(409, "POST", "/contacts", `{"external_id":"c-1"}`)
	c.want(409, "PUT", "/contacts/"+lead, `{"external_id":"c-1"}`)
	c.want(409, "PUT", "/contacts/"+lead, `{"role":"user"}`)
	// Archived ones count.
	c.want(200, "POST", "/contacts/"+first+"/archive", "")
	other := c.contact(`{"email":"noa@example.com"}`)
	c.want(409, "PUT", "/contacts/"+other, `{"email":"rosa@example.com"}`)
	equal(t, "duplicates", len(as[api.ContactDetails](c.want(200, "GET", "/api/greetwell/1/contacts/"+first, "")).at("duplicates").([]any)), 3)

	// Many requests at once make one contact.
	for i, body := range []string{`{"email":"many@example.com"}`, `{"external_id":"many"}`} {
		codes := atOnce(8, func() int { return c.status("POST", "/contacts", body) })
		equal(t, fmt.Sprint("created ", i), codes[200], 1)
		equal(t, fmt.Sprint("refused ", i), codes[409], 7)
	}
}

// atOnce counts the answers to n requests that are sent together.
func atOnce(n int, send func() int) map[int]int {
	var wait sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range n {
		wait.Go(func() {
			code := send()
			mu.Lock()
			codes[code]++
			mu.Unlock()
		})
	}
	wait.Wait()
	return codes
}

// status sends a request and only returns the status, also from other goroutines.
func (c *client) status(method, path, body string) int {
	req, err := http.NewRequest(method, c.site.url+path, strings.NewReader(body))
	if err != nil {
		return 0
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestMerge(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	lead := c.contact(`{"role":"lead","email":"rosa@example.com","name":"R.","phone":"1","unsubscribed_from_emails":true,"last_seen_at":1700000000}`)
	user := c.contact(`{"external_id":"c-1","name":"Rosa Almeida"}`)
	both, only := c.company("both"), c.company("only")
	c.attach(lead, both)
	c.attach(lead, only)
	c.attach(user, both)
	c.want(200, "POST", "/contacts/"+lead+"/notes", `{"body":"Likes tea"}`)
	c.want(200, "POST", "/contacts/"+user+"/notes", `{"body":"Pays late"}`)

	merge := func(from, into string) string { return fmt.Sprintf(`{"from":%q,"into":%q}`, from, into) }
	for _, body := range []string{merge(user, lead), merge(user, user), merge(lead, lead), merge(lead, ""), `{}`} {
		c.want(400, "POST", "/contacts/merge", body)
	}
	c.want(404, "POST", "/contacts/merge", merge(lead, "0"))

	r := as[api.Contact](c.want(200, "POST", "/contacts/merge", merge(lead, user)))
	equal(t, "id", r.at("id"), user)
	equal(t, "name stays", r.at("name"), "Rosa Almeida")
	equal(t, "email is filled", r.at("email"), "rosa@example.com")
	equal(t, "phone is filled", r.at("phone"), "1")
	equal(t, "no email", r.at("unsubscribed_from_emails"), true)
	equal(t, "last seen", r.at("last_seen_at"), 1700000000.0)
	equal(t, "notes", r.at("notes", "total_count"), 2.0)
	equal(t, "companies", r.at("companies", "total_count"), 2.0)
	c.want(404, "GET", "/contacts/"+lead, "")
	c.want(404, "POST", "/contacts/merge", merge(lead, user))

	// Where a lead went stays known through a second merge.
	second, third := c.contact(`{"role":"lead"}`), c.contact(`{"external_id":"c-3"}`)
	c.want(200, "PUT", "/contacts/"+user, `{"role":"lead"}`)
	c.want(200, "POST", "/contacts/merge", merge(user, third))
	var into string
	if err := s.db.QueryRow(t.Context(), "SELECT into_id FROM merged_contacts WHERE id = $1", lead).Scan(&into); err != nil || into != third {
		t.Errorf("the lead went to %q %v, want %s", into, err, third)
	}

	// One lead ends in one user, whoever is first.
	fourth := c.contact(`{"external_id":"c-4"}`)
	turn := make(chan string, 8)
	for i := range 8 {
		turn <- []string{third, fourth}[i%2]
	}
	codes := atOnce(8, func() int { return c.status("POST", "/contacts/merge", merge(second, <-turn)) })
	equal(t, "merged", codes[200], 1)
	equal(t, "refused", codes[404], 7)

	// A merge that would make the same user twice changes nothing.
	c.contact(`{"email":"noa@example.com"}`)
	lead = c.contact(`{"role":"lead","email":"noa@example.com"}`)
	bare := c.contact(`{"role":"user"}`)
	c.want(409, "POST", "/contacts/merge", merge(lead, bare))
	c.want(200, "GET", "/contacts/"+lead, "")
}

func TestPages(t *testing.T) {
	t.Parallel()
	c := newSite(t).signIn("mei@example.com")
	company := c.company("hill")
	var all []string // newest first
	for i := range 12 {
		id := c.contact(fmt.Sprintf(`{"external_id":"c-%d"}`, i))
		c.attach(id, company)
		all = append([]string{id}, all...)
	}
	r := as[api.ContactList](c.want(200, "GET", "/contacts", ""))
	same(t, "10 at first", r.ids("data"), all[:10]...)
	equal(t, "total", r.at("total_count"), 12.0)
	equal(t, "pages", r.at("pages", "total_pages"), 2.0)

	for name, ask := range map[string]func(after string) reply{
		"contacts": func(after string) reply {
			return c.want(200, "GET", "/contacts?per_page=5&starting_after="+after, "")
		},
		"company": func(after string) reply {
			return as[api.CompanyAttachedContacts](c.want(200, "GET", "/companies/"+company+"/contacts?per_page=5&starting_after="+after, ""))
		},
		"search": func(after string) reply {
			return c.want(200, "POST", "/contacts/search", fmt.Sprintf(`{"query":{"field":"role","operator":"=","value":"user"},"pagination":{"per_page":5,"starting_after":%q}}`, after))
		},
	} {
		var got []string
		after := ""
		for page := 1.0; ; page++ {
			r := ask(after)
			got = append(got, r.ids("data")...)
			equal(t, name+" page", r.at("pages", "page"), page)
			if r.at("pages").(map[string]any)["next"] == nil {
				break
			}
			after = r.at("pages", "next", "starting_after").(string)
		}
		same(t, name, got, all...)
	}
	same(t, "by number", c.want(200, "GET", "/contacts?per_page=5&page=3", "").ids("data"), all[10:]...)
	same(t, "past the end", c.want(200, "GET", "/contacts?page=9", "").ids("data"))
	for _, query := range []string{"per_page=0", "per_page=151", "per_page=x", "starting_after=x", "page=0", "page=2&starting_after=3", "sort=name"} {
		c.want(400, "GET", "/contacts?"+query, "")
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	rosa := c.contact(`{"email":"rosa@example.com","name":"Rosa 100%","external_id":"C-1","owner_id":1,"signed_up_at":1577869200,"unsubscribed_from_emails":true}`)
	noa := c.contact(`{"email":"noa@shop.example","name":"noa","owner_id":2,"signed_up_at":1577923199}`)
	lead := c.contact(`{"role":"lead","signed_up_at":1577923200}`)

	for query, want := range map[string][]string{
		`{"field":"email","operator":"=","value":"ROSA@example.com"}`:      {rosa},
		`{"field":"external_id","operator":"=","value":"c-1"}`:             {rosa},
		`{"field":"id","operator":"=","value":"` + noa + `"}`:              {noa},
		`{"field":"name","operator":"!=","value":"NOA"}`:                   {lead, rosa},
		`{"field":"name","operator":"=","value":null}`:                     {lead},
		`{"field":"name","operator":"!=","value":null}`:                    {noa, rosa},
		`{"field":"name","operator":"IN","value":["noa","x"]}`:             {noa},
		`{"field":"name","operator":"NIN","value":["noa","x"]}`:            {lead, rosa},
		`{"field":"name","operator":"IN","value":[]}`:                      {},
		`{"field":"name","operator":"~","value":"0%"}`:                     {rosa},
		`{"field":"name","operator":"~","value":"o_"}`:                     {},
		`{"field":"name","operator":"!~","value":"OA"}`:                    {lead, rosa},
		`{"field":"name","operator":"^","value":"ro"}`:                     {rosa},
		`{"field":"name","operator":"$","value":"A"}`:                      {noa},
		`{"field":"email_domain","operator":"=","value":"shop.example"}`:   {noa},
		`{"field":"owner_id","operator":">","value":1}`:                    {noa},
		`{"field":"owner_id","operator":"<=","value":"1"}`:                 {rosa},
		`{"field":"owner_id","operator":"IN","value":[1,2]}`:               {noa, rosa},
		`{"field":"unsubscribed_from_emails","operator":"=","value":true}`: {rosa},
		`{"field":"role","operator":"=","value":"lead"}`:                   {lead},
		`{"field":"signed_up_at","operator":"=","value":1577836800}`:       {noa, rosa},
		`{"field":"signed_up_at","operator":">","value":1577869200}`:       {lead},
		`{"field":"signed_up_at","operator":"<","value":"1577923200"}`:     {noa, rosa},
		`{"operator":"OR","value":[{"operator":"AND","value":[{"field":"name","operator":"=","value":"noa"},{"field":"owner_id","operator":"=","value":2}]},{"field":"role","operator":"=","value":"lead"}]}`: {lead, noa},
		`{"field":"name","operator":"=","value":"x') OR true --"}`: {},
	} {
		same(t, query, as[api.ContactList](c.want(200, "POST", "/contacts/search", `{"query":`+query+`}`)).ids("data"), want...)
	}

	one := `{"field":"name","operator":"=","value":"x"}`
	group := func(n int, inside string) string {
		return `{"operator":"AND","value":[` + strings.Repeat(inside+",", n-1) + inside + `]}`
	}
	c.want(200, "POST", "/contacts/search", `{"query":`+group(15, group(2, one))+`}`)
	for _, query := range []string{`null`, `{}`, `{"field":"name"}`, `{"field":"browser","operator":"=","value":"x"}`, `{"field":"custom_attributes.x","operator":"=","value":"x"}`,
		`{"field":"tag_id","operator":"=","value":"notanumber"}`, `{"field":"name","operator":"==","value":"x"}`, `{"field":"name","operator":"=","value":5}`, `{"field":"name","operator":"IN","value":"x"}`,
		`{"field":"name","operator":"IN","value":[null]}`, `{"field":"name","operator":">","value":"x"}`, `{"field":"owner_id","operator":"~","value":1}`, `{"field":"owner_id","operator":"=","value":"x"}`,
		`{"field":"unsubscribed_from_emails","operator":"=","value":"yes"}`, `{"field":"created_at","operator":">=","value":1}`, `{"field":"created_at","operator":"!=","value":1}`,
		`{"field":"created_at","operator":"=","value":"today"}`, `{"operator":"AND","value":[]}`, `{"operator":"AND","value":"x"}`, `{"operator":"AND","field":"name","value":[` + one + `]}`,
		group(16, one), group(1, group(1, group(1, one)))} {
		as[api.ErrorList](c.want(400, "POST", "/contacts/search", `{"query":`+query+`}`))
	}
	c.want(400, "POST", "/contacts/search", `{"query":`+one+`,"pagination":{"per_page":151}}`)
	c.want(400, "POST", "/contacts/search", `{"query":`+one+`,"pagination":{"starting_after":"x"}}`)
}

func TestCompanies(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	r := as[api.Company](c.want(200, "POST", "/companies", `{"company_id":"hill","name":"Hill Couriers","plan":"Gold","size":12,"website":"https://hill.example","monthly_spend":50,"remote_created_at":1374138000}`))
	hill := r.at("id").(string)
	equal(t, "plan", r.at("plan", "name"), "Gold")
	r = as[api.Company](c.want(200, "POST", "/companies", `{"company_id":"hill","size":13}`))
	equal(t, "the same one", r.at("id"), hill)
	equal(t, "name stays", r.at("name"), "Hill Couriers")
	equal(t, "size", r.at("size"), 13.0)
	equal(t, "industry", c.want(200, "PUT", "/companies/"+hill, `{"industry":"Post"}`).at("industry"), "Post")
	for _, body := range []string{`{}`, `{"company_id":""}`, `{"company_id":"x","size":-1}`, `{"company_id":"x","website":"javascript:alert(1)"}`, `{"company_id":"x","custom_attributes":{"a":"b"}}`, `{"test":"invalid"}`} {
		c.want(400, "POST", "/companies", body)
	}
	c.want(404, "GET", "/companies?company_id=x", "") // the refused ones left nothing
	c.want(400, "PUT", "/companies/"+hill, `{"company_id":"other"}`)
	equal(t, "at once", atOnce(8, func() int { return c.status("POST", "/companies", `{"company_id":"many"}`) })[200], 8)

	// The compatible API only lists companies with users. The app has all.
	lead, user := c.contact(`{"role":"lead"}`), c.contact(`{"external_id":"c-1"}`)
	c.attach(lead, hill)
	same(t, "list", as[api.CompanyList](c.want(200, "POST", "/companies/list", "")).ids("data"))
	equal(t, "app", len(as[api.FoundCompanies](c.want(200, "GET", "/api/greetwell/1/companies", "")).at("companies").([]any)), 2)
	c.attach(user, hill)
	c.attach(user, hill)
	r = c.want(200, "GET", "/companies/"+hill, "")
	equal(t, "users", r.at("user_count"), 1.0)
	same(t, "list", c.want(200, "GET", "/companies", "").ids("data"), hill)
	same(t, "by name", c.want(200, "GET", "/companies?name=hill+couriers", "").ids("data"), hill)
	same(t, "contacts", c.want(200, "GET", "/companies/"+hill+"/contacts", "").ids("data"), user, lead)

	river := c.company("river")
	c.attach(user, river)
	same(t, "oldest first", c.want(200, "POST", "/companies/list?order=asc&per_page=1", "").ids("data"), hill)
	r = as[api.CompanyList](c.want(200, "POST", "/companies/list?per_page=1", ""))
	same(t, "newest first", r.ids("data"), river)
	same(t, "after it", c.want(200, "POST", "/companies/list?per_page=1&starting_after="+r.at("pages", "next", "starting_after").(string), "").ids("data"), hill)
	r = as[api.ContactAttachedCompanies](c.want(200, "GET", "/contacts/"+user+"/companies?per_page=1", ""))
	same(t, "of the contact", r.ids("companies"), river)
	next := strings.TrimPrefix(r.at("pages", "next").(string), s.url)
	same(t, "next address", c.want(200, "GET", next, "").ids("companies"), hill)

	r = as[api.CompanyScroll](c.want(200, "GET", "/companies/scroll", ""))
	same(t, "scroll", r.ids("data"), river, hill)
	same(t, "end", c.want(200, "GET", "/companies/scroll?scroll_param="+r.at("scroll_param").(string), "").ids("data"))
	for _, path := range []string{"/companies?tag_id=abc", "/companies?name=a&company_id=b", "/companies/scroll?scroll_param=x"} {
		c.want(400, "GET", path, "")
	}

	equal(t, "code", c.want(400, "POST", "/contacts/"+user+"/companies", `{}`).at("errors", 0, "code"), "parameter_not_found")
	equal(t, "code", c.want(404, "POST", "/contacts/"+user+"/companies", `{"id":"123"}`).at("errors", 0, "code"), "company_not_found")
	as[api.Company](c.want(200, "DELETE", "/contacts/"+user+"/companies/"+river, ""))
	c.want(404, "DELETE", "/contacts/"+user+"/companies/"+river, "")

	c.want(403, "DELETE", "/companies/"+hill, "")
	equal(t, "deleted", as[api.DeletedCompanyObject](ada.want(200, "DELETE", "/companies/"+hill, "")).at("deleted"), true)
	c.want(404, "GET", "/companies/"+hill, "")
	equal(t, "detached", c.want(200, "GET", "/contacts/"+user, "").at("companies", "total_count"), 0.0)

	if _, err := s.db.Exec(t.Context(), `WITH n AS (INSERT INTO companies (id, company_id) SELECT lpad(to_hex(i), 24, '0'), 'n' || i FROM generate_series(1, 1000) i RETURNING id)
		INSERT INTO contact_companies SELECT $1, id FROM n`, user); err != nil {
		t.Fatal(err)
	}
	equal(t, "code", c.want(400, "POST", "/contacts/"+user+"/companies", fmt.Sprintf(`{"id":%q}`, river)).at("errors", 0, "code"), "contact_company_limit_exceeded")
}

func TestNotes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mei, ada := s.signIn("mei@example.com"), s.signIn("ada@example.com")
	id := mei.contact(`{"email":"rosa@example.com"}`)
	path := "/contacts/" + id + "/notes"
	for body, want := range map[string]string{
		"Hello":                       "<p>Hello</p>",
		"<p>One</p><p>Two<br>3</p>":   "<p>One</p><p>Two<br>3</p>",
		"a < b & c":                   "<p>a &lt; b &amp; c</p>",
		"&lt;img src=x onerror=a()>":  "<p>&lt;img src=x onerror=a()&gt;</p>",
		"<script>steal()</script>Hi":  "<p>Hi</p>",
		"<b onclick=x>Bold</b>\nline": "<p>Bold<br>line</p>",
	} {
		text, _ := json.Marshal(body)
		r := as[api.Note](mei.want(200, "POST", path, `{"body":`+string(text)+`}`))
		equal(t, body, r.at("body"), want)
		equal(t, "author", r.at("author", "name"), "Mei Tanaka")
		equal(t, "by id", mei.want(200, "GET", "/notes/"+r.at("id").(string), "").at("body"), want)
	}
	equal(t, "notes", as[api.NoteList](mei.want(200, "GET", path+"?per_page=2", "")).at("total_count"), 6.0)

	// Only administrators write for someone else.
	equal(t, "own number", mei.want(200, "POST", path, `{"body":"x","admin_id":"2"}`).at("author", "id"), "2")
	mei.want(403, "POST", path, `{"body":"x","admin_id":1}`)
	equal(t, "for Mei", ada.want(200, "POST", path, `{"body":"x","admin_id":2}`).at("author", "id"), "2")
	ada.want(404, "POST", path, `{"body":"x","admin_id":99}`)
	ada.want(404, "POST", path, `{"body":"x","admin_id":1.5}`)
	for _, body := range []string{`{}`, `{"body":" <p></p> "}`, `{"body":"x","admin_id":true}`, `{"body":"` + strings.Repeat("x", 10_001) + `"}`} {
		mei.want(400, "POST", path, body)
	}
	for _, path := range []string{"/notes/999", "/notes/x"} {
		mei.want(404, "GET", path, "")
	}
	ada.want(200, "DELETE", "/contacts/"+id, "")
	mei.want(404, "GET", "/notes/1", "")
}

func TestAdmins(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	same(t, "admins", as[api.AdminList](c.want(200, "GET", "/admins?display_avatar=true", "")).ids("admins"), "1", "2")
	if _, err := s.db.Exec(t.Context(), "UPDATE users SET active = false WHERE number = 1"); err != nil {
		t.Fatal(err)
	}
	same(t, "active ones", c.want(200, "GET", "/admins", "").ids("admins"), "2")
	c.want(400, "POST", "/contacts", `{"email":"a@example.com","owner_id":1}`)
}

func TestFindInTheApp(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	rosa := c.contact(`{"email":"rosa@example.com","name":"Rosa Almeida","phone":"+1 555"}`)
	lead := c.contact(`{"role":"lead","name":"Rosa 50%"}`)
	old := c.contact(`{"email":"old@example.com"}`)
	c.want(200, "POST", "/contacts/"+old+"/archive", "")
	const path = "/api/greetwell/1/contacts"
	for query, want := range map[string][]string{
		"":                   {lead, rosa},
		"?view=users":        {rosa},
		"?view=leads":        {lead},
		"?view=archived":     {old},
		"?q=ROSA":            {lead, rosa},
		"?q=almeida+example": {rosa},
		"?q=%25":             {lead},
		"?q=555&view=leads":  {},
	} {
		same(t, query, as[api.FoundContacts](c.want(200, "GET", path+query, "")).ids("contacts"), want...)
	}
	wrong := base64.RawURLEncoding.EncodeToString([]byte(`{"s":"other","i":1}`))
	for _, query := range []string{"?view=all", "?cursor=x", "?cursor=" + wrong, "?q=" + strings.Repeat("x", 201)} {
		equal(t, "own form", c.want(400, "GET", path+query, "").at("error", "message") != nil, true)
	}
	if _, err := s.db.Exec(t.Context(), "INSERT INTO contacts (id, role) SELECT lpad(to_hex(i), 24, '0'), 'lead' FROM generate_series(1, 150) i"); err != nil {
		t.Fatal(err)
	}
	r := c.want(200, "GET", path+"?view=leads", "")
	equal(t, "first part", len(r.ids("contacts")), 100)
	r = c.want(200, "GET", r.at("next").(string), "")
	equal(t, "second part", len(r.ids("contacts")), 51)
	equal(t, "end", r.at("next"), nil)

	const companies = "/api/greetwell/1/companies"
	hill := as[api.CompanySummary](c.want(201, "POST", companies, `{"name":"Hill","companyId":"hill","size":3}`)).at("id").(string)
	c.want(409, "POST", companies, `{"name":"Other","companyId":"hill"}`)
	equal(t, "unchanged", c.want(200, "GET", "/companies/"+hill, "").at("name"), "Hill")
	made := c.want(201, "POST", companies, `{"name":"River"}`)
	equal(t, "made up", made.at("companyId"), made.at("id"))
	c.want(400, "POST", companies, `{"companyId":"x"}`)
	same(t, "companies", c.want(200, "GET", companies+"?q=hil", "").ids("companies"), hill)
}

// What changes says when.
func TestUpdatedAt(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	c := s.signIn("mei@example.com")
	id := c.contact(`{"email":"rosa@example.com"}`)
	if _, err := s.db.Exec(t.Context(), "UPDATE contacts SET created_at = 'epoch', updated_at = 'epoch'"); err != nil {
		t.Fatal(err)
	}
	r := c.want(200, "PUT", "/contacts/"+id, `{"name":"Rosa"}`)
	equal(t, "created", r.at("created_at"), 0.0)
	if at := time.Unix(int64(r.at("updated_at").(float64)), 0); time.Since(at) > time.Minute {
		t.Errorf("updated at %v", at)
	}
}
