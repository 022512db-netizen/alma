package server

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/nodechild"
)

// G342: wake reasons keep code words only. Every value here is made up.
func TestG342CleanWakeReason(t *testing.T) {
	for _, c := range []struct{ in, kind, want string }{
		{"boot: plugins enabled", "boot", "boot: plugins enabled"},
		{"route personal", "route", "route personal"},
		{"bridge nodebridge.(*Client).PluginModels <- providers.(*Service).Models", "bridge", "bridge nodebridge.(*Client).PluginModels <- providers.(*Service).Models"},
		{"proxy GET /api/threads/:id/messages", "proxy", "proxy GET /api/threads/:id/messages"},
		{"proxy PUT /api/workspaces/:id/files/Users/someone/Notes/Plan.md", "proxy", "proxy PUT /api/workspaces/:id/files/…"},
		{"proxy GET /api/herdr/files", "proxy", "proxy GET /api/herdr/files"},
		{"proxy GET /api/skills/my-secret-skill/files", "proxy", "proxy GET /api/skills/:x/files"},
		{"proxy GET /api/a/b/c/d/e/f/g/h", "proxy", "proxy GET /api/:x/:x/:x/:x/:x/…"},
		{"team member dial tcp mybox.local: refused", "team", "team member dial tcp :host: refused"},
		{"boot: hooks.json unknown (no HOME)", "boot", "boot: hooks.json unknown (no HOME)"},
		{"boot: cron notes.json at example.invalid", "boot", "boot: cron :host at :host"},
		{"bridge nodebridge.(*Client).ActivityMemoryPush <- activity.(*Service).pushMemory.func1", "bridge", "bridge nodebridge.(*Client).ActivityMemoryPush <- activity.(*Service).pushMemory.func1"},
		{"ws /ws/threads generate", "ws", "ws /ws/threads generate"},
		{"boot: team tables: open /Users/someone/x.db: disk full", "boot", "boot: team tables"},
		{"team host: listen: listen tcp 192.0.2.7:23010: bind: in use", "team", "team host"},
		{"remote host report 6f1c2d3e-0000-4a4a-8b8b-123456789abc", "remote", "remote host report"},
		{"go-started send turn_run: thread 6f1c2d3e-0000-4a4a-8b8b-123456789abc", "go-started", "go-started send turn_run: thread :id"},
		{"settings telegram at 198.51.100.4", "settings", "settings telegram at :addr"},
		{"herdr online C:\\Users\\someone", "herdr", "herdr online :path"},
		{"route personal t@example.invalid", "route", "route personal :path"},
		{"go turn bash gate abc123def456ghi", "go", "go turn bash gate :id"},
		{"", "other", ""},
	} {
		kind, got := cleanWakeReason(c.in)
		if kind != c.kind || got != c.want {
			t.Errorf("%q: %q %q, want %q %q", c.in, kind, got, c.kind, c.want)
		}
	}
	long := "go-started send " + strings.Repeat("é", 200)
	if _, got := cleanWakeReason(long); len(got) > 160 || !strings.HasPrefix(got, "go-started send é") || !utf8.ValidString(got) {
		t.Fatalf("cut: %d %q", len(got), got)
	}
}

func TestG342WakeRing(t *testing.T) {
	w := newWakeRing()
	at := time.UnixMilli(1_700_000_000_000)
	w.now = func() time.Time { return at }
	w.add("boot: plugins enabled")
	w.add("route personal")
	run, seq, list := w.since("", 0)
	if run == "" || seq != 2 || len(list) != 2 || list[0].Kind != "boot" || list[1].Seq != 2 || list[1].At != at.UnixMilli() {
		t.Fatalf("%s %d %+v", run, seq, list)
	}
	if _, _, l := w.since(run, 1); len(l) != 1 || l[0].Reason != "route personal" {
		t.Fatalf("after 1: %+v", l)
	}
	if _, _, l := w.since("another run", 2); len(l) != 2 {
		t.Fatalf("other run: %+v", l)
	}
	for i := 0; i < wakeRingMax+10; i++ {
		w.add("route cron")
	}
	if _, seq, l := w.since(run, 0); seq != wakeRingMax+12 || len(l) != wakeRingMax || l[0].Seq != 13 {
		t.Fatalf("ring: %d %d %d", seq, len(l), l[0].Seq)
	}
}

// The child's Demand tells the ring once per wake; the route hands it out.
func TestG342NodeWakesRoute(t *testing.T) {
	t.Setenv("ALMA_GO_NODE_WAKES", "")
	s := &Server{}
	cfg := nodechild.Config{Lazy: true, Script: "never-run.mjs", Logf: func(string, ...any) {}}
	var told []string
	cfg.OnWake = func(r string) { told = append(told, r) }
	s.nodeWakes = s.wireNodeWakes(&cfg)
	child := nodechild.New(cfg) // never run
	child.Demand("route personal")
	child.Demand("route cron") // already demanded: no wake
	if len(told) != 1 || told[0] != "route personal" {
		t.Fatalf("earlier hook: %v", told)
	}

	get := func(q string) map[string]any {
		rec := httptest.NewRecorder()
		if err := s.nodeWakesRoute(rec, httptest.NewRequest(http.MethodGet, "/api/server/node-wakes"+q, nil), nil, false); err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := get("")
	wakes, _ := out["wakes"].([]any)
	run, _ := out["run"].(string)
	if len(wakes) != 1 || out["seq"] != float64(1) || run == "" {
		t.Fatalf("%v", out)
	}
	if w := wakes[0].(map[string]any); w["kind"] != "route" || w["reason"] != "route personal" {
		t.Fatalf("%v", w)
	}
	if out := get("?run=" + run + "&after=1"); len(out["wakes"].([]any)) != 0 {
		t.Fatalf("after: %v", out)
	}

	t.Setenv("ALMA_GO_NODE_WAKES", "0")
	off := &Server{}
	off.nodeWakes = off.wireNodeWakes(&nodechild.Config{})
	rec := httptest.NewRecorder()
	if err := off.nodeWakesRoute(rec, httptest.NewRequest(http.MethodGet, "/api/server/node-wakes", nil), nil, false); err != nil || rec.Code != http.StatusNotFound {
		t.Fatalf("off: %v %d", err, rec.Code) // never deferred: that would wake Node
	}
}

var g342Update = flag.Bool("g342update", false, "rewrite g342_routewords.go from contract/ROUTES.md")

// routeWords holds every fixed segment of contract/ROUTES.md (a missing
// one only reads as ":x"); -g342update writes the file again.
func TestG342RouteWords(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "ROUTES.md"))
	if err != nil {
		t.Skip("no ROUTES.md:", err)
	}
	set := map[string]bool{}
	for _, m := range regexp.MustCompile("`(/[^`]*)`").FindAllStringSubmatch(string(b), -1) {
		for _, seg := range strings.Split(m[1], "/") {
			if regexp.MustCompile(`^[a-z][a-z0-9_-]*$`).MatchString(seg) {
				set[seg] = true
			}
		}
	}
	words := make([]string, 0, len(set))
	for w := range set {
		words = append(words, w)
	}
	sort.Strings(words)
	if *g342Update {
		var lines []string
		cur := ""
		for _, w := range words {
			if cur != "" && len(cur)+len(w)+1 > 70 {
				lines = append(lines, cur)
				cur = ""
			}
			cur = strings.TrimSpace(cur + " " + w)
		}
		lines = append(lines, cur)
		src, _ := os.ReadFile("g342_routewords.go")
		head, _, _ := strings.Cut(string(src), "const routeWordList")
		var out strings.Builder
		out.WriteString(head + "const routeWordList = \"\" +\n")
		for i, l := range lines {
			out.WriteString("\t\"" + l + " \"")
			if i < len(lines)-1 {
				out.WriteString(" +")
			}
			out.WriteString("\n")
		}
		if err := os.WriteFile("g342_routewords.go", []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var missing []string
	for _, w := range words {
		if !routeWords[w] {
			missing = append(missing, w)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("routeWords misses %v: go test -run TestG342RouteWords -g342update ./internal/server", missing)
	}
}
