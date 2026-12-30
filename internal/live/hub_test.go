package live

import (
	"fmt"
	"testing"
)

func TestSlowBrowserLoadsEverything(t *testing.T) {
	t.Parallel()
	h := New(nil)
	s := h.open(1)
	h.received("contact:a")
	h.received("contact:a")
	h.received("contact:b")
	h.received("probe:1")
	h.received("nonsense")
	if got := fmt.Sprint(s.take()); got != "[{contact a} {contact b}]" {
		t.Errorf("got %s", got)
	}
	for i := range most + 20 {
		h.received(fmt.Sprint("contact:", i))
	}
	h.received("presence:contact:a") // who is there isn't loaded with the rest
	if got := fmt.Sprint(s.take()); got != "[{resync } {presence contact:a}]" {
		t.Errorf("got %s", got)
	}
	h.received("contact:c")
	if got := s.take(); len(got) != 1 {
		t.Errorf("after that got %v", got)
	}
	h.close(s)
	h.received("contact:d")
	if got := s.take(); len(got) != 0 {
		t.Errorf("a closed stream got %v", got)
	}
}
