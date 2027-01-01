package auth

import (
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

type networkKey struct {
	mu  sync.Mutex
	key []byte
}

// NetworkHash uses the same key on every server, even when two start together.
func (s *Service) NetworkHash(ctx context.Context, r *http.Request) ([]byte, error) {
	network := s.Network(r)
	if network == "" {
		return nil, nil
	}
	key := &s.widgetKey
	key.mu.Lock()
	defer key.mu.Unlock()
	if key.key == nil {
		const query = "SELECT key FROM widget_key"
		err := s.DB.QueryRow(ctx, query).Scan(&key.key)
		if errors.Is(err, pgx.ErrNoRows) {
			var fresh [32]byte
			rand.Read(fresh[:])
			if _, err := s.DB.Exec(ctx, "INSERT INTO widget_key VALUES ($1) ON CONFLICT DO NOTHING", fresh[:]); err != nil {
				return nil, err
			}
			err = s.DB.QueryRow(ctx, query).Scan(&key.key)
		}
		if err != nil {
			return nil, err
		}
	}
	mac := hmac.New(sha256.New, key.key)
	mac.Write([]byte(network))
	return mac.Sum(nil), nil
}

const maxReads = 100000

type readLimits struct {
	mu     sync.Mutex
	counts map[[32]byte]*readCount
	order  list.List
}

type readCount struct {
	key  [32]byte
	ends time.Time
	used int
}

// LimitRead counts on this server. All windows last equally long, so the
// oldest counter is also the first to expire.
func (s *Service) LimitRead(w http.ResponseWriter, r *http.Request, kind, who string, visitor, network int) error {
	hash, err := s.NetworkHash(r.Context(), r)
	if err != nil {
		return err
	}
	var counters []counter
	if visitor > 0 {
		counters = append(counters, count(visitor, kind, "visitor", who))
	}
	if network > 0 && hash != nil {
		counters = append(counters, count(network, kind, "network", string(hash)))
	}
	if len(counters) == 0 {
		return nil
	}
	l := &s.reads
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if s.ReadClock != nil {
		now = s.ReadClock()
	}
	if l.counts == nil {
		l.counts = make(map[[32]byte]*readCount)
	}
	for l.order.Len() > 0 && !l.order.Front().Value.(*readCount).ends.After(now) {
		l.removeOldest()
	}
	var wait time.Duration
	for _, c := range counters {
		if n := l.counts[[32]byte(c.key)]; n != nil && n.used >= c.max {
			wait = max(wait, n.ends.Sub(now))
		}
	}
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
		return errTooMany
	}
	for _, c := range counters {
		key := [32]byte(c.key)
		n := l.counts[key]
		if n == nil {
			if len(l.counts) == maxReads {
				l.removeOldest()
			}
			n = &readCount{key: key, ends: now.Add(attemptWindow)}
			l.counts[key] = n
			l.order.PushBack(n)
		}
		n.used++
	}
	return nil
}

func (l *readLimits) removeOldest() {
	n := l.order.Remove(l.order.Front()).(*readCount)
	delete(l.counts, n.key)
}
