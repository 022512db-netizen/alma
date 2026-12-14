package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A newly opened lazy Herdr chat tab has no pane yet, so its composer must
// fetch custom, plugin and project slash commands using the workspace cwd
// before the first message is sent (Discord: humorce).
func TestHdsLazyComposerLoadsCustomSlashCommands(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	const wantCwd = "/Users/dev/my-repo"

	var mu sync.Mutex
	var gotAgent, gotPane, gotCwd string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/herdr/commands":
			mu.Lock()
			gotAgent = r.URL.Query().Get("agent")
			gotPane = r.URL.Query().Get("pane")
			gotCwd = r.URL.Query().Get("cwd")
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"commands": []map[string]any{
					{"name": "exa:exa-agent", "description": "Exa research agent", "source": "plugin"},
					{"name": "exa:search", "description": "Search web via Exa", "source": "plugin"},
				},
			})
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	a := New()
	defer a.Close()

	backend := herdr.NewChatBackend("local", srv.URL)
	pane := herdr.ChatPane{ID: "", Agent: "claude", Cwd: wantCwd}
	cr := &hdsCreating{
		id:    "creating:test",
		host:  "local",
		agent: herdr.AgentKind("claude"),
		cwd:   wantCwd,
		lazy:  true,
		draft: &hdcDraft{text: "/exa", caret: -1, hov: -1},
	}
	sel := hdsSel{}
	ps := &hdcPaneSt{
		key:       "local:creating:test",
		following: true,
		atBottom:  true,
		known:     map[string]bool{},
		arrivedAt: map[string]time.Time{},
		open:      map[string]bool{},
		effects:   map[string]*hdcEffect{},
		modeFade:  1,
		sel:       &hdcSel{HostID: "local", Backend: backend, Pane: pane},
	}
	p := theme.Light()

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(640).Padding(16).Background(p.Background).Children(func() {
			a.hdsLazyComposer(c, p, sel, cr, ps, pane)
		})
	}, 672, 360)

	// First frame triggers the async /api/herdr/commands fetch.
	tt.Frame()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(cr.draft.own) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(cr.draft.own) != 2 {
		t.Fatalf("expected 2 custom commands loaded on lazy tab, got %d", len(cr.draft.own))
	}

	mu.Lock()
	agent, paneID, cwd := gotAgent, gotPane, gotCwd
	mu.Unlock()
	if agent != "claude" || paneID != "" || cwd != wantCwd {
		t.Fatalf("commands query = (agent=%q, pane=%q, cwd=%q), want (claude, \"\", %q)", agent, paneID, cwd, wantCwd)
	}

	// Render again now that d.own is populated: both plugin commands must appear.
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"/exa:exa-agent", "/exa:search"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in lazy composer slash picker texts: %q", want, tt.Texts())
		}
	}
}
