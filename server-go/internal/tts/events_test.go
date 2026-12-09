package tts

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
)

// fakeNodeEvents hands out the stream Node's route would: each open is a
// pipe the test writes to.
type fakeNodeEvents struct {
	mu    sync.Mutex
	opens chan *io.PipeWriter
	fail  int // opens that fail first
}

func (f *fakeNodeEvents) open(ctx context.Context) (io.ReadCloser, error) {
	f.mu.Lock()
	if f.fail > 0 {
		f.fail--
		f.mu.Unlock()
		return nil, context.DeadlineExceeded
	}
	f.mu.Unlock()
	pr, pw := io.Pipe()
	go func() { <-ctx.Done(); pw.CloseWithError(ctx.Err()) }()
	f.opens <- pw
	return pr, nil
}

func lines(t *testing.T, r *bufio.Reader, n int) []string {
	t.Helper()
	var out []string
	for len(out) < n {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("after %q: %v", out, err)
		}
		if l = strings.TrimRight(l, "\n"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func TestG183SpeechEvents(t *testing.T) {
	oldRetry, oldPing := eventsRetry, EventsPing
	eventsRetry, EventsPing = 10*time.Millisecond, time.Hour
	t.Cleanup(func() { eventsRetry, EventsPing = oldRetry, oldPing })

	e := newEnv(t)
	if e.r.Lookup(httptest.NewRequest(http.MethodGet, "/api/tts/speech/events", nil)) != nil {
		t.Fatal("Go serves the events with no relay")
	}
	f := &fakeNodeEvents{opens: make(chan *io.PipeWriter, 4), fail: 1}
	e.s.NodeEvents = f.open
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = e.s.speechEvents(w, r, nil, false)
	}))
	defer srv.Close()

	sub := func() (*bufio.Reader, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-cache" || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("%d %v", res.StatusCode, res.Header)
		}
		return bufio.NewReader(res.Body), func() { cancel(); res.Body.Close() }
	}
	a, closeA := sub()
	b, closeB := sub()
	if got := lines(t, a, 1); got[0] != "retry: 3000" {
		t.Fatalf("%q", got)
	}
	lines(t, b, 1)

	// One upstream for both, after the failed open; only its data lines
	// pass.
	up := <-f.opens
	io.WriteString(up, "retry: 3000\n\n: ping\n\ndata: {\"type\":\"engine-progress\",\"engine\":\"cosyvoice2\",\"percent\":12}\n\n")
	want := `data: {"type":"engine-progress","engine":"cosyvoice2","percent":12}`
	if got := lines(t, a, 1); got[0] != want {
		t.Fatalf("%q", got)
	}
	if got := lines(t, b, 1); got[0] != want {
		t.Fatalf("%q", got)
	}
	select {
	case <-f.opens:
		t.Fatal("a second upstream")
	case <-time.After(50 * time.Millisecond):
	}

	// Node restarted: the relay opens its stream again.
	up.Close()
	up = <-f.opens
	io.WriteString(up, "data: {\"type\":\"model-ready\",\"lang\":\"zh\"}\n\n")
	if got := lines(t, a, 1); got[0] != `data: {"type":"model-ready","lang":"zh"}` {
		t.Fatalf("%q", got)
	}
	lines(t, b, 1)

	// The last subscriber gone, the relay ends; the next starts it again.
	closeA()
	closeB()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.s.events.mu.Lock()
		n, running := len(e.s.events.subs), e.s.events.cancel != nil
		e.s.events.mu.Unlock()
		if n == 0 && !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("subs %d, relay running %v", n, running)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := up.Write([]byte("data: x\n\n")); err == nil {
		t.Error("the upstream outlived its subscribers")
	}
	c, closeC := sub()
	defer closeC()
	lines(t, c, 1)
	up = <-f.opens
	io.WriteString(up, "data: {\"type\":\"model-error\"}\n\n")
	if got := lines(t, c, 1); got[0] != `data: {"type":"model-error"}` {
		t.Fatalf("%q", got)
	}
}

func TestG183SpeechEventsPing(t *testing.T) {
	old := EventsPing
	EventsPing = 20 * time.Millisecond
	t.Cleanup(func() { EventsPing = old })
	e := newEnv(t)
	e.s.NodeEvents = func(ctx context.Context) (io.ReadCloser, error) { <-ctx.Done(); return nil, ctx.Err() }
	r := router.New("")
	e.s.Register(r)
	if r.Lookup(httptest.NewRequest(http.MethodGet, "/api/tts/speech/events", nil)) == nil {
		t.Fatal("no route with a relay")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = e.s.speechEvents(w, r, nil, false)
	}))
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := lines(t, bufio.NewReader(res.Body), 2); got[1] != ": ping" {
		t.Fatalf("%q", got)
	}
}
