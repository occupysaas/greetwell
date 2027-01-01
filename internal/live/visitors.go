package live

import (
	"errors"
	"net/http"
	"strings"

	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/widgetauth"
)

type visitorKey struct {
	contact, external, network string
}

func (h *Hub) openVisitor(key visitorKey) *stream {
	h.mu.Lock()
	defer h.mu.Unlock()
	contacts, networks := 0, 0
	for s := range h.streams {
		other := s.visitor
		if other == nil {
			continue
		}
		if other.network == key.network && key.network != "" {
			networks++
		}
		if other.contact == key.contact && (key.contact != "" || other.external == key.external) {
			contacts++
		}
	}
	if contacts >= 5 || networks >= 200 {
		return nil
	}
	s := newStream()
	s.visitor = &key
	h.streams[s] = struct{}{}
	return s
}

// Only signals addressed to this contact cross from the hub to the widget.
func (s *stream) visitorChange(c Change) {
	switch c.Kind {
	case "resync":
		s.add(resync)
	case "visitor":
		if c.ID == s.visitor.contact {
			s.add(Change{Kind: "changed"})
		}
	case "visitorTyping":
		contact, data, ok := strings.Cut(c.ID, ":")
		if ok && contact == s.visitor.contact {
			s.add(Change{"typing", data})
		}
	}
}

func (s *Service) visitorStream(w http.ResponseWriter, r *http.Request, v widgetauth.Visitor) error {
	network, err := s.Auth.NetworkHash(r.Context(), r)
	if err != nil {
		return err
	}
	mine := s.Hub.openVisitor(visitorKey{v.Contact, v.ExternalID, string(network)})
	if mine == nil {
		w.Header().Set("Retry-After", "60")
		return httpapi.Fail(429, "Too many open streams.")
	}
	defer s.Hub.close(mine)
	return s.serve(w, r, mine, func() bool {
		current, err := s.Visitors.Check(r)
		// A database interruption is followed by a resync.
		var denied *httpapi.Error
		if err != nil {
			return !errors.As(err, &denied)
		}
		return current.Contact == v.Contact
	})
}
