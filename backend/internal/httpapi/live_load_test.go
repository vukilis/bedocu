package httpapi

// Load test of the live event stream: BEDOCU_LOAD_STREAMS=1000 opens 1000
// streams against one process and reports memory and goroutines per stream.
//
//	BEDOCU_LOAD_STREAMS=1000 go test ./internal/httpapi -run TestLoadEventStreams -count=1 -v
//
// (or `just loadtest-events 1000`).

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/events"
	"github.com/vukilis/bedocu/internal/live"
)

// memSnapshot is the live heap and goroutine stacks after a full GC.
func memSnapshot() (heap, stack uint64, goroutines int) {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc, m.StackInuse, runtime.NumGoroutine()
}

// readUntil reads conn into buf until the bytes read hold marker.
func readUntil(conn net.Conn, buf []byte, marker []byte) error {
	var seen []byte
	if err := conn.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return err
	}
	for !bytes.Contains(seen, marker) {
		n, err := conn.Read(buf)
		if err != nil {
			return err
		}
		seen = append(seen, buf[:n]...)
		if len(seen) > 4*len(marker) && len(seen) > 4096 {
			seen = seen[len(seen)-2048:] // keep the tail: the marker may span reads
		}
	}
	return nil
}

func TestLoadEventStreams(t *testing.T) {
	v := os.Getenv("BEDOCU_LOAD_STREAMS")
	if v == "" {
		t.Skip("set BEDOCU_LOAD_STREAMS=<n> to run the event stream load test")
	}
	n := 500
	if x, err := strconv.Atoi(v); err == nil && x > 0 {
		n = x
	}
	e := newLiveEnv(t, live.Options{MaxPerUser: n, MaxTotal: n})
	p := e.createProject(t, "alice", "Load")
	e.grant(t, "bob", p.ID, false)
	u, err := url.Parse(e.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Raw connections with no client goroutines and one shared read buffer,
	// so the deltas below are (almost only) the server's cost per stream.
	buf := make([]byte, 4096)
	conns := make([]net.Conn, 0, n)
	t.Cleanup(func() {
		for _, c := range conns {
			_ = c.Close()
		}
	})
	heap0, stack0, g0 := memSnapshot()
	start := time.Now()
	for i := range n {
		user := "alice"
		if i%2 == 1 {
			user = "bob"
		}
		c, err := net.Dial("tcp", u.Host)
		if err != nil {
			t.Fatalf("dial stream %d: %v", i, err)
		}
		conns = append(conns, c)
		req := "GET /api/v1/events HTTP/1.1\r\nHost: " + u.Host + "\r\nCookie: " + auth.CookieName + "=" + e.cookies[user] + "\r\n\r\n"
		if _, err := c.Write([]byte(req)); err != nil {
			t.Fatalf("stream %d: %v", i, err)
		}
		if err := readUntil(c, buf, []byte("event: hello")); err != nil {
			t.Fatalf("stream %d hello: %v", i, err)
		}
	}
	opened := time.Since(start)
	if got := e.hub.Streams(); got != n {
		t.Fatalf("%d streams open, want %d", got, n)
	}
	heap1, stack1, g1 := memSnapshot()

	// Fan out events; every stream must get the last one.
	const published = 100
	t0 := time.Now()
	for i := range published {
		e.bus.Publish(events.Event{
			Type: events.DocumentUpdated, ProjectID: p.ID, DocumentID: int64(1_000_000 + i),
			Fields: []string{"content"}, Meta: map[string]any{"title": "Load note " + strconv.Itoa(i)},
		})
	}
	marker := []byte(fmt.Sprintf(`"document_id":%d`, 1_000_000+published-1))
	for i, c := range conns {
		if err := readUntil(c, buf, marker); err != nil {
			t.Fatalf("stream %d: last event: %v", i, err)
		}
	}
	delivered := time.Since(t0)
	heap2, stack2, g2 := memSnapshot()

	per := func(a, b uint64) float64 { return float64(int64(b)-int64(a)) / float64(n) }
	t.Logf("streams: %d opened in %v (%.2f ms each, sequential)", n, opened.Round(time.Millisecond), float64(opened.Microseconds())/1000/float64(n))
	t.Logf("idle:    heap %.0f B/stream, stacks %.0f B/stream, %.2f goroutines/stream (%d → %d)",
		per(heap0, heap1), per(stack0, stack1), float64(g1-g0)/float64(n), g0, g1)
	t.Logf("events:  %d events × %d streams delivered in %v", published, n, delivered.Round(time.Millisecond))
	t.Logf("after:   heap %.0f B/stream, stacks %.0f B/stream, %.2f goroutines/stream",
		per(heap0, heap2), per(stack0, stack2), float64(g2-g0)/float64(n))
	t.Logf("total:   %.1f MB heap + %.1f MB stacks for %d streams",
		float64(int64(heap2)-int64(heap0))/(1<<20), float64(int64(stack2)-int64(stack0))/(1<<20), n)
	if resp := e.as("alice", http.MethodGet, "/api/v1/me", ""); resp.Code != http.StatusOK {
		t.Fatalf("API under load: %d", resp.Code)
	}
}
