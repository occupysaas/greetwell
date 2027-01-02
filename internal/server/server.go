// Package server is Greetwell's HTTP surface: the health check, the API and the
// web app.
package server

import (
	"context"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/articles"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/conversations"
	"github.com/occupysaas/greetwell/internal/export"
	"github.com/occupysaas/greetwell/internal/files"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/live"
	"github.com/occupysaas/greetwell/internal/mail"
	"github.com/occupysaas/greetwell/internal/mailbox"
	"github.com/occupysaas/greetwell/internal/notifications"
	"github.com/occupysaas/greetwell/internal/replies"
	"github.com/occupysaas/greetwell/internal/reports"
	"github.com/occupysaas/greetwell/internal/retention"
	"github.com/occupysaas/greetwell/internal/sla"
	"github.com/occupysaas/greetwell/internal/teams"
	"github.com/occupysaas/greetwell/internal/tickets"
	widgetapi "github.com/occupysaas/greetwell/internal/widget"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

// Config is what the server needs.
type Config struct {
	// App holds the built web app, with index.html at its root.
	App fs.FS
	// Widget holds the built widget scripts (loader.js and widget.js).
	Widget fs.FS
	DB     *pgxpool.Pool
	// Live must run for as long as the server does.
	Live *live.Hub
	// URL is the site's public address without a final slash. If it's empty,
	// links use the address of each request.
	URL  string
	OIDC auth.OIDCConfig
	// Email says whether the server sends emails.
	Email      bool
	Mail       *mail.Sender
	Lookups    mailbox.Lookups
	MailboxNow func() time.Time
	// NotificationFrom is the bare SMTP From address used for teammate
	// notifications (N1), so inbound replies to it are suppressed.
	NotificationFrom string
	// Proxies are the networks of proxies whose X-Forwarded-For is true.
	Proxies []netip.Prefix
}

// New returns the handler for the whole site.
func New(c Config) (http.Handler, error) {
	// Browsers send the session cookie by themselves, so another site must not
	// be able to make them change anything here.
	crossOrigin := http.NewCrossOriginProtection()
	// The widget uses only credentials supplied by the page.
	crossOrigin.AddInsecureBypassPattern("/widget/visitor")
	crossOrigin.AddInsecureBypassPattern("POST /widget/visitor/email")
	crossOrigin.AddInsecureBypassPattern("POST /widget/chats")
	crossOrigin.AddInsecureBypassPattern("POST /widget/chats/{id}/messages")
	crossOrigin.AddInsecureBypassPattern("POST /widget/chats/{id}/seen")
	crossOrigin.AddInsecureBypassPattern("POST /widget/chats/{id}/typing")
	if c.URL != "" {
		if err := crossOrigin.AddTrustedOrigin(c.URL); err != nil {
			return nil, err
		}
	}
	crossOrigin.SetDenyHandler(httpapi.Handle(func(http.ResponseWriter, *http.Request) error {
		return httpapi.Fail(http.StatusForbidden, "Requests from another site are not allowed.")
	}))
	accounts := &auth.Service{DB: c.DB, Proxies: c.Proxies, Origin: func(r *http.Request) string {
		if c.URL != "" {
			return c.URL
		}
		return "http://" + r.Host
	}}
	mux, err := routes(c, accounts)
	if err != nil {
		return nil, err
	}
	return secureHeaders(inTime(httpapi.Compatible(crossOrigin.Handler(mux)), grace), strings.HasPrefix(c.URL, "https://")), nil
}

func routes(c Config, accounts *auth.Service) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	// Also asks the database, so that a proxy sends nobody to a server without one.
	mux.HandleFunc("GET /healthz", httpapi.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := c.DB.Ping(r.Context()); err != nil {
			return httpapi.Fail(http.StatusServiceUnavailable, "The database can't be reached.")
		}
		httpapi.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	}))
	accounts.Routes(mux)
	if err := accounts.OIDCRoutes(mux, c.URL, c.OIDC); err != nil {
		return nil, err
	}
	(&audit.Service{DB: c.DB, Administrators: func(h func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return accounts.RequireAdministrator(func(w http.ResponseWriter, r *http.Request, _ auth.User) error { return h(w, r) })
	}}).Routes(mux, auth.Path)
	people := &contacts.Service{DB: c.DB, Auth: accounts}
	people.Routes(mux)
	(&teams.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	(&tickets.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	talks := &conversations.Service{
		Email:    c.Email,
		DB:       c.DB,
		Auth:     accounts,
		Pictures: files.NewFetcher(files.Public),
	}
	if c.Email {
		talks.OnPublicReply = mailbox.EnqueueReply
		talks.OnTicketState = mailbox.EnqueueState
		talks.OnCustomerActivity = mailbox.CancelHandoff
		talks.OnSeen = mailbox.SawAnswers
		talks.OnAddress = mailbox.AddressTyped
	}
	talks.Routes(mux)
	var siteHost string
	if u, err := url.Parse(c.URL); err == nil {
		siteHost = u.Hostname()
	}
	(&mailbox.Service{DB: c.DB, Mail: c.Mail, Lookups: c.Lookups, Now: c.MailboxNow, Auth: accounts, NotificationFrom: c.NotificationFrom, SiteHost: siteHost}).Routes(mux)
	(&export.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	(&retention.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	(&widgetapi.Service{DB: c.DB, Auth: accounts, Files: c.Widget}).Routes(mux)
	identity := &widgetauth.Service{DB: c.DB, Auth: accounts}
	identity.Routes(mux)
	identity.VisitorRoutes(mux)
	talks.VisitorRoutes(mux, identity)
	mux.HandleFunc("OPTIONS /widget/chats/{id}/typing", identity.Preflight())
	mux.HandleFunc("POST /widget/chats/{id}/typing", identity.Require(talks.Typing))
	(&sla.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	(&replies.Service{DB: c.DB, Auth: accounts}).Routes(mux)
	(&articles.Service{DB: c.DB, Auth: accounts, Origin: accounts.Origin}).Routes(mux)
	(&reports.Service{DB: c.DB, Auth: accounts, Conversations: talks}).Routes(mux)
	(&notifications.Service{DB: c.DB, Auth: accounts, Email: c.Email}).Routes(mux)
	(&live.Service{DB: c.DB, Auth: accounts, Hub: c.Live, Visitors: identity, Subjects: map[string]func(context.Context, auth.User, string) error{
		"contact":      people.CanSee,
		"conversation": talks.CanSee,
	}}).Routes(mux)
	mux.Handle("/{$}", http.RedirectHandler(auth.AppPath+"/", http.StatusFound))
	mux.Handle(auth.AppPath+"/", http.StripPrefix(auth.AppPath, webApp(c.App)))
	// Everything else never falls back to the web app: a program that asks for a missing
	// operation must not get a page with status 200. The compatible API has the root.
	// The widget (W1) and the help center (H1) get addresses of their own.
	mux.HandleFunc("/", httpapi.Handle(func(http.ResponseWriter, *http.Request) error {
		return httpapi.Fail(http.StatusNotFound, "There is nothing at this address.")
	}))
	return mux, nil
}

// webApp serves the built files, below auth.AppPath. Any other path gets index.html, because the
// web app does its own routing.
func webApp(app fs.FS) http.Handler {
	files := http.FileServerFS(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(app, name); err == nil && !info.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				// Vite puts a content hash in these names.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(app, "index.html")
		if err != nil {
			http.Error(w, "The web app has not been built. Run `npm run build` in web/ and build the server again.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

// secureHeaders limits what a page can load and who can use it. https is for a
// site with such an address: browsers then never go there without it.
func secureHeaders(next http.Handler, https bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/widget/") {
			h.Set("Cross-Origin-Resource-Policy", "cross-origin")
		} else {
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
		}
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
