// Package widget serves the website widget's public configuration, built
// browser scripts, and administrator settings API.
package widget

import (
	"context"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const (
	maxTitleLen    = 80
	maxGreetingLen = 300
	maxPadding     = 200
	maxOrigins     = 50
)

var (
	hexColorRe   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	knownLocales = []string{"en", "de", "fr", "pt-BR", "he"}
	rtlLocales   = []string{"he"}
	knownAssets  = map[string]bool{"loader.js": true, "widget.js": true}
)

// Settings holds the administrator-configured widget settings.
type Settings struct {
	Enabled           bool     `json:"enabled"`
	AccentColor       string   `json:"accent_color"`
	BackgroundColor   string   `json:"background_color"`
	Position          string   `json:"position"`
	HorizontalPadding int      `json:"horizontal_padding"`
	VerticalPadding   int      `json:"vertical_padding"`
	Title             string   `json:"title"`
	Greeting          string   `json:"greeting"`
	DefaultLanguage   string   `json:"default_language"`
	Languages         []string `json:"languages"`
	AllowedOrigins    []string `json:"allowed_origins"`
	IntercomCompat    bool     `json:"intercom_compat"`
}

// PublicConfig holds ONLY safe appearance, copy, and language fields for the
// embedded website widget. AllowedOrigins and internal state are never exposed.
type PublicConfig struct {
	Enabled           bool     `json:"enabled"`
	AccentColor       string   `json:"accent_color"`
	BackgroundColor   string   `json:"background_color"`
	Position          string   `json:"position"`
	HorizontalPadding int      `json:"horizontal_padding"`
	VerticalPadding   int      `json:"vertical_padding"`
	Title             string   `json:"title"`
	Greeting          string   `json:"greeting"`
	DefaultLanguage   string   `json:"default_language"`
	Languages         []string `json:"languages"`
	IntercomCompat    bool     `json:"intercom_compat"`
	RTLLanguages      []string `json:"rtl_languages"`
}

// Service answers widget admin settings, public config, and static script requests.
type Service struct {
	DB    *pgxpool.Pool
	Auth  *auth.Service
	Files fs.FS
}

// Routes registers the widget endpoints on mux.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/widget/networks", s.Auth.RequireAdministrator(s.networks))
	mux.HandleFunc("DELETE "+auth.Path+"/widget/networks/{id}", s.Auth.RequireAdministrator(s.lift))
	mux.HandleFunc("GET "+auth.Path+"/widget/settings", s.Auth.RequireAdministrator(s.show))
	mux.HandleFunc("PUT "+auth.Path+"/widget/settings", s.Auth.RequireAdministrator(s.change))
	mux.HandleFunc("GET /widget/config", httpapi.Handle(s.publicConfig))
	mux.Handle("/widget/", s.assets())
}

func (s *Service) read(r *http.Request) (Settings, error) {
	var out Settings
	err := s.DB.QueryRow(r.Context(), `SELECT enabled, accent_color, background_color, position,
		horizontal_padding, vertical_padding, title, greeting, default_language, languages,
		allowed_origins, intercom_compat FROM widget_settings`).Scan(
		&out.Enabled, &out.AccentColor, &out.BackgroundColor, &out.Position,
		&out.HorizontalPadding, &out.VerticalPadding, &out.Title, &out.Greeting,
		&out.DefaultLanguage, &out.Languages, &out.AllowedOrigins, &out.IntercomCompat,
	)
	if out.Languages == nil {
		out.Languages = []string{}
	}
	if out.AllowedOrigins == nil {
		out.AllowedOrigins = []string{}
	}
	return out, err
}

func (s *Service) show(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	out, err := s.read(r)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) change(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[Settings](w, r)
	if err != nil {
		return err
	}
	clean, problems := validateSettings(body)
	if len(problems) > 0 {
		return httpapi.Invalid(problems)
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var before Settings
		err := tx.QueryRow(ctx, `SELECT enabled, accent_color, background_color, position,
			horizontal_padding, vertical_padding, title, greeting, default_language, languages,
			allowed_origins, intercom_compat FROM widget_settings FOR UPDATE`).Scan(
			&before.Enabled, &before.AccentColor, &before.BackgroundColor, &before.Position,
			&before.HorizontalPadding, &before.VerticalPadding, &before.Title, &before.Greeting,
			&before.DefaultLanguage, &before.Languages, &before.AllowedOrigins, &before.IntercomCompat,
		)
		if err != nil {
			return err
		}
		e := audit.Entry{Action: audit.WidgetChanged}
		e.Changes.Flag("enabled", before.Enabled, clean.Enabled)
		e.Changes.Text("accent_color", before.AccentColor, clean.AccentColor)
		e.Changes.Text("background_color", before.BackgroundColor, clean.BackgroundColor)
		e.Changes.Text("position", before.Position, clean.Position)
		e.Changes.Text("horizontal_padding", strconv.Itoa(before.HorizontalPadding), strconv.Itoa(clean.HorizontalPadding))
		e.Changes.Text("vertical_padding", strconv.Itoa(before.VerticalPadding), strconv.Itoa(clean.VerticalPadding))
		e.Changes.Text("title", before.Title, clean.Title)
		e.Changes.Text("greeting", before.Greeting, clean.Greeting)
		e.Changes.Text("default_language", before.DefaultLanguage, clean.DefaultLanguage)
		e.Changes.Members("languages", before.Languages, clean.Languages)
		e.Changes.Members("allowed_origins", before.AllowedOrigins, clean.AllowedOrigins)
		e.Changes.Flag("intercom_compat", before.IntercomCompat, clean.IntercomCompat)
		if len(e.Changes) == 0 {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE widget_settings SET
			enabled = $1, accent_color = $2, background_color = $3, position = $4,
			horizontal_padding = $5, vertical_padding = $6, title = $7, greeting = $8,
			default_language = $9, languages = $10, allowed_origins = $11,
			intercom_compat = $12, changed_at = now()`,
			clean.Enabled, clean.AccentColor, clean.BackgroundColor, clean.Position,
			clean.HorizontalPadding, clean.VerticalPadding, clean.Title, clean.Greeting,
			clean.DefaultLanguage, clean.Languages, clean.AllowedOrigins, clean.IntercomCompat,
		)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	if err != nil {
		return err
	}
	return s.show(w, r, u)
}

// Allow checks whether this site can use the widget.
func Allow(ctx context.Context, db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) error {
	var enabled bool
	var origins []string
	if err := db.QueryRow(ctx, "SELECT enabled, allowed_origins FROM widget_settings").Scan(&enabled, &origins); err != nil {
		return err
	}
	if !enabled {
		return httpapi.Fail(http.StatusNotFound, "The widget is off.")
	}
	if err := allowOrigin(w, r, origins); err != nil {
		return err
	}
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
	return nil
}

func allowOrigin(w http.ResponseWriter, r *http.Request, origins []string) error {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if len(origins) == 0 {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else {
		w.Header().Add("Vary", "Origin")
		if origin != "" {
			if !slices.Contains(origins, origin) {
				return httpapi.Fail(http.StatusForbidden, "This origin is not allowed to load the widget.")
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
	}
	return nil
}

func (s *Service) publicConfig(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.read(r)
	if err != nil {
		return err
	}
	if err := allowOrigin(w, r, cfg.AllowedOrigins); err != nil {
		return err
	}
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	if err := s.Auth.LimitRead(w, r, "settings", "", 0, 6000); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpapi.JSON(w, http.StatusOK, PublicConfig{
		Enabled:           cfg.Enabled,
		AccentColor:       cfg.AccentColor,
		BackgroundColor:   cfg.BackgroundColor,
		Position:          cfg.Position,
		HorizontalPadding: cfg.HorizontalPadding,
		VerticalPadding:   cfg.VerticalPadding,
		Title:             cfg.Title,
		Greeting:          cfg.Greeting,
		DefaultLanguage:   cfg.DefaultLanguage,
		Languages:         cfg.Languages,
		IntercomCompat:    cfg.IntercomCompat,
		RTLLanguages:      rtlLocales,
	})
	return nil
}

func (s *Service) assets() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/widget/")
		if !knownAssets[name] {
			httpapi.WriteError(w, r, httpapi.Fail(http.StatusNotFound, "There is nothing at this address."))
			return
		}
		if s.Files == nil {
			http.Error(w, "The widget has not been built. Run `npm run build` in web/ and build the server again.", http.StatusServiceUnavailable)
			return
		}
		data, err := fs.ReadFile(s.Files, name)
		if err != nil {
			http.Error(w, "The widget has not been built. Run `npm run build` in web/ and build the server again.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}

func validateSettings(in Settings) (Settings, map[string]string) {
	problems := map[string]string{}
	out := Settings{
		Enabled:           in.Enabled,
		AccentColor:       strings.ToLower(strings.TrimSpace(in.AccentColor)),
		BackgroundColor:   strings.ToLower(strings.TrimSpace(in.BackgroundColor)),
		Position:          strings.ToLower(strings.TrimSpace(in.Position)),
		HorizontalPadding: in.HorizontalPadding,
		VerticalPadding:   in.VerticalPadding,
		Title:             strings.TrimSpace(in.Title),
		Greeting:          strings.TrimSpace(in.Greeting),
		DefaultLanguage:   strings.TrimSpace(in.DefaultLanguage),
		IntercomCompat:    in.IntercomCompat,
	}
	if !hexColorRe.MatchString(out.AccentColor) {
		problems["accent_color"] = "Use a 6-digit hex color such as #1a56db."
	}
	if !hexColorRe.MatchString(out.BackgroundColor) {
		problems["background_color"] = "Use a 6-digit hex color such as #ffffff."
	}
	if out.Position != "left" && out.Position != "right" {
		problems["position"] = "Choose left or right."
	}
	if out.HorizontalPadding < 0 || out.HorizontalPadding > maxPadding {
		problems["horizontal_padding"] = "Use a number from 0 to 200."
	}
	if out.VerticalPadding < 0 || out.VerticalPadding > maxPadding {
		problems["vertical_padding"] = "Use a number from 0 to 200."
	}
	if utf8.RuneCountInString(out.Title) < 1 || utf8.RuneCountInString(out.Title) > maxTitleLen || hasControl(out.Title, false) {
		problems["title"] = "Enter 1 to 80 characters without control characters."
	}
	if utf8.RuneCountInString(out.Greeting) > maxGreetingLen || hasControl(out.Greeting, true) {
		problems["greeting"] = "Enter up to 300 characters without control characters."
	}
	if !slices.Contains(knownLocales, out.DefaultLanguage) {
		problems["default_language"] = "Choose a supported language."
	}
	langs := make([]string, 0, len(in.Languages))
	for _, code := range in.Languages {
		c := strings.TrimSpace(code)
		if !slices.Contains(knownLocales, c) {
			problems["languages"] = "Use only supported language codes."
			break
		}
		if !slices.Contains(langs, c) {
			langs = append(langs, c)
		}
	}
	if len(langs) == 0 {
		problems["languages"] = "Choose at least one language."
	} else if _, badDefault := problems["default_language"]; !badDefault && !slices.Contains(langs, out.DefaultLanguage) {
		problems["default_language"] = "The default language must be in the enabled languages."
	}
	out.Languages = langs

	if len(in.AllowedOrigins) > maxOrigins {
		problems["allowed_origins"] = "List at most 50 origins."
	} else {
		origins := make([]string, 0, len(in.AllowedOrigins))
		for _, raw := range in.AllowedOrigins {
			norm, ok := normalizeOrigin(raw)
			if !ok {
				problems["allowed_origins"] = "Each origin must look like https://example.com without a path."
				break
			}
			if !slices.Contains(origins, norm) {
				origins = append(origins, norm)
			}
		}
		out.AllowedOrigins = origins
	}
	return out, problems
}

func hasControl(s string, allowNewline bool) bool {
	for _, r := range s {
		if allowNewline && r == '\n' {
			continue
		}
		if unicode.IsControl(r) || r == '\u202a' || r == '\u202b' || r == '\u202c' || r == '\u202d' || r == '\u202e' ||
			r == '\u2066' || r == '\u2067' || r == '\u2068' || r == '\u2069' {
			return true
		}
	}
	return false
}

func normalizeOrigin(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 255 || hasControl(s, false) || strings.Contains(s, "*") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(u.Host)
	canonical := u.Scheme + "://" + host
	if !strings.EqualFold(s, canonical) {
		return "", false
	}
	return canonical, true
}
