package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/store/storetest"
)

func TestNetworkHash(t *testing.T) {
	db := storetest.New(t)
	r := httptest.NewRequest("GET", "/", nil)
	hashes := make(chan []byte, 2)
	for range 2 {
		go func() {
			s := Service{DB: db}
			hash, err := s.NetworkHash(t.Context(), r)
			if err != nil {
				t.Error(err)
			}
			hashes <- hash
		}()
	}
	a, b := <-hashes, <-hashes
	if len(a) != 32 || !bytes.Equal(a, b) {
		t.Fatal("servers disagree")
	}
}

func TestReadCapacity(t *testing.T) {
	now := time.Unix(0, 0)
	s := Service{ReadClock: func() time.Time { return now }}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = ""
	w := httptest.NewRecorder()
	read := func(i int) error { return s.LimitRead(w, r, "read", strconv.Itoa(i), 1, 0) }
	for i := range 100001 {
		if err := read(i); err != nil {
			t.Fatal(err)
		}
	}
	if read(1) == nil || read(0) != nil {
		t.Fatal("wrong counter evicted")
	}
	now = now.Add(15 * time.Minute)
	if read(1) != nil || len(s.reads.counts) != 1 {
		t.Fatal("expired counters remain")
	}
}

func TestConcurrentReads(t *testing.T) {
	s := Service{}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = ""
	var wg sync.WaitGroup
	allowed := make(chan bool, 20)
	for range 20 {
		wg.Go(func() {
			if s.LimitRead(httptest.NewRecorder(), r, "read", "one", 5, 0) == nil {
				allowed <- true
			}
		})
	}
	wg.Wait()
	if len(allowed) != 5 {
		t.Fatalf("allowed %d", len(allowed))
	}
}

func TestLimitWarnings(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	warnProxy = sync.Once{}
	s := Service{DB: storetest.New(t)}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.2.3:123"
	r.Header.Set("X-Forwarded-For", "192.0.2.1")
	s.Network(r)
	if !strings.Contains(out.String(), "10.1.2.3") || strings.Contains(out.String(), "192.0.2.1") {
		t.Error("expected only the proxy address")
	}
	out.Reset()
	w := httptest.NewRecorder()
	if s.LimitFor(w, r, "visitor-seen", "contact:1", 1) != nil || s.LimitFor(w, r, "visitor-seen", "contact:1", 1) != errTooMany {
		t.Fatal("wrong limit")
	}
	if out.Len() != 0 {
		t.Error("LimitFor logged a warning")
	}
}

func TestCanceledWidgetWrites(t *testing.T) {
	s := Service{DB: storetest.New(t)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := httptest.NewRecorder()
	for _, limit := range []func(pgx.Tx) error{
		func(tx pgx.Tx) error { return s.LimitVisitor(ctx, w, tx, []byte("network")) },
		func(tx pgx.Tx) error { return s.LimitMessage(ctx, w, tx, nil, "contact:1", false, 0, 0) },
	} {
		tx, err := s.DB.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		err = limit(tx)
		tx.Rollback(t.Context())
		if !errors.Is(err, context.Canceled) {
			t.Errorf("canceled write returned %v", err)
		}
	}
}
