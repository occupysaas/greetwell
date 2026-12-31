package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/occupysaas/greetwell/internal/api"
)

func TestC2DataAttributes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")

	// Built-in attributes returned; non-admin cannot create or update definitions.
	list := as[api.DataAttributeList](mei.want(200, "GET", "/data_attributes?model=contact", ""))
	if len(list.at("data").([]any)) == 0 {
		t.Fatal("expected built-in contact data attributes")
	}
	mei.want(403, "POST", "/data_attributes", `{"name":"tier","model":"contact","data_type":"string"}`)

	// Create custom attributes across contact, company, and conversation.
	tier := as[api.DataAttribute](ada.want(200, "POST", "/data_attributes",
		`{"name":"tier","model":"contact","data_type":"options","options":[{"value":"gold"},{"value":"silver"}],"description":"Customer tier"}`))
	tierID := fmt.Sprintf("%.0f", tier.at("id").(float64))
	equal(t, "full_name", tier.at("full_name"), "custom_attributes.tier")
	equal(t, "custom", tier.at("custom"), true)

	ada.want(200, "POST", "/data_attributes", `{"name":"seats","model":"contact","data_type":"integer"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"score","model":"contact","data_type":"float"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"vip","model":"contact","data_type":"boolean"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"renew_at","model":"contact","data_type":"date"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"region","model":"company","data_type":"string"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"topic","model":"conversation","data_type":"string"}`)

	// Duplicate, built-in collision, invalid name, invalid options rejected.
	ada.want(409, "POST", "/data_attributes", `{"name":"TIER","model":"contact","data_type":"string"}`)
	for _, bad := range []string{
		`{"name":"email","model":"contact","data_type":"string"}`,
		`{"name":"bad name!","model":"contact","data_type":"string"}`,
		`{"name":"x","model":"contact","data_type":"options"}`,
		`{"name":"x","model":"contact","data_type":"integer","options":[{"value":"1"}]}`,
		`{"name":"x","model":"widget","data_type":"string"}`,
	} {
		ada.want(400, "POST", "/data_attributes", bad)
	}

	// Typed validation on contacts, companies, and conversations.
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa","custom_attributes":{"tier":"gold","seats":12,"score":4.5,"vip":true,"renew_at":1700000000}}`)
	shown := as[api.Contact](mei.want(200, "GET", "/contacts/"+rosa, ""))
	equal(t, "tier", shown.at("custom_attributes", "tier"), "gold")
	equal(t, "seats", shown.at("custom_attributes", "seats"), 12.0)
	equal(t, "score", shown.at("custom_attributes", "score"), 4.5)
	equal(t, "vip", shown.at("custom_attributes", "vip"), true)
	equal(t, "renew_at", shown.at("custom_attributes", "renew_at"), 1700000000.0)

	// Invalid types / unknown keys rejected; null removes a key while keeping others.
	for _, bad := range []string{
		`{"custom_attributes":{"unknown":"x"}}`,
		`{"custom_attributes":{"tier":"bronze"}}`,
		`{"custom_attributes":{"seats":"twelve"}}`,
		`{"custom_attributes":{"seats":1.5}}`,
		`{"custom_attributes":{"score":"high"}}`,
		`{"custom_attributes":{"vip":"yes"}}`,
		`{"custom_attributes":{"renew_at":-5}}`,
	} {
		mei.want(400, "PUT", "/contacts/"+rosa, bad)
	}
	updated := as[api.Contact](mei.want(200, "PUT", "/contacts/"+rosa, `{"custom_attributes":{"vip":null,"seats":25}}`))
	equal(t, "vip removed", updated.at("custom_attributes", "vip"), nil)
	equal(t, "seats updated", updated.at("custom_attributes", "seats"), 25.0)
	equal(t, "tier preserved", updated.at("custom_attributes", "tier"), "gold")

	// Lead -> User merge carries missing custom_attributes and preserves user's own values.
	lead := ada.contact(`{"role":"lead","email":"rosa@example.com","custom_attributes":{"tier":"silver","vip":true}}`)
	merged := as[api.Contact](mei.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa)))
	equal(t, "user tier kept", merged.at("custom_attributes", "tier"), "gold")
	equal(t, "lead vip filled", merged.at("custom_attributes", "vip"), true)

	// Company and conversation custom attributes.
	co := as[api.Company](mei.want(200, "POST", "/companies", `{"company_id":"acme","name":"Acme","custom_attributes":{"region":"EMEA"}}`))
	equal(t, "company region", co.at("custom_attributes", "region"), "EMEA")
	cid := ada.begin(rosa, "Billing help")
	conv := as[api.Conversation](mei.want(200, "PUT", "/conversations/"+cid, `{"custom_attributes":{"topic":"billing"}}`))
	equal(t, "conv topic", conv.at("custom_attributes", "topic"), "billing")
	mei.want(400, "PUT", "/conversations/"+cid, `{"custom_attributes":{"nope":"x"}}`)

	// Archiving an attribute hides it from default list and refuses new writes to it.
	mei.want(403, "PUT", "/data_attributes/"+tierID, `{"archived":true}`)
	ada.want(200, "PUT", "/data_attributes/"+tierID, `{"archived":true,"description":"Retired"}`)
	mei.want(400, "PUT", "/contacts/"+rosa, `{"custom_attributes":{"tier":"silver"}}`)
	activeAttrs := ada.want(200, "GET", "/data_attributes?model=contact", "").at("data").([]any)
	for _, item := range activeAttrs {
		if item.(map[string]any)["name"] == "tier" {
			t.Fatal("archived attribute must not appear when include_archived is false")
		}
	}
	withArchived := ada.want(200, "GET", "/data_attributes?model=contact&include_archived=true", "").at("data").([]any)
	foundArchived := false
	for _, item := range withArchived {
		m := item.(map[string]any)
		if m["name"] == "tier" && m["archived"] == true {
			foundArchived = true
		}
	}
	if !foundArchived {
		t.Fatal("archived attribute missing when include_archived=true")
	}

	// Search contacts and conversations by custom attributes (including float & integer).
	foundContacts := mei.want(200, "POST", "/contacts/search",
		`{"query":{"operator":"AND","value":[{"field":"custom_attributes.seats","operator":">","value":20},{"field":"custom_attributes.score","operator":">=","value":4.5}]}}`)
	same(t, "contact attr search", foundContacts.ids("data"), rosa)
	foundConvs := mei.want(200, "POST", "/conversations/search",
		`{"query":{"field":"custom_attributes.topic","operator":"=","value":"BILLING"}}`)
	same(t, "conv attr search", foundConvs.ids("conversations"), cid)
}

func TestC2TagsAndSegments(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")

	ada.want(200, "POST", "/data_attributes", `{"name":"tier","model":"contact","data_type":"string"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"region","model":"company","data_type":"string"}`)

	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa","role":"user","custom_attributes":{"tier":"gold"}}`)
	noa := ada.contact(`{"email":"noa@example.com","name":"Noa","role":"lead","custom_attributes":{"tier":"silver"}}`)
	acme := as[api.Company](ada.want(200, "POST", "/companies", `{"company_id":"acme","name":"Acme","custom_attributes":{"region":"EU"}}`)).at("id").(string)
	hill := as[api.Company](ada.want(200, "POST", "/companies", `{"company_id":"hill","name":"Hill","custom_attributes":{"region":"US"}}`)).at("id").(string)
	ada.attach(rosa, acme)

	// Create, find, list, rename, attach/detach tags.
	vip := as[api.TagBasic](mei.want(200, "POST", "/tags", `{"name":"VIP"}`)).at("id").(string)
	eu := as[api.TagBasic](ada.want(200, "POST", "/tags", `{"name":"EU"}`)).at("id").(string)
	equal(t, "findTag", as[api.TagBasic](mei.want(200, "GET", "/tags/"+vip, "")).at("name"), "VIP")
	equal(t, "listTags count", len(as[api.TagList](mei.want(200, "GET", "/tags", "")).at("data").([]any)), 2)

	// Non-admin cannot rename or delete a tag.
	mei.want(403, "POST", "/tags", fmt.Sprintf(`{"id":%q,"name":"Renamed"}`, vip))
	mei.want(403, "DELETE", "/tags/"+vip, "")
	ada.want(200, "POST", "/tags", fmt.Sprintf(`{"id":%q,"name":"Priority VIP"}`, vip))
	equal(t, "renamed", mei.want(200, "GET", "/tags/"+vip, "").at("name"), "Priority VIP")

	// Attach/detach contact tag + bulk tag users + tag/untag companies.
	as[api.Tag](mei.want(200, "POST", "/contacts/"+rosa+"/tags", fmt.Sprintf(`{"id":%q}`, vip)))
	ctags := as[api.TagList](mei.want(200, "GET", "/contacts/"+rosa+"/tags", ""))
	same(t, "contact tags", ctags.ids("data"), vip)
	equal(t, "contact embedded tags total", mei.want(200, "GET", "/contacts/"+rosa, "").at("tags", "total_count"), 1.0)

	// GDPR contact export includes customAttributes and tags.
	exported := ada.export(rosa, "")
	var exportedContact struct {
		CustomAttributes map[string]any `json:"customAttributes"`
		Tags             []string       `json:"tags"`
	}
	if err := json.Unmarshal([]byte(exported["contact.json"]), &exportedContact); err != nil {
		t.Fatal(err)
	}
	equal(t, "export customAttributes.tier", exportedContact.CustomAttributes["tier"], "gold")
	same(t, "export tags", exportedContact.Tags, "Priority VIP")

	// Bulk tag companies via POST /tags and filter GET /companies?tag_id=...
	mei.want(200, "POST", "/tags", fmt.Sprintf(`{"name":"EU","companies":[{"id":%q}]}`, acme))
	same(t, "companies by tag_id", mei.want(200, "GET", "/companies?tag_id="+eu, "").ids("data"), acme)
	same(t, "app companies by tag", mei.want(200, "GET", "/api/greetwell/1/companies?tag="+eu, "").ids("companies"), acme)
	mei.want(200, "POST", "/tags", fmt.Sprintf(`{"name":"EU","companies":[{"id":%q,"untag":true}]}`, acme))
	same(t, "companies after untag", mei.want(200, "GET", "/companies?tag_id="+eu, "").ids("data"))
	mei.want(200, "POST", "/tags", fmt.Sprintf(`{"name":"EU","companies":[{"company_id":"acme"}]}`))
	same(t, "companies tagged by company_id", mei.want(200, "GET", "/companies?tag_id="+eu, "").ids("data"), acme)

	// Saved segments: live evaluation + cached counts + invalidation on write.
	goldSeg := mei.want(201, "POST", "/api/greetwell/1/segments", fmt.Sprintf(
		`{"name":"Gold VIPs","model":"contact","personType":"user","query":{"operator":"AND","value":[{"field":"custom_attributes.tier","operator":"=","value":"gold"},{"field":"tag_id","operator":"=","value":%s}]}}`, vip))
	goldSegID := goldSeg.at("id").(string)
	equal(t, "initial cached count", goldSeg.at("count"), 1.0)

	euCoSeg := mei.want(201, "POST", "/api/greetwell/1/segments",
		`{"name":"EU Companies","model":"company","personType":"company","query":{"field":"custom_attributes.region","operator":"=","value":"EU"}}`)
	euCoSegID := euCoSeg.at("id").(string)
	equal(t, "company segment count", euCoSeg.at("count"), 1.0)

	// SQL injection / unknown fields / conversation fields strictly rejected in segment definitions.
	for _, badSeg := range []string{
		`{"name":"BadConv","model":"contact","query":{"field":"conversation_id","operator":"=","value":1}}`,
		`{"name":"BadConv2","model":"contact","query":{"field":"state","operator":"=","value":"open"}}`,
		`{"name":"BadSQL","model":"contact","query":{"field":"name; DROP TABLE contacts--","operator":"=","value":"x"}}`,
		`{"name":"BadCo","model":"company","query":{"field":"conversations","operator":"=","value":1}}`,
	} {
		mei.want(400, "POST", "/api/greetwell/1/segments", badSeg)
	}

	// Compatible segment endpoints.
	segList := as[api.SegmentList](mei.want(200, "GET", "/segments?include_count=true", ""))
	if len(segList.at("segments").([]any)) != 2 {
		t.Fatalf("expected 2 segments, got %v", segList.at("segments"))
	}
	equal(t, "retrieveSegment count", as[api.Segment](mei.want(200, "GET", "/segments/"+goldSegID, "")).at("count"), 1.0)
	same(t, "contact segments for rosa", as[api.ContactSegments](mei.want(200, "GET", "/contacts/"+rosa+"/segments", "")).ids("data"), goldSegID)
	same(t, "contact segments for noa", as[api.ContactSegments](mei.want(200, "GET", "/contacts/"+noa+"/segments", "")).ids("data"))
	same(t, "company segments for acme", as[api.CompanyAttachedSegments](mei.want(200, "GET", "/companies/"+acme+"/segments", "")).ids("data"), euCoSegID)
	same(t, "company segments for hill", as[api.CompanyAttachedSegments](mei.want(200, "GET", "/companies/"+hill+"/segments", "")).ids("data"))

	// Search & list filters by segment_id and tag_id.
	same(t, "searchContacts by segment_id", mei.want(200, "POST", "/contacts/search",
		fmt.Sprintf(`{"query":{"field":"segment_id","operator":"=","value":%q}}`, goldSegID)).ids("data"), rosa)
	same(t, "appContacts by segment", mei.want(200, "GET", "/api/greetwell/1/contacts?segment="+goldSegID, "").ids("contacts"), rosa)
	same(t, "appContacts by tag", mei.want(200, "GET", "/api/greetwell/1/contacts?tag="+vip, "").ids("contacts"), rosa)
	same(t, "companies by segment_id", mei.want(200, "GET", "/companies?segment_id="+euCoSegID, "").ids("data"), acme)
	same(t, "appCompanies by segment", mei.want(200, "GET", "/api/greetwell/1/companies?segment="+euCoSegID, "").ids("companies"), acme)

	// Detaching tag invalidates cached segment count immediately (1 -> 0).
	as[api.Tag](mei.want(200, "DELETE", "/contacts/"+rosa+"/tags/"+vip, ""))
	equal(t, "segment count after detach", mei.want(200, "GET", "/segments/"+goldSegID, "").at("count"), 0.0)
	same(t, "contact segments after detach", mei.want(200, "GET", "/contacts/"+rosa+"/segments", "").ids("data"))

	// Updating & deleting segment + deleting tag.
	mei.want(200, "PUT", "/api/greetwell/1/segments/"+goldSegID,
		`{"name":"All Gold","model":"contact","personType":"contact","query":{"field":"custom_attributes.tier","operator":"=","value":"gold"}}`)
	equal(t, "segment count after update", mei.want(200, "GET", "/segments/"+goldSegID, "").at("count"), 1.0)
	mei.want(204, "DELETE", "/api/greetwell/1/segments/"+goldSegID, "")
	mei.want(404, "GET", "/segments/"+goldSegID, "")
	ada.want(200, "DELETE", "/tags/"+vip, "")
	mei.want(404, "GET", "/tags/"+vip, "")
}

// TestC2OwnRoleNeverSeesHiddenConversationCountsOrTags verifies Thomas Meadows's
// #8240973680 security invariant: counts and tag lists MUST NEVER reveal conversations
// that a restricted role ("own") cannot see.
func TestC2OwnRoleNeverSeesHiddenConversationCountsOrTags(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")

	// Give Mei a role that sees ONLY her own (and unassigned) conversations, plus contacts.
	s.role(ada, "own", "write_conversations", "see_contacts", "write_contacts")

	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa"}`)
	mine := ada.begin(rosa, "Mei's conversation")
	hidden := ada.begin(rosa, "Ada's private escalation")
	ada.talk(200, mine, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"2"}`)
	ada.talk(200, hidden, "parts", `{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"1"}`)

	// Create two tags: "shared" attached to BOTH conversations, "secret" attached ONLY to hidden.
	sharedTag := ada.want(200, "POST", "/tags", `{"name":"shared"}`).at("id").(string)
	secretTag := ada.want(200, "POST", "/tags", `{"name":"secret"}`).at("id").(string)

	as[api.Tag](ada.want(200, "POST", "/conversations/"+mine+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"1"}`, sharedTag)))
	as[api.Tag](ada.want(200, "POST", "/conversations/"+hidden+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"1"}`, sharedTag)))
	as[api.Tag](ada.want(200, "POST", "/conversations/"+hidden+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"1"}`, secretTag)))

	// 1. /api/greetwell/1/tags counts: Ada sees 2 for shared & 1 for secret; Mei MUST see 1 for shared & 0 for secret.
	tagCount := func(c *client, tagID string) float64 {
		t.Helper()
		for _, raw := range c.want(200, "GET", "/api/greetwell/1/tags", "").at("tags").([]any) {
			m := raw.(map[string]any)
			if m["id"] == tagID {
				return m["conversations"].(float64)
			}
		}
		t.Fatalf("tag %s missing", tagID)
		return -1
	}
	equal(t, "ada shared tag conv count", tagCount(ada, sharedTag), 2.0)
	equal(t, "ada secret tag conv count", tagCount(ada, secretTag), 1.0)
	equal(t, "mei shared tag conv count (hides Ada's)", tagCount(mei, sharedTag), 1.0)
	equal(t, "mei secret tag conv count (must be 0)", tagCount(mei, secretTag), 0.0)

	// 2. /api/greetwell/1/inbox-views tag open counts: Ada sees 2 & 1; Mei MUST see 1 & 0.
	inboxTagCount := func(c *client, tagID string) float64 {
		t.Helper()
		for _, raw := range c.want(200, "GET", "/api/greetwell/1/inbox-views", "").at("tags").([]any) {
			m := raw.(map[string]any)
			if m["id"] == tagID {
				return m["open"].(float64)
			}
		}
		t.Fatalf("inbox view tag %s missing", tagID)
		return -1
	}
	equal(t, "ada inbox view shared count", inboxTagCount(ada, sharedTag), 2.0)
	equal(t, "ada inbox view secret count", inboxTagCount(ada, secretTag), 1.0)
	equal(t, "mei inbox view shared count", inboxTagCount(mei, sharedTag), 1.0)
	equal(t, "mei inbox view secret count", inboxTagCount(mei, secretTag), 0.0)

	// 3. Filtering inbox and POST /conversations/search by tag MUST NEVER leak hidden conversation.
	same(t, "mei inbox by shared tag", mei.want(200, "GET", "/api/greetwell/1/inbox?state=open&assignee=any&tag="+sharedTag, "").ids("conversations"), mine)
	same(t, "mei inbox by secret tag", mei.want(200, "GET", "/api/greetwell/1/inbox?state=open&assignee=any&tag="+secretTag, "").ids("conversations"))
	same(t, "mei search by shared tag", mei.want(200, "POST", "/conversations/search",
		fmt.Sprintf(`{"query":{"field":"tag_ids","operator":"=","value":%s}}`, sharedTag)).ids("conversations"), mine)
	same(t, "mei search by secret tag", mei.want(200, "POST", "/conversations/search",
		fmt.Sprintf(`{"query":{"field":"tag_ids","operator":"=","value":%s}}`, secretTag)).ids("conversations"))

	// 4. Mei cannot attach/detach tags on the hidden conversation (404, indistinguishable from missing).
	mei.want(404, "POST", "/conversations/"+hidden+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"2"}`, sharedTag))
	mei.want(404, "DELETE", "/conversations/"+hidden+"/tags/"+secretTag, `{"admin_id":"2"}`)

	// 5. Mei CAN attach & detach tags on her own conversation.
	as[api.Tag](mei.want(200, "POST", "/conversations/"+mine+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"2"}`, secretTag)))
	equal(t, "mei secret count after tagging own", tagCount(mei, secretTag), 1.0)
	as[api.Tag](mei.want(200, "DELETE", "/conversations/"+mine+"/tags/"+secretTag, `{"admin_id":"2"}`))
	equal(t, "mei secret count after detaching own", tagCount(mei, secretTag), 0.0)

	// 6. Role with conversations="none" and see_contacts sees 0 conversation counts and 403 on conversation tag ops.
	s.role(ada, "none", "see_contacts")
	equal(t, "no-conv role shared count", tagCount(mei, sharedTag), 0.0)
	mei.want(403, "POST", "/conversations/"+mine+"/tags", fmt.Sprintf(`{"id":%q,"admin_id":"2"}`, sharedTag))
	mei.want(403, "GET", "/data_attributes?model=conversation", "")

	// 7. Role with conversations="all" and NO see_contacts sees 0 contact/company counts and 403 on segments/contact-tags.
	s.role(ada, "all", "write_conversations")
	mei.want(403, "GET", "/segments", "")
	mei.want(403, "GET", "/contacts/"+rosa+"/tags", "")
	mei.want(403, "GET", "/data_attributes?model=contact", "")
	for _, raw := range mei.want(200, "GET", "/api/greetwell/1/tags", "").at("tags").([]any) {
		m := raw.(map[string]any)
		if m["contacts"].(float64) != 0 || m["companies"].(float64) != 0 {
			t.Fatalf("role without see_contacts saw contact/company counts: %v", m)
		}
	}
	if !strings.Contains(fmt.Sprint(mei.want(200, "GET", "/conversations/"+mine, "").at("tags", "tags")), "shared") {
		t.Fatal("expected shared tag on conversation")
	}
}

// The largest whole number stays exact when something else changes, and can still be searched.
func TestLargeNumbersInAttributes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	ada.want(200, "POST", "/data_attributes", `{"name":"points","model":"contact","data_type":"integer"}`)
	ada.want(200, "POST", "/data_attributes", `{"name":"note","model":"contact","data_type":"string"}`)
	id := ada.want(200, "POST", "/contacts", `{"email":"rosa@example.com","custom_attributes":{"points":9223372036854775807}}`).at("id").(string)
	ada.want(200, "PUT", "/contacts/"+id, `{"custom_attributes":{"note":"x"}}`)
	found := ada.want(200, "POST", "/contacts/search", `{"query":{"field":"custom_attributes.points","operator":"=","value":9223372036854775807}}`)
	equal(t, "found", found.at("total_count"), float64(1))
}

// A segment can have as many levels as a search, also when it is a part of one.
func TestSearchByDeepSegment(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.want(200, "POST", "/contacts", `{"role":"user","external_id":"r","name":"Rosa","email":"rosa@example.com"}`).at("id").(string)
	ada.want(200, "POST", "/contacts", `{"role":"lead","name":"Rosa too"}`)
	deep := `{"operator":"AND","value":[{"operator":"OR","value":[{"field":"name","operator":"~","value":"Rosa"},{"field":"name","operator":"=","value":"Tom"}]}]}`
	id := ada.want(201, "POST", "/api/greetwell/1/segments", `{"name":"Deep","model":"contact","personType":"user","query":`+deep+`}`).at("id").(string)
	one := fmt.Sprintf(`{"field":"segment_id","operator":"=","value":%q}`, id)
	for _, query := range []string{one, `{"operator":"OR","value":[{"operator":"AND","value":[` + one + `,{"field":"name","operator":"~","value":"Rosa"}]}]}`} {
		found := ada.want(200, "POST", "/contacts/search", `{"query":`+query+`}`)
		equal(t, "count", found.at("total_count"), float64(1))
		equal(t, "who", found.at("data", 0, "id"), rosa)
	}
	ada.want(404, "POST", "/contacts/search", `{"query":{"field":"segment_id","operator":"=","value":"000000000000000000000000"}}`)
	ada.want(400, "POST", "/contacts/search", fmt.Sprintf(`{"query":{"field":"segment_id","operator":"!=","value":%q}}`, id))
	// A segment can't use another one.
	ada.want(400, "POST", "/api/greetwell/1/segments", `{"name":"Loop","model":"contact","query":`+one+`}`)
}

// The app sends custom attributes with a new company, and hears which one is wrong.
func TestNewCompanyWithAttributes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	ada.want(200, "POST", "/data_attributes", `{"name":"seats","model":"company","data_type":"integer"}`)
	const companies = "/api/greetwell/1/companies"
	id := ada.want(201, "POST", companies, `{"name":"Lake Cargo","customAttributes":{"seats":12}}`).at("id").(string)
	equal(t, "seats", ada.want(200, "GET", "/companies/"+id, "").at("custom_attributes", "seats"), 12.0)
	plain := ada.want(201, "POST", companies, `{"name":"Hill"}`).at("id").(string)
	equal(t, "none", len(ada.want(200, "GET", "/companies/"+plain, "").at("custom_attributes").(map[string]any)), 0)
	for _, wrong := range []string{`{"seats":"many"}`, `{"doors":1}`, `[1]`} {
		ada.want(400, "POST", companies, `{"name":"Wrong","customAttributes":`+wrong+`}`)
	}
	equal(t, "companies", len(ada.want(200, "GET", companies, "").at("companies").([]any)), 2)
}
