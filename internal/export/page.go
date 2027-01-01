package export

import (
	"archive/zip"
	"context"
	"html/template"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/occupysaas/greetwell/internal/mail"
)

// The page has no scripts, loads nothing, and its policy keeps it that way. Everything that
// someone wrote is plain text in it.
var page = template.Must(template.New("").Funcs(template.FuncMap{
	"day": func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") + " UTC" },
}).Parse(`{{define "top"}}<!doctype html>
<html lang="{{.Language}}" dir="{{.Direction}}">
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<meta name="viewport" content="width=device-width">
<title>{{.T.title}}</title>
<style>
body { font: 1rem/1.5 system-ui, sans-serif; max-width: 48rem; margin: 2rem auto; padding: 0 1rem; color: #111; background: #fff }
article { border: 1px solid #767676; border-radius: 4px; padding: .5rem 1rem; margin: 1rem 0 }
.text { white-space: pre-wrap; overflow-wrap: anywhere }
.muted { color: #595959 }
</style>
<h1>{{.T.title}}</h1>
<p><bdi>{{.Name}}</bdi></p>
<p>{{.T.about}}</p>
{{with .LeftOut}}<p><strong>{{.}}</strong></p>{{end}}
{{end}}{{define "talk"}}<section>
<h2>{{day .Talk.Created}}{{with .Talk.Ticket}} · <bdi>{{.Type}}</bdi> · <bdi>{{or .State.Name (index $.T .State.Category)}}</bdi>{{end}}{{with .Talk.Subject}} · <bdi>{{.}}</bdi>{{end}}</h2>
{{with .Others}}<p class="muted">{{.}}</p>{{end}}
{{end}}{{define "message"}}{{$t := .T}}{{with .Message}}<article>
<p class="muted"><strong>{{if .Name}}<bdi>{{.Name}}</bdi>{{else}}{{index $t .From}}{{end}}</strong> · {{day .At}}</p>
{{if .Removed}}<p><em>{{$t.removed}}</em></p>{{end}}<div class="text" dir="auto">{{.Text}}</div>
{{with .Choices}}<ul>{{range .}}<li dir="auto">{{.}}</li>{{end}}</ul>{{end}}{{with .Files}}<ul>{{range .}}<li><a href="{{.Path}}" download><bdi>{{.Name}}</bdi></a></li>{{end}}</ul>{{end}}</article>
{{end}}{{end}}`))

func (e *export) page(ctx context.Context) error {
	w, err := e.create("conversations.html", zip.Deflate)
	if err != nil {
		return err
	}
	texts := map[string]string{
		"title": "export.title", "about": "export.about", "customer": "export.customer", "team": "export.team",
		"automatic": "export.automatic", "removed": "inbox.redacted",
		"submitted": "export.ticketSubmitted", "in_progress": "export.ticketInProgress",
		"waiting_on_customer": "export.ticketWaiting", "resolved": "export.ticketResolved",
	}
	for name, key := range texts {
		texts[name] = mail.Translate(e.language, key)
	}
	count := func(key string, n int) string {
		if n == 0 {
			return ""
		}
		return strings.ReplaceAll(mail.Translate(e.language, key), "{count}", strconv.Itoa(n))
	}
	c := e.contact
	name := c.ID
	for _, known := range []*string{c.Phone, c.Email, c.Name} {
		if known != nil {
			name = *known
		}
	}
	if err := page.ExecuteTemplate(w, "top", map[string]any{"Language": e.language, "Direction": mail.Direction(e.language), "T": texts, "Name": name, "LeftOut": count("export.notesLeftOut", c.LeftOut)}); err != nil {
		return err
	}
	if err := e.each(ctx, func(t talk) error {
		return page.ExecuteTemplate(w, "talk", map[string]any{"Talk": t, "T": texts, "Others": count("export.othersLeftOut", t.LeftOut)})
	}, func(m message) error {
		return page.ExecuteTemplate(w, "message", map[string]any{"Message": m, "T": texts})
	}, func() error {
		_, err := io.WriteString(w, "</section>\n")
		return err
	}); err != nil {
		return err
	}
	_, err = io.WriteString(w, "</html>\n")
	return err
}
