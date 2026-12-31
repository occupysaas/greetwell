package reports

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/sla"
)

// formula finds what a spreadsheet could run: at the start of a value, and after a character
// that separates cells for some spreadsheets, whichever one the file uses.
var (
	formula = regexp.MustCompile(`^(?:[\t\r\n]|[\s"]*[=+\-@＝＋－＠])`)
	inside  = regexp.MustCompile(`([,;\t\r\n][\s"]*)([=+\-@＝＋－＠])`)
)

// harmless keeps a spreadsheet from running the name of a team or teammate as a formula.
func harmless(text string) string {
	start := ""
	if formula.MatchString(text) {
		start = "'"
	}
	return start + inside.ReplaceAllString(text, "$1'$2")
}

// separators are what Excel expects between cells where these languages are usual. It reads
// a file with commas as a single column there.
var separators = map[string]rune{"de": ';', "fr": ';', "pt-BR": ';'}

// export answers with a file of numbers. It has no names, addresses or texts of customers.
func (s *Service) export(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := u.Access.NeedConversations(); err != nil {
		return err
	}
	q := httpapi.ReadQuery(r)
	a := ask(q)
	kind, language := q.OneOf("kind", "days", "each"), "en"
	if !q.Has("kind") {
		q.Wrong("kind", "It is missing.")
	}
	if q.Has("language") {
		if language = q.Text("language"); !mail.Known(language) {
			q.Wrong("language", "There is no such language.")
		}
	}
	if err := q.Err(); err != nil {
		return err
	}
	// It is written once here, and not while someone downloads it slowly: then the lines, which
	// need much more memory, would stay for as long.
	var file bytes.Buffer
	if err := s.within(r.Context(), func(tx pgx.Tx) error {
		write := days
		if kind == "each" {
			write = each
		}
		lines, err := write(r, tx, u, a, language)
		if err != nil {
			return err
		}
		// The mark tells Excel that it is UTF-8.
		file.WriteString("\ufeff")
		cells := csv.NewWriter(&file)
		cells.UseCRLF = true
		if separator, ok := separators[language]; ok {
			cells.Comma = separator
		}
		return cells.WriteAll(lines)
	}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+map[string]string{"days": "days", "each": "conversations"}[kind]+"-"+a.days[0]+"-"+a.days[len(a.days)-1]+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = file.WriteTo(w)
	return nil
}

func titles(language string, keys ...string) []string {
	line := make([]string, len(keys))
	for i, key := range keys {
		line[i] = mail.Translate(language, key)
	}
	return line
}

// minutes writes a time for a spreadsheet, in whole minutes.
func minutes(s int64) string { return strconv.FormatInt((s+30)/60, 10) }

func days(r *http.Request, tx pgx.Tx, u auth.User, a *asked, language string) ([][]string, error) {
	found, err := count(r.Context(), tx, u, a)
	if err != nil {
		return nil, err
	}
	lines := [][]string{titles(language, "reports.day", "reports.fromCustomers", "reports.fromTeam", "reports.closed", "reports.reopened", "reports.noReply",
		"reportFile.firstReply", "reportFile.firstReplyAll", "reportFile.closing", "reportFile.closingAll")}
	for _, d := range found.Days {
		line := []string{d.Day}
		for _, n := range []int{d.FromCustomers, d.FromTeam, d.Closed, d.reopened, d.noReply} {
			line = append(line, strconv.Itoa(n))
		}
		for _, times := range []*Times{d.firstReply.sum(), d.done.sum()} {
			if times == nil {
				line = append(line, "", "")
			} else {
				line = append(line, minutes(times.Median), minutes(times.MedianAll))
			}
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// each writes the conversations that began in the period.
func each(r *http.Request, tx pgx.Tx, u auth.User, a *asked, language string) ([][]string, error) {
	ctx := r.Context()
	office, err := sla.ReadOffice(ctx, tx)
	if err != nil {
		return nil, err
	}
	names := func(query string) (map[int64]string, error) {
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return nil, err
		}
		all := map[int64]string{}
		var id int64
		var name string
		_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			all[id] = harmless(name)
			return nil
		})
		return all, err
	}
	teams, err := names("SELECT id, name FROM teams")
	if err != nil {
		return nil, err
	}
	people, err := names("SELECT number, name FROM users")
	if err != nil {
		return nil, err
	}
	name := func(all map[int64]string, id *int64) string {
		if id == nil {
			return ""
		}
		return all[*id]
	}
	started := func(args *compat.Query) string {
		return within("c.created_at", a.now, args) + " AND " + a.sees(u, args)
	}

	// The first closing of each.
	closed := map[int64]closing{}
	args := &compat.Query{}
	if err := closings(ctx, tx, started(args), args, func(c closing) {
		if _, ok := closed[c.conversation]; !ok {
			closed[c.conversation] = c
		}
	}); err != nil {
		return nil, err
	}
	// Whether each target was kept. One that was missed once counts.
	kept := map[int64]map[string]bool{}
	args = &compat.Query{}
	rows, err := tx.Query(ctx, `SELECT c.id, k.kind, bool_and(k.result = 'met' AND k.result IS NOT NULL) FROM response_clocks k JOIN conversations c ON c.id = k.conversation_id
		WHERE k.target_ms IS NOT NULL AND (k.result IN ('met', 'missed') OR (k.ended_at IS NULL AND (k.missed_at IS NOT NULL OR k.ends_at < now()))) AND `+started(args)+" GROUP BY c.id, k.kind", args.Args...)
	if err != nil {
		return nil, err
	}
	var id int64
	var kind string
	var met bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &kind, &met}, func() error {
		if kept[id] == nil {
			kept[id] = map[string]bool{}
		}
		kept[id][kind] = met
		return nil
	}); err != nil {
		return nil, err
	}

	seesPeople := u.Access.May(access.SeeTeammateNumbers)
	keys := []string{"reportFile.id", "reportFile.began", "reportFile.beganBy", "reports.team"}
	if seesPeople {
		keys = append(keys, "reportFile.teammate")
	}
	lines := [][]string{titles(language, append(keys, "reportFile.state", "reportFile.firstReplyOne", "reportFile.firstReplyOneAll", "reportFile.closingOne", "reportFile.closingOneAll",
		"reportFile.firstReplyTarget", "reportFile.nextReplyTarget", "reportFile.closingTarget")...)}
	words := map[string]string{"yes": mail.Translate(language, "contacts.yes"), "no": mail.Translate(language, "log.no"),
		"customer": mail.Translate(language, "reportFile.customer"), "us": mail.Translate(language, "reportFile.us"),
		"open": mail.Translate(language, "inbox.is.open"), "snoozed": mail.Translate(language, "inbox.is.snoozed"), "closed": mail.Translate(language, "inbox.is.closed")}
	zone := a.starts[0].Location()
	err = readBegun(ctx, tx, u, a, a.now, func(b begun) {
		by := words["us"]
		if b.fromCustomer {
			by = words["customer"]
		}
		line := []string{strconv.FormatInt(b.id, 10), b.at.In(zone).Format("2006-01-02 15:04"), by, name(teams, b.team)}
		if seesPeople {
			line = append(line, name(people, b.person))
		}
		line = append(line, words[b.state])
		pair := func(known bool, times func(*sla.Office) (time.Duration, time.Duration)) {
			if !known {
				line = append(line, "", "")
				return
			}
			inOffice, all := times(office)
			line = append(line, minutes(seconds(inOffice)), minutes(seconds(all)))
		}
		pair(b.fromCustomer && b.replied != nil, b.answer)
		c := closed[b.id]
		pair(c.asked != nil, c.took)
		for _, kind := range []string{sla.FirstReply, sla.NextReply, sla.Closing} {
			switch met, known := kept[b.id][kind]; {
			case !known:
				line = append(line, "")
			case met:
				line = append(line, words["yes"])
			default:
				line = append(line, words["no"])
			}
		}
		lines = append(lines, line)
	})
	return lines, err
}
