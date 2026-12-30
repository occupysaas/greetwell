// Package search finds conversations by their words. The database keeps the words: see
// migration 0011. It knows nothing about access: whoever uses it adds that.
package search

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	// Longest is how many characters a search can have, and MostWords how many words.
	Longest   = 200
	MostWords = 10
	// limit is how long a search may take.
	limit = "5s"
	// few is how many matches are sorted. With more, the words are so common that going
	// through the conversations in their order finds enough of them at once.
	few = 5000
)

// Words cuts what someone typed into words, as the database does with messages.
func Words(ctx context.Context, tx pgx.Tx, text string) (words []string, err error) {
	// The database can't keep this sign, so it is in no message.
	text = strings.ReplaceAll(text, "\x00", " ")
	return words, tx.QueryRow(ctx, "SELECT words_of($1)", text).Scan(&words)
}

// query is a tsquery for the beginnings of words, joined by " & " or " | ". Words have only
// letters and digits, so nothing in them is a sign of the query.
func query(words []string, by string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = "'" + w + "':*"
	}
	return strings.Join(parts, by)
}

// Condition returns SQL that is true for the conversations c with all words, and its
// argument, which takes the place n. The transaction then has a time limit.
func Condition(ctx context.Context, tx pgx.Tx, words []string, n int) (string, any, error) {
	// The estimates for beginnings of words are poor, and reading everything is never right here.
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '"+limit+"'; SET LOCAL enable_seqscan = off"); err != nil {
		return "", nil, err
	}
	all := query(words, " & ")
	rows, err := tx.Query(ctx, fmt.Sprintf("SELECT conversation_id FROM conversation_words WHERE words @@ $1::text::tsquery LIMIT %d", few+1), all)
	if err != nil {
		return "", nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return "", nil, err
	}
	if len(ids) <= few {
		return fmt.Sprintf("c.id = ANY ($%d::bigint[])", n), append([]int64{}, ids...), nil
	}
	return fmt.Sprintf("EXISTS (SELECT FROM conversation_words w WHERE w.conversation_id = c.id AND w.words @@ $%d::text::tsquery)", n), all, nil
}

// Piece is a part of a text. Marked ones are words that were found.
type Piece struct {
	Text   string `json:"text"`
	Marked bool   `json:"marked"`
}

// Found is the newest message with one of the words.
type Found struct {
	Part   string  `json:"part"`
	Note   bool    `json:"note"`
	Pieces []Piece `json:"pieces"`
}

// recent is how many of the newest messages of a conversation are looked at, which is how many
// the app shows, and longestText how much of each.
const (
	recent      = 500
	longestText = 20000
)

// Show returns what was found in each conversation. One has nothing if the words are only in
// its title or names, or in old messages.
func Show(ctx context.Context, tx pgx.Tx, conversations []int64, words []string) (map[int64]*Found, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, p.id::text, NOT p.public, p.content FROM unnest($1::bigint[]) c (id) CROSS JOIN LATERAL (
			SELECT p.* FROM (SELECT p.id, p.public, p.created_at, left(concat_ws(' ', p.body_text, (SELECT string_agg(f.name, ' ' ORDER BY f.position) FROM conversation_files f WHERE f.part_id = p.id)), $4) AS content
				FROM conversation_parts p WHERE p.conversation_id = c.id AND NOT p.redacted ORDER BY p.created_at DESC, p.id DESC LIMIT $3) p
			WHERE p.content <> '' AND array_to_tsvector(words_of(p.content)) @@ $2::text::tsquery ORDER BY p.created_at DESC, p.id DESC LIMIT 1) p`,
		conversations, query(words, " | "), recent, longestText)
	if err != nil {
		return nil, err
	}
	found, texts, tokens := map[int64]*Found{}, map[int64]string{}, map[string]bool{}
	var id int64
	var f Found
	var content string
	if _, err := pgx.ForEachRow(rows, []any{&id, &f.Part, &f.Note, &content}, func() error {
		one := f
		found[id], texts[id] = &one, content
		for _, token := range token.FindAllString(content, -1) {
			tokens[token] = true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	marked, err := matching(ctx, tx, tokens, words)
	if err != nil {
		return nil, err
	}
	for id, f := range found {
		f.Pieces = cut(texts[id], marked)
	}
	return found, nil
}

// token is a word with everything that belongs to its letters.
var token = regexp.MustCompile(`[\p{L}\p{N}\p{M}]+`)

// matching returns the tokens that one of the words finds.
func matching(ctx context.Context, tx pgx.Tx, tokens map[string]bool, words []string) (map[string]bool, error) {
	list := make([]string, 0, len(tokens))
	for t := range tokens {
		list = append(list, t)
	}
	rows, err := tx.Query(ctx, "SELECT t FROM unnest($1::text[]) t WHERE array_to_tsvector(words_of(t)) @@ $2::text::tsquery", list, query(words, " | "))
	if err != nil {
		return nil, err
	}
	marked := map[string]bool{}
	var t string
	_, err = pgx.ForEachRow(rows, []any{&t}, func() error {
		marked[t] = true
		return nil
	})
	return marked, err
}

// How many characters a piece of text has before the first mark, and in all.
const (
	before = 60
	shown  = 220
)

// cut returns the text around the first mark.
func cut(text string, marked map[string]bool) []Piece {
	text = strings.Join(strings.Fields(text), " ")
	places := token.FindAllStringIndex(text, -1)
	first := 0
	for _, at := range places {
		if marked[text[at[0]:at[1]]] {
			first = at[0]
			break
		}
	}
	// Both ends are between words, or else between characters.
	start, end := 0, len(text)
	if head := []rune(text[:first]); len(head) > before {
		start = first - len(string(head[len(head)-before:]))
		if space := strings.IndexByte(text[start:first], ' '); space >= 0 {
			start += space + 1
		}
	}
	if tail := []rune(text[start:]); len(tail) > shown {
		end = start + len(string(tail[:shown]))
		if space := strings.LastIndexByte(text[start:end], ' '); space > 0 && start+space > first {
			end = start + space
		}
	}
	var pieces []Piece
	add := func(text string, mark bool) {
		if n := len(pieces); text == "" {
			return
		} else if n > 0 && pieces[n-1].Marked == mark {
			pieces[n-1].Text += text
			return
		}
		pieces = append(pieces, Piece{text, mark})
	}
	if start > 0 {
		add("…", false)
	}
	at := start
	for _, p := range places {
		if p[0] < start || p[1] > end || !marked[text[p[0]:p[1]]] {
			continue
		}
		add(text[at:p[0]], false)
		add(text[p[0]:p[1]], true)
		at = p[1]
	}
	add(text[at:end], false)
	if end < len(text) {
		add("…", false)
	}
	return pieces
}
