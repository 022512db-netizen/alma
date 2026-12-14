package herdr

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

func TestB62DescribeCommand(t *testing.T) {
	for _, c := range []struct{ in, name, desc, hint string }{
		{"Review the diff\nmore", "", "Review the diff", ""},
		{"# Title\n\n<!-- c -->\n  first line  \n", "", "first line", ""},
		{"---\ndescription: \"Quoted\"\nargument-hint: <file>\nname: x\n---\nbody", "x", "Quoted", "<file>"},
		{"---\r\nDescription: 'one'\r\n---\r\nbody", "", "one", ""},
		{"---\ndescription: |\n  long\n---\nBody line", "", "Body line", ""},
		{"---\ndescription:\n---\nBody", "", "Body", ""},
		{"---\ndescription: ''\n---\nBody", "", "", ""},
		{"---\nno end\nBody", "", "---", ""},
		{"---\n---\nBody", "", "---", ""},
		{"---\ndescription: a\rb\n---\nBody", "", "Body", ""},
		{"\ufeff---\ndescription: d\n---\n", "", "---", ""},
	} {
		name, desc, hint, ok := describeCommand(c.in)
		if !ok || name != c.name || desc != c.desc || hint != c.hint {
			t.Errorf("%q: %q %q %q %v", c.in, name, desc, hint, ok)
		}
	}
	long := strings.Repeat("a", 199) + "😀"
	if _, _, _, ok := describeCommand(long); ok {
		t.Fatal("a split surrogate pair is Node's")
	}
	if _, d, _, ok := describeCommand(strings.Repeat("é", 250)); !ok || d != strings.Repeat("é", 200) {
		t.Fatalf("cut %d %v", len(d), ok)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestB62Commands(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	write(t, filepath.Join(proj, ".claude/commands/review.md"), "Review it")
	write(t, filepath.Join(proj, ".claude/commands/fe/lint.MD"), "---\nargument-hint: <path>\n---\nLint")
	write(t, filepath.Join(proj, ".claude/commands/.hidden.md"), "x")
	write(t, filepath.Join(proj, ".claude/skills/web/SKILL.md"), "---\nname: web-search\ndescription: Search\n---\n")
	write(t, filepath.Join(proj, ".claude/skills/bad/SKILL.md"), "---\nname: bad name\n---\nBad")
	os.MkdirAll(filepath.Join(proj, ".claude/skills/empty"), 0o755)
	write(t, filepath.Join(home, ".claude/commands/review.md"), "User review")
	write(t, filepath.Join(home, ".claude/commands/user.md"), "User")
	write(t, filepath.Join(home, ".codex/prompts/p.md"), "Prompt")
	write(t, filepath.Join(home, ".codex/prompts/sub/q.md"), "nested is not read")
	write(t, filepath.Join(home, ".pi/agent/skills/s/SKILL.md"), "Pi skill")

	var cwd string
	found := true
	s := &Service{PaneCwd: func(_ context.Context, pane string) (string, bool, error) {
		if pane != "p1" {
			return "", found, nil
		}
		return cwd, found, nil
	}}
	reg := router.New("")
	s.Register(reg)
	get := func(target string) string {
		t.Helper()
		w := want(t, reg, "GET", target, "", "", 200)
		return strings.TrimSpace(w.Body.String())
	}
	cwd = proj
	if got := get("/api/herdr/commands?agent=claude&pane=p1"); got != `{"commands":[{"name":"fe:lint","description":"Lint","hint":"<path>","source":"command"},`+
		`{"name":"review","description":"Review it","source":"command"},`+
		`{"name":"bad","description":"Bad","source":"skill"},`+
		`{"name":"web-search","description":"Search","source":"skill"},`+
		`{"name":"user","description":"User","source":"command"}]}` {
		t.Fatal(got)
	}
	// Lazy new chat has no pane yet: an absolute cwd= resolves project commands/skills (Discord: humorce).
	if got := get("/api/herdr/commands?agent=claude&cwd=" + url.QueryEscape(proj)); got != `{"commands":[{"name":"fe:lint","description":"Lint","hint":"<path>","source":"command"},`+
		`{"name":"review","description":"Review it","source":"command"},`+
		`{"name":"bad","description":"Bad","source":"skill"},`+
		`{"name":"web-search","description":"Search","source":"skill"},`+
		`{"name":"user","description":"User","source":"command"}]}` {
		t.Fatalf("cwd fallback: %s", got)
	}
	// Relative cwd is ignored (falls back to user-only commands).
	if got := get("/api/herdr/commands?agent=claude&cwd=relative/dir"); got != `{"commands":[{"name":"review","description":"User review","source":"command"},{"name":"user","description":"User","source":"command"}]}` {
		t.Fatalf("relative cwd should be ignored: %s", got)
	}
	if got := get("/api/herdr/commands?agent=codex"); got != `{"commands":[{"name":"prompts:p","description":"Prompt","source":"prompt"}]}` {
		t.Fatal(got)
	}
	if got := get("/api/herdr/commands?agent=pi"); got != `{"commands":[{"name":"skill:s","description":"Pi skill","source":"skill"}]}` {
		t.Fatal(got)
	}
	write(t, filepath.Join(proj, ".omp/commands/ship.md"), "Ship it")
	write(t, filepath.Join(home, ".omp/agent/prompts/fix.md"), "Fix the bug")
	write(t, filepath.Join(home, ".omp/agent/skills/s/SKILL.md"), "omp skill")
	write(t, filepath.Join(home, ".agents/skills/shared/SKILL.md"), "Shared skill")
	if got := get("/api/herdr/commands?agent=omp&pane=p1"); got != `{"commands":[{"name":"ship","description":"Ship it","source":"command"},`+
		`{"name":"fix","description":"Fix the bug","source":"prompt"},`+
		`{"name":"skill:s","description":"omp skill","source":"skill"},`+
		`{"name":"skill:shared","description":"Shared skill","source":"skill"},`+
		`{"name":"fe:lint","description":"Lint","hint":"<path>","source":"command"},`+
		`{"name":"review","description":"Review it","source":"command"},`+
		`{"name":"skill:bad","description":"Bad","source":"skill"},`+
		`{"name":"skill:web-search","description":"Search","source":"skill"},`+
		`{"name":"user","description":"User","source":"command"}]}` {
		t.Fatal(got)
	}
	if got := get("/api/herdr/commands?agent=x"); got != `{"commands":[]}` {
		t.Fatal(got)
	}
	t.Setenv("CODEX_HOME", "rel")
	if _, err := do(t, reg, "GET", "/api/herdr/commands?agent=codex", "", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("relative CODEX_HOME: %v", err)
	}
	for _, target := range []string{"/api/herdr/commands?agent=claude&agent=pi", "/api/herdr/commands?agent[a]=1"} {
		if _, err := do(t, reg, "GET", target, "", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", target, err)
		}
	}
	found = false
	if _, err := do(t, reg, "GET", "/api/herdr/commands?agent=x", "", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no herdr service: %v", err)
	}
}

func TestB62PaneFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix paths")
	}
	proj := t.TempDir()
	outside := t.TempDir()
	write(t, filepath.Join(proj, "a.txt"), "hello")
	write(t, filepath.Join(proj, "img.png"), "PNG")
	write(t, filepath.Join(proj, "x.weird"), "?")
	write(t, filepath.Join(outside, "secret.txt"), "no")
	os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(proj, "leak.txt"))
	var cwd string
	s := &Service{PaneCwd: func(context.Context, string) (string, bool, error) { return cwd, true, nil }}
	reg := router.New("")
	s.Register(reg)
	want(t, reg, "GET", "/api/herdr/files?pane=p", "", "", 404)
	cwd = proj
	for _, c := range []struct {
		target string
		status int
		body   string
	}{
		{"/api/herdr/files/content?pane=p&path=a.txt", 200, `{"content":"hello","language":"plaintext","size":5,"tooLarge":false,"truncated":false}`},
		{"/api/herdr/files/content?pane=p&path=/a.txt&maxBytes=2", 200, `{"content":"he","language":"plaintext","size":5,"tooLarge":false,"truncated":true}`},
		{"/api/herdr/files/content?pane=p&path=leak.txt", 404, `{"error":"File not found"}`},
		{"/api/herdr/files/content?pane=p&path=../x", 404, `{"error":"File not found"}`},
		{"/api/herdr/files/binary?pane=p&path=", 404, `{"error":"File not found"}`},
	} {
		w := want(t, reg, "GET", c.target, "", "", c.status)
		if got := strings.TrimSpace(w.Body.String()); got != c.body {
			t.Fatalf("%s: %s", c.target, got)
		}
	}
	w := want(t, reg, "GET", "/api/herdr/files/binary?pane=p&path=img.png", "", "", 200)
	if w.Body.String() != "PNG" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("binary %v %q", w.Header(), w.Body.String())
	}
	if w := want(t, reg, "GET", "/api/herdr/files/binary?pane=p&path=x.weird", "", "", 200); w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("unknown type: %v", w.Header())
	}
	etag := w.Header().Get("ETag")
	if rw, err := do(t, reg, "GET", "/api/herdr/files/binary?pane=p&path=img.png", "", "", "Range", "bytes=0-1"); err != nil || rw.Code != 206 || rw.Body.String() != "PN" {
		t.Fatalf("range: %d %q %v", rw.Code, rw.Body.String(), err)
	}
	if rw, err := do(t, reg, "GET", "/api/herdr/files/binary?pane=p&path=img.png", "", "", "If-None-Match", etag); err != nil || rw.Code != 304 || rw.Body.Len() != 0 {
		t.Fatalf("revalidate: %d %q %v", rw.Code, rw.Body.String(), err)
	}
	if rw, err := do(t, reg, "HEAD", "/api/herdr/files/binary?pane=p&path=img.png", "", ""); err != nil || rw.Code != 200 || rw.Body.Len() != 0 || rw.Header().Get("Content-Length") != "3" {
		t.Fatalf("head: %d %d %v %v", rw.Code, rw.Body.Len(), rw.Header(), err)
	}
	// No database: a local folder (G312).
	want(t, reg, "GET", "/api/herdr/files?pane=p", "", "", 200)
	cwd = "no-such-relative-folder"
	want(t, reg, "GET", "/api/herdr/files?pane=p", "", "", 404)
}

// Claude Code's plugins: an installed one's skills and commands are typed
// under its name, one switched off is left out, a project's only in that
// project (Discord: edc).
func TestClaudePluginCommands(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	config := filepath.Join(home, ".claude")
	cache := filepath.Join(config, "plugins", "cache", "mkt")
	write := func(f, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	jsonPath := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }
	pack := filepath.Join(cache, "skills-pack", "1.0")
	write(filepath.Join(pack, ".claude-plugin", "plugin.json"), `{"name":"mattpocock-skills"}`)
	write(filepath.Join(pack, "skills", "grill-me", "SKILL.md"), "---\nname: grill-me\ndescription: Grill me\n---\n")
	write(filepath.Join(pack, "commands", "tidy.md"), "---\ndescription: Tidy\n---\n")
	off := filepath.Join(cache, "off", "1.0")
	write(filepath.Join(off, "skills", "nope", "SKILL.md"), "---\ndescription: Off\n---\n")
	mine := filepath.Join(cache, "mine", "1.0")
	write(filepath.Join(mine, "skills", "local", "SKILL.md"), "---\ndescription: Here only\n---\n")
	proj := filepath.Join(base, "proj")
	write(filepath.Join(config, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{`+
		`"skills-pack@mkt":[{"scope":"user","installPath":"`+jsonPath(pack)+`"}],`+
		`"off@mkt":[{"scope":"user","installPath":"`+jsonPath(off)+`"}],`+
		`"mine@mkt":[{"scope":"project","projectPath":"`+jsonPath(proj)+`","installPath":"`+jsonPath(mine)+`"}]}}`)
	write(filepath.Join(config, "settings.json"), `{"enabledPlugins":{"skills-pack@mkt":true,"off@mkt":false}}`)
	names := func(cwd string) map[string]bool {
		list, ok := listAgentCommands("claude", commandRoots{home: home, cwd: cwd})
		if !ok {
			t.Fatal("not Node's answer")
		}
		m := map[string]bool{}
		for _, c := range list {
			m[c.name] = true
		}
		return m
	}
	got := names(filepath.Join(base, "elsewhere"))
	if !got["mattpocock-skills:grill-me"] || !got["mattpocock-skills:tidy"] {
		t.Fatalf("plugin's own missing: %v", got)
	}
	if got["off:nope"] || got["mine:local"] {
		t.Fatalf("a switched-off or other project's plugin listed: %v", got)
	}
	if !names(filepath.Join(proj, "src"))["mine:local"] {
		t.Fatal("the project's plugin is missing in the project")
	}
}
