// Package live tells open pages what changed, and who else has something open.
//
// An event only names what changed. The page then asks the API, which checks access.
// So events may repeat, and after a lost connection the page only has to load again.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

const (
	// channel is what the triggers in the database notify.
	channel = "greetwell"
	// most is how many changes wait for a slow browser. Above that it loads everything.
	most = 500
	// patience is how long a browser may take to accept something.
	patience = 30 * time.Second
)

// Change names something that changed.
type Change struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// resync asks a page to load again what it shows.
var resync = Change{Kind: "resync"}

// Hub passes changes on to the open pages of this server.
type Hub struct {
	// Beat is how often a silent stream sends something, so that proxies keep it open.
	// The session is checked as often. Change it only before Run.
	Beat time.Duration

	db      *pgxpool.Pool
	mu      sync.Mutex
	streams map[*stream]struct{}
	done    chan struct{}
}

// New returns a hub. Nothing arrives before Run.
func New(db *pgxpool.Pool) *Hub {
	return &Hub{Beat: 25 * time.Second, db: db, streams: map[*stream]struct{}{}, done: make(chan struct{})}
}

// Run listens to the database until ctx ends, and then ends all streams. Call it once.
func (h *Hub) Run(ctx context.Context) {
	defer close(h.done)
	wait := time.Second
	for {
		started := time.Now()
		err := h.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("live updates are interrupted", "error", err)
		if time.Since(started) > time.Minute {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, 30*time.Second)
	}
}

// listen passes on notifications until something fails.
func (h *Hub) listen(ctx context.Context) error {
	// Not from the pool: this connection is never given back.
	conn, err := pgx.ConnectConfig(ctx, h.db.Config().ConnConfig.Copy())
	if err != nil {
		return err
	}
	defer func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = conn.Close(closing)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+channel); err != nil {
		return err
	}
	if err := h.try(ctx, conn); err != nil {
		return err
	}
	// Changes may have been missed before this.
	h.send(resync)
	for {
		waiting, cancel := context.WithTimeout(ctx, h.Beat)
		n, err := conn.WaitForNotification(waiting)
		cancel()
		switch {
		case err == nil:
			h.received(n.Payload)
		case ctx.Err() != nil || !pgconn.Timeout(err):
			return err
		default:
			// A connection can be gone without a sign of it.
			pinging, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pinging)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

// try finds out whether notifications arrive. Through some connection poolers they don't.
func (h *Hub) try(ctx context.Context, conn *pgx.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	probe := fmt.Sprintf("probe:%d", rand.Int64())
	if _, err := h.db.Exec(ctx, "SELECT pg_notify($1, $2)", channel, probe); err != nil {
		return err
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if pgconn.Timeout(err) {
			return errors.New("the database doesn't pass on notifications: a connection pooler must be in session mode")
		}
		if err != nil {
			return err
		}
		if n.Payload == probe {
			return nil
		}
	}
}

func (h *Hub) received(payload string) {
	if kind, id, ok := strings.Cut(payload, ":"); ok && kind != "probe" {
		h.send(Change{kind, id})
	}
}

// send passes a change on to everyone. A notification only goes to the person it is for,
// whose number is its id.
func (h *Hub) send(c Change) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.streams {
		if s.visitor != nil {
			s.visitorChange(c)
		} else if c.Kind == "visitor" || c.Kind == "visitorTyping" {
			continue
		} else if c.Kind != "notification" || c.ID == s.person {
			s.add(c)
		}
	}
}

func (h *Hub) open(person int64) *stream {
	s := newStream()
	s.person = strconv.FormatInt(person, 10)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.streams[s] = struct{}{}
	return s
}

func (h *Hub) close(s *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.streams, s)
}

func newStream() *stream {
	return &stream{wake: make(chan struct{}, 1), waiting: map[Change]struct{}{}}
}

// stream is what one browser hasn't been told yet.
type stream struct {
	visitor *visitorKey
	person  string
	mu      sync.Mutex
	waiting map[Change]struct{}
	order   []Change
	wake    chan struct{}
}

func (s *stream) add(c Change) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.waiting[c]; known && c.Kind != "typing" {
		return
	}
	if _, all := s.waiting[resync]; all && c.Kind != "presence" && c.Kind != "typing" {
		return // it will load everything anyway
	}
	if c == resync || len(s.order) >= most {
		c = resync
		clear(s.waiting)
		s.order = s.order[:0]
	}
	s.waiting[c] = struct{}{}
	s.order = append(s.order, c)
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *stream) take() []Change {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.order
	s.order = nil
	clear(s.waiting)
	return all
}

// Service answers the operations for the web app.
type Service struct {
	DB       *pgxpool.Pool
	Auth     *auth.Service
	Hub      *Hub
	Visitors *widgetauth.Service
	// Subjects are the kinds of things that people can have open. The function
	// returns an error if the user may not see the one with this id.
	Subjects map[string]func(ctx context.Context, u auth.User, id string) error
}

// Routes adds the operations. They are for browsers: a program with an API token
// gets webhooks (P2).
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("OPTIONS /widget/live", s.Visitors.Preflight())
	mux.HandleFunc("GET /widget/live", s.Visitors.Peek(s.visitorStream))
	mux.HandleFunc("GET "+auth.Path+"/live", s.Auth.RequireSession(s.stream))
	mux.HandleFunc("PUT "+auth.Path+"/presence/{id}", s.Auth.RequireSession(s.enter))
	mux.HandleFunc("DELETE "+auth.Path+"/presence/{id}", s.Auth.RequireSession(s.leave))
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request, u auth.User) error {
	mine := s.Hub.open(u.Number)
	defer s.Hub.close(mine)
	return s.serve(w, r, mine, func() bool {
		in, err := s.Auth.SignedIn(r)
		return err != nil || in
	})
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request, mine *stream, valid func() bool) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would hold events back
	if r.Method == http.MethodHead {
		return nil
	}
	conn := http.NewResponseController(w)
	// From here on nobody can be sent an error any more. The browser connects again.
	write := func(text string) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(patience))
		_, err := w.Write([]byte(text))
		return err == nil && conn.Flush() == nil
	}
	// After a restart not everyone should come back in the same moment.
	if mine.visitor == nil && !write(fmt.Sprintf("retry: %d\n\n", 1000+rand.IntN(4000))) {
		return nil
	}
	mine.add(resync)
	ticker := time.NewTicker(s.Hub.Beat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-s.Hub.done:
			return nil
		case <-mine.wake:
			var text strings.Builder
			for _, c := range mine.take() {
				var data []byte
				if mine.visitor != nil {
					data = []byte(`{"kind":"changed"}`)
					if c.Kind == "typing" {
						data = []byte(c.ID)
					}
				} else {
					data, _ = json.Marshal(c)
				}
				fmt.Fprintf(&text, "data: %s\n\n", data)
			}
			if !write(text.String()) {
				return nil
			}
		case <-ticker.C:
			if !valid() {
				return nil
			}
			if !write(": still here\n\n") {
				return nil
			}
		}
	}
}
