package tasks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, m *Mirror, body string) {
	t.Helper()
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest(http.MethodPost, MirrorPath, strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("push: %d %s", w.Code, w.Body)
	}
}

func TestMirror(t *testing.T) {
	m := &Mirror{}
	if m.Ready() {
		t.Fatal("ready before the snapshot")
	}
	post(t, m, `{"records":[{"id":"early","text":"{}","listText":"{}"}]}`)
	post(t, m, `{"snapshot":true,"records":[{"id":"b","text":"{\"id\":\"b\",\"messages\":[]}","listText":"{\"id\":\"b\"}"},{"id":"a","text":"{\"id\":\"a\"}","listText":"{\"id\":\"a\"}"}]}`)
	if !m.Ready() {
		t.Fatal("not ready after the snapshot")
	}
	if _, ok := m.Get("early"); ok {
		t.Fatal("the snapshot keeps a record it does not hold")
	}
	post(t, m, `{"records":[{"id":"c","text":"{\"id\":\"c\"}","listText":"{\"id\":\"c\"}","running":true},{"id":"b","text":"{\"id\":\"b\",\"v\":2}","listText":"{\"id\":\"b\",\"v\":2}"}]}`)
	if got := m.List(); got != `[{"id":"b","v":2},{"id":"a"},{"id":"c"}]` {
		t.Fatalf("list %s", got)
	}
	if txt, ok := m.Get("b"); !ok || txt != `{"id":"b","v":2}` {
		t.Fatalf("get b %q %v", txt, ok)
	}
	if !m.Running("c") || m.Running("a") {
		t.Fatal("running flags")
	}

	// WaitAgent: at once when nothing runs, on the change otherwise.
	start := time.Now()
	m.WaitAgent(context.Background(), "a", time.Minute)
	if time.Since(start) > time.Second {
		t.Fatal("waited for an agent that is not running")
	}
	done := make(chan struct{})
	go func() { m.WaitAgent(context.Background(), "c", time.Minute); close(done) }()
	time.Sleep(50 * time.Millisecond)
	post(t, m, `{"records":[{"id":"a","text":"{\"id\":\"a\",\"x\":1}","listText":"{}"}]}`)
	select {
	case <-done:
		t.Fatal("an unrelated change ended the wait")
	case <-time.After(50 * time.Millisecond):
	}
	post(t, m, `{"running":{"c":false}}`)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not end when the agent stopped")
	}
	start = time.Now()
	post(t, m, `{"running":{"c":true}}`)
	m.WaitAgent(context.Background(), "c", 30*time.Millisecond)
	if d := time.Since(start); d < 25*time.Millisecond || d > 5*time.Second {
		t.Fatalf("timeout wait took %v", d)
	}
}
