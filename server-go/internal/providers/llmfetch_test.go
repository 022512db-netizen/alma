package providers

import (
	"database/sql"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/store"
)

func llmDB(t *testing.T, network string) func() *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data) VALUES ('default', ?)`, `{"network":`+network+`}`); err != nil {
		t.Fatal(err)
	}
	return func() *sql.DB { return db }
}

func TestNormalizeLLMTimer(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{math.NaN(), 300000}, {0, 0}, {-5, 0}, {5, 10000}, {60000, 60000}, {1e9, 3600000},
	} {
		if got := normalizeLLMTimer(c.in, 300000); got != c.want {
			t.Errorf("normalizeLLMTimer(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	s := normalizeNetwork(nil, false)
	if s.LLMTimeoutMs != 300000 || s.RequestLog {
		t.Fatalf("defaults: %+v", s)
	}
}

func TestLLMFetchHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	// llmTimeout clamps up to 10s; a test cannot wait that long, so drive
	// the clamp path through the setting and the timer through a short one.
	s := normalizeNetwork(nil, false)
	if s.LLMTimeoutMs != 300000 {
		t.Fatal(s.LLMTimeoutMs)
	}
	if got := llmTimeoutMessage(10000); !strings.HasPrefix(got, "Request timeout: no response headers within 10s (per-request timeout; AI generation uses network.llmTimeout") || !strings.Contains(got, "10s–1h, 0 = no limit)") {
		t.Fatal(got)
	}
	var lines []string
	var mu sync.Mutex
	dir := t.TempDir()
	f := LLMFetch(LLMFetchOptions{DB: llmDB(t, `{"llmTimeout":10000,"requestLog":true}`), DataDir: dir,
		Debug: func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() }})
	req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader("{}"))
	start := time.Now()
	_, err := f(req)
	if err == nil || err.Error() != llmTimeoutMessage(10000) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d < 9*time.Second || d > 15*time.Second {
		t.Fatalf("timed out after %v", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 1 || !strings.Contains(lines[0], "POST "+req.URL.Host+"/v1/chat/completions attempt 1/1 timeout=10000ms -> FAILED after") || !strings.HasSuffix(lines[0], ": header timeout") {
		t.Fatalf("lines = %q", lines)
	}
	b, _ := os.ReadFile(filepath.Join(dir, requestLogFile))
	if string(b) != lines[0]+"\n" {
		t.Fatalf("log file = %q", b)
	}
}

func TestLLMFetchOK(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		w.WriteHeader(201)
		io.WriteString(w, "data: x\n\n")
	}))
	defer srv.Close()
	var lines []string
	f := LLMFetch(LLMFetchOptions{DB: llmDB(t, `{"llmTimeout":0,"requestLog":true,"userAgent":"Custom/1"}`),
		Debug: func(l string) { lines = append(lines, l) }})
	req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
	req.Header.Set("User-Agent", "sdk")
	resp, err := f(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 201 || string(b) != "data: x\n\n" {
		t.Fatal(resp.StatusCode, string(b))
	}
	// Loopback keeps the caller's UA (Node: UA override only off-loopback).
	if ua != "sdk" {
		t.Fatalf("ua = %q", ua)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "GET "+req.URL.Host+"/x attempt 1/1 timeout=0ms -> HTTP 201 headers in ") {
		t.Fatalf("lines = %q", lines)
	}

	// requestLog off: nothing logged.
	lines = nil
	f = LLMFetch(LLMFetchOptions{DB: llmDB(t, `{}`), Debug: func(l string) { lines = append(lines, l) }})
	req, _ = http.NewRequest("GET", srv.URL+"/x", nil)
	resp, err = f(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(lines) != 0 {
		t.Fatalf("lines = %q", lines)
	}
}

// C3: a call's own x-alma-timeout-ms replaces network.llmTimeout, and
// neither hint header reaches the provider (takeFetchHintHeaders).
func TestLLMFetchHintHeaders(t *testing.T) {
	var seen http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	var lines []string
	f := LLMFetch(LLMFetchOptions{DB: llmDB(t, `{"llmTimeout":0,"requestLog":true}`), Debug: func(l string) { lines = append(lines, l) }})
	for _, c := range []struct{ hint, want string }{{"300000", "300000"}, {"500", "1000"}, {"0", "0"}, {"-1", "0"}, {"x", "0"}} {
		lines = nil
		req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader("{}"))
		req.Header.Set("x-alma-timeout-ms", c.hint)
		req.Header.Set("x-alma-retry-attempts", "0")
		resp, err := f(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if seen.Get("X-Alma-Timeout-Ms") != "" || seen.Get("X-Alma-Retry-Attempts") != "" {
			t.Fatalf("hint headers sent: %v", seen)
		}
		if req.Header.Get("x-alma-timeout-ms") != c.hint {
			t.Fatal("the caller's request was changed")
		}
		if len(lines) != 1 || !strings.Contains(lines[0], "attempt 1/1 timeout="+c.want+"ms -> HTTP 200") {
			t.Fatalf("hint %s: lines = %q", c.hint, lines)
		}
	}
}
