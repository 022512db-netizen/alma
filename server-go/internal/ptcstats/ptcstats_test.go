package ptcstats

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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
	isDefer("no file")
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
		"null":           `null`,
		"no updatedAt":   `{"totalRuns":1}`,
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
	// The spreads: defaults for missing totals, extra keys after them (array
	// indexes first), the file's available over true, daily null → [].
	write(`{"x":1,"updatedAt":"u","available":"no","7":"i","totalRuns":2,"daily":null}`)
	want = `{"7":"i","available":"no","totalRuns":2,"totalToolCalls":0,"totalResultTokens":0,"totalStdoutTokens":0,"totalSavedTokens":0,"daily":[],"updatedAt":"u","x":1}`
	if got := body(); got != want {
		t.Fatalf("spreads\n got %s\nwant %s", got, want)
	}
}
