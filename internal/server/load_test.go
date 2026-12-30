package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bufio"
	"strings"
)

// TestLoad opens many streams and says how long a change takes to reach all of them.
// It runs only by hand, because it measures time:
//
//	GREETWELL_LOAD=5000 go test ./internal/server -run TestLoad -v
func TestLoad(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("GREETWELL_LOAD"))
	if n == 0 {
		t.Skip("set GREETWELL_LOAD to a number of connections")
	}
	s := newSite(t)
	mei := s.signIn("mei@example.com")
	first := mei.listen()
	s.ready(first)
	// Each address of this computer has 28,000 ports or so.
	var dial atomic.Int64
	transport := &http.Transport{MaxConnsPerHost: 0, DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		from := &net.TCPAddr{IP: net.IPv4(127, 0, 0, byte(2+dial.Add(1)%50))}
		return (&net.Dialer{LocalAddr: from}).DialContext(ctx, network, address)
	}}
	var got sync.Map // marker → *atomic.Int64
	var open atomic.Int64
	busy := make(chan struct{}, 100)
	started := time.Now()
	for range n {
		go func() {
			busy <- struct{}{}
			req, _ := http.NewRequestWithContext(t.Context(), "GET", s.url+livePath, nil)
			for _, c := range mei.http.Jar.Cookies(req.URL) {
				req.AddCookie(c)
			}
			res, err := transport.RoundTrip(req)
			<-busy
			if err != nil || res.StatusCode != 200 {
				t.Error("no stream", err)
				return
			}
			defer func() { _ = res.Body.Close() }()
			for lines := bufio.NewScanner(res.Body); lines.Scan(); {
				if strings.Contains(lines.Text(), "resync") {
					open.Add(1)
				} else if _, id, ok := strings.Cut(lines.Text(), `"contact","id":"`); ok {
					if count, ok := got.Load(strings.TrimSuffix(id, `"}`)); ok {
						count.(*atomic.Int64).Add(1)
					}
				}
			}
		}()
	}
	wait := func(what string, count *atomic.Int64) time.Duration {
		from := time.Now()
		for count.Load() < int64(n) {
			if time.Since(from) > 60*time.Second || t.Failed() {
				t.Fatalf("%s: only %d of %d", what, count.Load(), n)
			}
			time.Sleep(time.Millisecond)
		}
		return time.Since(from)
	}
	wait("open", &open)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("%d streams open after %v, %d MB in use with both ends in one process", n, time.Since(started).Round(time.Millisecond), (m.HeapInuse+m.StackInuse)>>20)
	for i := range 5 {
		marker := "load-" + strconv.Itoa(i)
		count := &atomic.Int64{}
		got.Store(marker, count)
		if _, err := s.db.Exec(t.Context(), "SELECT pg_notify('greetwell', $1)", "contact:"+marker); err != nil {
			t.Fatal(err)
		}
		t.Logf("a change reached all of them in %v", wait(marker, count).Round(time.Millisecond))
	}
}
