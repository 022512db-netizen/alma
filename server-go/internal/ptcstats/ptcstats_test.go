package ptcstats

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestStats(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	reg := router.New("")
	Register(reg)
	p, _ := statsPath()
	isDefer := func(what string) {
		t.Helper()
		if _, err := routetest.Do(t, reg, "GET", "/api/ptc/stats", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: err = %v, want defer", what, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for what, s := range map[string]string{
		"not JSON":       `{`,
		"array":          `[]`,
		"day not object": `{"updatedAt":"u","daily":{"a":null}}`,
		"day no date":    `{"updatedAt":"u","daily":{"a":{}}}`,
		"same dates":     `{"updatedAt":"u","daily":{"a":{"date":"d"},"b":{"date":"d"}}}`,
		"daily string":   `{"updatedAt":"u","daily":"ab"}`,
		"lone surrogate": `{"updatedAt":"\ud800"}`,
		"bad UTF-8":      "{\"updatedAt\":\"\xff\"}",
	} {
		write(s)
		isDefer(what)
	}

	body := func() string {
		t.Helper()
		w, err := routetest.Do(t, reg, "GET", "/api/ptc/stats", "")
		if err != nil || w.Code != 200 {
			t.Fatalf("%v %d %s", err, w.Code, w.Body)
		}
		return w.Body.String()
	}
	// What recordRun writes (JSON.stringify of the store).
	write(`{"totalRuns":3,"totalToolCalls":7,"totalResultTokens":900,"totalStdoutTokens":100,"totalSavedTokens":800,` +
		`"daily":{"2026-01-02":{"date":"2026-01-02","runs":1,"toolCalls":2,"savedTokens":300},"2026-01-03":{"date":"2026-01-03","runs":2,"toolCalls":5,"savedTokens":500}},"updatedAt":"2026-01-03T00:00:00.000Z"}`)
	want := `{"available":true,"totalRuns":3,"totalToolCalls":7,"totalResultTokens":900,"totalStdoutTokens":100,"totalSavedTokens":800,` +
		`"daily":[{"date":"2026-01-03","runs":2,"toolCalls":5,"savedTokens":500},{"date":"2026-01-02","runs":1,"toolCalls":2,"savedTokens":300}],"updatedAt":"2026-01-03T00:00:00.000Z"}`
	if got := body(); got != want {
		t.Fatalf("stats\n got %s\nwant %s", got, want)
	}
	// G440: load()'s emptyData(), one updatedAt while the file stays as it is.
	os.Remove(p)
	Now = func() time.Time { return time.Date(2026, 1, 4, 5, 6, 7, 8e6, time.UTC) }
	t.Cleanup(func() { Now = time.Now })
	empty := `{"available":true,"totalRuns":0,"totalToolCalls":0,"totalResultTokens":0,"totalStdoutTokens":0,"totalSavedTokens":0,"daily":[],"updatedAt":"2026-01-04T05:06:07.008Z"}`
	if got := body(); got != empty {
		t.Fatalf("no file\n got %s\nwant %s", got, empty)
	}
	Now = func() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) }
	if got := body(); got != empty {
		t.Fatalf("no file, again\n got %s", got)
	}
	write(`null`)
	if got := body(); got != strings.Replace(empty, "2026-01-04T05:06:07.008Z", "2027-01-01T00:00:00.000Z", 1) {
		t.Fatalf("null\n got %s", got)
	}
	write(`{"totalRuns":1,"x":2}`)
	want = `{"available":true,"totalRuns":1,"totalToolCalls":0,"totalResultTokens":0,"totalStdoutTokens":0,"totalSavedTokens":0,"daily":[],"updatedAt":"2027-01-01T00:00:00.000Z","x":2}`
	os.Chtimes(p, time.Unix(1e9, 0), time.Unix(1e9, 0))
	if got := body(); got != want {
		t.Fatalf("no updatedAt\n got %s\nwant %s", got, want)
	}

	// The spreads: defaults for missing totals, extra keys after them (array
	// indexes first), the file's available over true, daily null → [].
	write(`{"x":1,"updatedAt":"u","available":"no","7":"i","totalRuns":2,"daily":null}`)
	want = `{"7":"i","available":"no","totalRuns":2,"totalToolCalls":0,"totalResultTokens":0,"totalStdoutTokens":0,"totalSavedTokens":0,"daily":[],"updatedAt":"u","x":1}`
	if got := body(); got != want {
		t.Fatalf("spreads\n got %s\nwant %s", got, want)
	}
}

// RecordRun is recordRun over the file: Node's keys first, the file's
// own kept, daily null reset, today's UTC row.
func TestRecordRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	defer func(n func() time.Time) { Now = n }(Now)
	Now = func() time.Time { return time.Date(2026, 11, 22, 23, 30, 0, 5e6, time.FixedZone("x", -3600)) }
	p, _ := statsPath()
	if !RecordRun(2, 100, 30) {
		t.Fatal("first run")
	}
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	want := `{"totalRuns":1,"totalToolCalls":2,"totalResultTokens":100,"totalStdoutTokens":30,"totalSavedTokens":70,"daily":{"2026-11-23":{"date":"2026-11-23","runs":1,"toolCalls":2,"savedTokens":70}},"updatedAt":"2026-11-23T00:30:00.005Z"}`
	if got := read(); got != want {
		t.Fatalf("first\n got %s\nwant %s", got, want)
	}
	if err := os.WriteFile(p, []byte(`{"x":1,"totalRuns":4,"daily":null}`), 0o644); err != nil {
		t.Fatal(err)
	}
	RecordRun(0, 10, 40)
	want = `{"totalRuns":5,"totalToolCalls":0,"totalResultTokens":10,"totalStdoutTokens":40,"totalSavedTokens":0,"daily":{"2026-11-23":{"date":"2026-11-23","runs":1,"toolCalls":0,"savedTokens":0}},"updatedAt":"2026-11-23T00:30:00.005Z","x":1}`
	if got := read(); got != want {
		t.Fatalf("spread\n got %s\nwant %s", got, want)
	}
	if m, _ := filepath.Glob(p + ".tmp-*"); len(m) != 0 {
		t.Fatalf("tmp left: %v", m)
	}
}

// G3c step 4b: Node's runs are written here (one writer).
func TestServeRecord(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	defer func(n func() time.Time) { Now = n }(Now)
	Now = func() time.Time { return time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC) }
	p, _ := statsPath()
	post := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, RecordPath, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ServeRecord(w, req)
		return w.Code
	}
	if c := post(`{"toolCalls":3,"resultTokens":500,"stdoutTokens":20}`); c != http.StatusNoContent {
		t.Fatalf("status %d", c)
	}
	b, _ := os.ReadFile(p)
	want := `{"totalRuns":1,"totalToolCalls":3,"totalResultTokens":500,"totalStdoutTokens":20,"totalSavedTokens":480,"daily":{"2026-11-22":{"date":"2026-11-22","runs":1,"toolCalls":3,"savedTokens":480}},"updatedAt":"2026-11-22T10:00:00.000Z"}`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
	for _, bad := range []string{`{"toolCalls":1.5,"resultTokens":1,"stdoutTokens":1}`, `{"toolCalls":1,"resultTokens":-1,"stdoutTokens":1}`, `{"toolCalls":1}`, `[]`} {
		if c := post(bad); c != http.StatusBadRequest {
			t.Errorf("%s: status %d", bad, c)
		}
	}
	env := RecordChildEnv([]string{"A=1", RecordEnv + "=old"}, "http://127.0.0.1:9/")
	if strings.Join(env, " ") != "A=1 "+RecordEnv+"=http://127.0.0.1:9"+RecordPath {
		t.Errorf("env = %q", env)
	}
	t.Setenv("ALMA_NODE_PTC_STATS", "1")
	if env := RecordChildEnv([]string{RecordEnv + "=old"}, "http://x"); len(env) != 0 {
		t.Errorf("kill switch env = %q", env)
	}
}
