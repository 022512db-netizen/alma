package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func g279c2Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

// TestG279c2AcpCaps: withAcpContextWindow — the window an agent reported
// over the declared one, the user's override over both, Claude Code's
// long-context marker, and the capabilities left alone when nothing differs.
func TestG279c2AcpCaps(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	s := &Server{cfg: Config{DataDir: dir}}
	row := g279c2Obj(t, `{"id":"a","type":"acp","acpCommand":"codex-acp"}`)
	caps := g279c2Obj(t, `{"contextWindow":100000,"maxOutputTokens":8000}`)
	win := func(c *jsonx.Object) any { return c.Val("contextWindow") }

	if c, why := s.acpCaps(row, nil, "a", "x", caps); why != "" || c != caps {
		t.Fatalf("declared: %v %q", c, why)
	}
	if err := os.WriteFile(filepath.Join(dir, acpsession.ReportedWindowsFile), []byte(`{"a:x":{"window":272000}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, why := s.acpCaps(row, nil, "a", "x", caps)
	if why != "" || win(c) != 272000.0 || c.Val("maxOutputTokens") != 8000.0 || win(caps) != 100000.0 {
		t.Fatalf("reported: %v %q", c, why)
	}
	stored := g279c2Obj(t, `{"id":"x","capabilityOverrides":{"contextWindow":64000}}`)
	if c, _ := s.acpCaps(row, stored, "a", "x", caps); win(c) != 64000.0 {
		t.Fatalf("override: %v", c)
	}
	if _, why := s.acpCaps(row, g279c2Obj(t, `{"capabilityOverrides":{"contextWindow":"big"}}`), "a", "x", caps); why == "" {
		t.Fatal("a window that is not a number")
	}
	cc := g279c2Obj(t, `{"id":"c","type":"acp","acpCommand":"claude-code-acp"}`)
	if c, _ := s.acpCaps(cc, g279c2Obj(t, `{"id":"opus[1m]"}`), "c", "opus[1m]", caps); win(c) != float64(acpsession.LongContextWindow) {
		t.Fatalf("long context: %v", c)
	}
}
