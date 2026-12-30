package server

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
)

const findPath = "/api/greetwell/1/conversation-search"

type foundList struct {
	Conversations []api.FoundConversation `json:"conversations"`
	Next          *string                 `json:"next"`
}

// find returns the ids that were found, over all pages.
func (c *client) find(q string, more ...string) []string {
	c.site.t.Helper()
	ids := []string{}
	for address := findPath + "?" + strings.Join(append(more, "q="+url.QueryEscape(q)), "&"); ; {
		r := as[foundList](c.want(200, "GET", address, ""))
		ids = append(ids, r.ids("conversations")...)
		next, more := r.at("next").(string)
		if !more {
			return ids
		}
		address = next
	}
}

// piece shows what was found in the first conversation, with [marks].
func (c *client) piece(q string) string {
	c.site.t.Helper()
	r := as[foundList](c.want(200, "GET", findPath+"?q="+url.QueryEscape(q), ""))
	if r.at("conversations", 0, "found") == nil {
		return "nothing"
	}
	out := ""
	for i := range r.at("conversations", 0, "found", "pieces").([]any) {
		text := r.at("conversations", 0, "found", "pieces", i, "text").(string)
		if r.at("conversations", 0, "found", "pieces", i, "marked") == true {
			text = "[" + text + "]"
		}
		out += text
	}
	if r.at("conversations", 0, "found", "note") == true {
		out = "note: " + out
	}
	return out
}

func TestSearchWords(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa.almeida@mail.example","name":"Rosa Müller"}`)
	id := ada.begin(rosa, "My Refund for order #AB-10442 is late. Crème brûlée, Straße, שָׁלוֹם")
	other := ada.begin(ada.contact(`{"email":"x@y.example"}`), "It's 100% & done | or ! not")
	for _, q := range []string{"refund", "REFU", "refund late", "late refund", "10442", "ab-10442", "#AB-10442", "creme brulee", "CRÈME", "strasse", "Straße", "שלום", "שָׁלוֹם",
		"muller", "Müller refund", "rosa", "almeida", "rosa.almeida@mail.example", "mail"} {
		same(t, q, ada.find(q), id)
	}
	for _, q := range []string{"fund", "refund zebra", "refunds", "0442"} {
		same(t, q, ada.find(q))
	}
	// Signs are never part of the query.
	for _, q := range []string{"it's 100%", "'done'", "done & !not", "done | or", "done:*", "(done", `\done`, "done\x00not", "<-> done"} {
		same(t, q, ada.find(q), other)
	}
	for _, q := range []string{"", "  ", "&", "%", "'", strings.Repeat("a", 201), "a b c d e f g h i j k"} {
		ada.want(400, "GET", findPath+"?q="+url.QueryEscape(q), "")
	}
	equal(t, "marks", ada.piece("refu order"), "My [Refund] for [order] #AB-10442 is late. Crème brûlée, Straße, שָׁלוֹם")
	equal(t, "accents", ada.piece("creme שלום"), "My Refund for order #AB-10442 is late. [Crème] brûlée, Straße, [שָׁלוֹם]")
	equal(t, "only a name", ada.piece("müller"), "nothing")
	for _, query := range []string{"state=lost", "assignee=x", "team=me", "from=x", "to=-1", "cursor=x", "sort=due", "cursor=eyJzIjoibmV3ZXN0IiwidiI6IngiLCJpIjoxfQ"} {
		ada.want(400, "GET", findPath+"?q=x&"+query, "")
	}
}

func TestSearchFollowsChanges(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com","name":"Rosa","external_id":"r"}`)
	id := ada.begin(rosa, "apple")
	ada.writes(id, rosa, "banana")
	ada.talk(200, id, "reply", `{"message_type":"note","type":"admin","admin_id":"1","body":"cherry","attachment_files":[{"name":"invoice-77.txt","content_type":"text/plain","data":"eA=="}]}`)
	same(t, "in two messages", ada.find("apple banana cherry"), id)
	equal(t, "a note says so", ada.piece("cher"), "note: [cherry] invoice-77.txt")
	equal(t, "a file", ada.piece("invoice"), "note: cherry [invoice]-77.txt")
	equal(t, "the newest one", ada.piece("apple banana"), "[banana]")
	ada.want(200, "PUT", "/conversations/"+id, `{"title":"Grapes"}`)
	same(t, "title", ada.find("grapes"), id)
	ada.want(200, "PUT", "/conversations/"+id, `{"title":"Melon"}`)
	same(t, "old title", ada.find("grapes"))
	ada.want(200, "PUT", "/contacts/"+rosa, `{"name":"Paula"}`)
	same(t, "new name", ada.find("paula apple"), id)
	same(t, "old name", ada.find("rosa apple"), id) // the address
	ada.want(200, "PUT", "/contacts/"+rosa, `{"email":"p@example.com"}`)
	same(t, "old address", ada.find("rosa"))

	// What is redacted is gone at once, with its files.
	r := ada.want(200, "GET", "/conversations/"+id, "")
	for i := range 2 {
		ada.want(200, "POST", "/conversations/redact", fmt.Sprintf(`{"type":"conversation_part","conversation_id":%q,"conversation_part_id":%q}`, id, r.part(i, "id")))
	}
	for _, q := range []string{"banana", "cherry", "invoice", "77"} {
		same(t, "redacted "+q, ada.find(q))
	}
	same(t, "the rest stays", ada.find("apple melon"), id)

	lead := ada.contact(`{"role":"lead","name":"Quentin"}`)
	theirs := ada.begin(lead, "date")
	ada.want(200, "POST", "/contacts/merge", fmt.Sprintf(`{"from":%q,"into":%q}`, lead, rosa))
	same(t, "merged", ada.find("paula date"), theirs)
	same(t, "name from before", ada.find("quentin"))
	ada.want(200, "DELETE", "/conversations/"+theirs, "")
	same(t, "deleted", ada.find("date"))
	ada.want(200, "DELETE", "/contacts/"+rosa, "")
	same(t, "without the contact", ada.find("apple"))
	var left int
	if err := s.db.QueryRow(t.Context(), "SELECT count(*) FROM conversation_words").Scan(&left); err != nil {
		t.Fatal(err)
	}
	equal(t, "lists left", left, 0)
}

func TestSearchShowsOnlyWhatOneSees(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	desk, shop := ada.team("Desk", `"manual"`, "2"), ada.team("Shop", `"manual"`, "1")
	mine, free, team, hidden := ada.begin(rosa, "secret plum"), ada.begin(rosa, "secret plum"), ada.begin(rosa, "secret plum"), ada.begin(rosa, "secret plum SECRET unique")
	ada.assign(mine, "admin", "2")
	ada.assign(team, "team", desk)
	ada.assign(team, "admin", "1")
	ada.assign(hidden, "team", shop)
	ada.assign(hidden, "admin", "1")
	same(t, "administrator", ada.find("plum"), hidden, team, free, mine)
	for role, want := range map[string][]string{"all": {hidden, team, free, mine}, "team": {team, free, mine}, "own": {free, mine}} {
		s.role(ada, role)
		got := mei.find("plum")
		slices.Sort(got)
		slices.Sort(want)
		same(t, role, got, want...)
		if role != "all" {
			// The same answer as for a word that is nowhere.
			equal(t, role+", hidden", fmt.Sprint(mei.want(200, "GET", findPath+"?q=unique", "").body), fmt.Sprint(mei.want(200, "GET", findPath+"?q=nowhere", "").body))
			same(t, role+", by filter", mei.find("unique", "assignee=1", "team="+shop, "state=open"))
		}
	}
	s.role(ada, "none")
	mei.want(403, "GET", findPath+"?q=plum", "")

	ada.talk(200, free, "parts", shut)
	same(t, "closed", ada.find("plum", "state=closed"), free)
	same(t, "of a person", ada.find("plum", "assignee=2"), mine)
	same(t, "of a team", ada.find("plum", "team="+desk), team)
	now := time.Now().Unix()
	s.exec("UPDATE conversations SET active_at = now() - interval '3 days' WHERE id = $1::text::bigint", mine)
	same(t, "older", ada.find("plum", fmt.Sprint("to=", now-86400)), mine)
	same(t, "between", ada.find("plum", fmt.Sprint("from=", now-86400*4), fmt.Sprint("to=", now-86400*2)), mine)
	equal(t, "newer", len(ada.find("plum", fmt.Sprint("from=", now-86400))), 3)
}

func TestSearchPages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	// Several at the same moment. "often" is above the limit of the two steps, "seldom" below.
	s.exec(`INSERT INTO conversations (delivered_as, state, title, active_at) SELECT 'customer_initiated', 'open', 'often' || CASE WHEN n % 40 = 0 THEN ' seldom' ELSE '' END, now() - n / 7 * interval '1 minute' FROM generate_series(1, 5100) n`)
	for q, want := range map[string]int{"often": 260, "seldom": 127} {
		ids, address := []string{}, findPath+"?q="+q
		for range 6 {
			r := ada.want(200, "GET", address, "")
			ids = append(ids, r.ids("conversations")...)
			next, more := r.at("next").(string)
			if !more {
				break
			}
			address = next
		}
		known := map[string]bool{}
		for _, id := range ids {
			known[id] = true
		}
		equal(t, q+", each once", len(known), len(ids))
		equal(t, q, min(len(ids), 260), want)
		var newest []string
		if err := s.db.QueryRow(t.Context(), "SELECT array_agg(id::text) FROM (SELECT id FROM conversations WHERE title LIKE '%'||$1||'%' ORDER BY active_at DESC, id DESC LIMIT $2) x", q, len(ids)).Scan(&newest); err != nil {
			t.Fatal(err)
		}
		equal(t, q+", in order", slices.Equal(ids, newest), true)
	}
}

func TestSearchAndVeryLongConversations(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	id := ada.begin(rosa, "first")
	s.exec(`INSERT INTO conversation_parts (conversation_id, kind, public, author_type, body_text, state) SELECT $1::text::bigint, 'note', false, 'bot', (SELECT string_agg(md5(p::text || w::text), ' ') FROM generate_series(1, 6000) w), 'open' FROM generate_series(1, 8) p`, id)
	ada.writes(id, rosa, "last")
	same(t, "what came first", ada.find("first"), id)
	ada.want(200, "PUT", "/contacts/"+rosa, `{"name":"Paula"}`)
	same(t, "after building it again", ada.find("first paula"), id)
	var size int
	if err := s.db.QueryRow(t.Context(), "SELECT sum(octet_length(lexeme) + 4) FROM conversation_words, unnest(words)").Scan(&size); err != nil {
		t.Fatal(err)
	}
	if size > 1_000_000 || size < 990_000 {
		t.Errorf("the list has %d bytes", size)
	}
}

func TestSearchAndTwoChangesAtOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	rosa := ada.contact(`{"email":"rosa@example.com"}`)
	id := ada.begin(rosa, "apple")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	renamed := make(chan error, 1)
	// The new name comes while a message is written, and waits for it.
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO conversation_parts (conversation_id, kind, public, author_type, body_text, state) VALUES ($1::text::bigint, 'note', false, 'bot', 'banana', 'open')", id); err != nil {
			return err
		}
		go func() {
			_, err := s.db.Exec(ctx, "UPDATE contacts SET name = 'Paula' WHERE id = $1", rosa)
			renamed <- err
		}()
		for waits := false; !waits; time.Sleep(5 * time.Millisecond) {
			if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')").Scan(&waits); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-renamed; err != nil {
		t.Fatal(err)
	}
	same(t, "both", ada.find("apple banana paula"), id)
}
