package app

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func newHdcHeaderTestServer(t *testing.T, branch string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat"):
			fmt.Fprintf(w, `{"session_id":"s1","settings":{"model":"claude-opus-4-6","cwd":"/tmp/alma","gitBranch":%q},"page":{"start":0,"end":1,"items":[{"id":"u1","kind":"user","text":"hello"}]}}`, branch)
		case strings.HasSuffix(r.URL.Path, "/commands"):
			_, _ = w.Write([]byte(`{"commands":[]}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(`{"models":[],"efforts":[]}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
}

// TestHdcHeaderNoStripOscillation verifies that hdcHeader's dock tool strip
// settles without frame-to-frame oscillation, never overflows the window,
// keeps the title from bleeding onto the branch, settles to 0 FPS at idle,
// and adapts cleanly on dynamic resizes across narrow, borderline, and wide
// widths, zoom levels, auto-hide mode, shell panes, board breadcrumbs, and
// Windows window controls.
func TestHdcHeaderNoStripOscillation(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := newHdcHeaderTestServer(t, "desktop-native-mygo")
	defer srv.Close()

	type cfg struct {
		name        string
		winW        int
		zoom        float32
		railPinned  bool
		remote      bool
		chatCapable bool
		boardCrumb  bool
		siblings    int
		goos        string
		barStart    float32
	}
	cases := []cfg{
		{name: "narrow-541-autohide-remote-zoom90", winW: 541, zoom: 0.9, railPinned: false, remote: true, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "narrow-541-pinned-remote", winW: 541, zoom: 1, railPinned: true, remote: true, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "narrow-541-shell-remote-zoom90", winW: 541, zoom: 0.9, railPinned: false, remote: true, chatCapable: false, goos: "darwin", barStart: 229},
		{name: "narrow-600-pinned-remote", winW: 600, zoom: 1, railPinned: true, remote: true, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "narrow-640-board-crumb", winW: 640, zoom: 1, railPinned: true, remote: false, chatCapable: true, boardCrumb: true, goos: "darwin", barStart: 229},
		{name: "borderline-680-pinned-remote", winW: 680, zoom: 1, railPinned: true, remote: true, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "borderline-740-pinned-siblings", winW: 740, zoom: 1, railPinned: true, remote: true, chatCapable: true, siblings: 3, goos: "darwin", barStart: 229},
		{name: "borderline-800-autohide-remote", winW: 800, zoom: 1, railPinned: false, remote: true, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "wide-1280-pinned-local", winW: 1280, zoom: 1, railPinned: true, remote: false, chatCapable: true, goos: "darwin", barStart: 229},
		{name: "windows-760-pinned", winW: 760, zoom: 1, railPinned: true, remote: false, chatCapable: true, goos: "windows", barStart: 22},
		{name: "windows-1100-pinned", winW: 1100, zoom: 1, railPinned: true, remote: false, chatCapable: true, goos: "windows", barStart: 22},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origGOOS := gwmGOOS
			gwmGOOS = tc.goos
			defer func() { gwmGOOS = origGOOS }()

			a := New()
			defer a.Close()
			a.post = func(fn func()) { fn() }
			a.current, a.cv.page = "", "/agents"
			a.cv.barStart = tc.barStart

			dock := &artState{hd: true, tab: artTabFiles, open: false, railPinned: tc.railPinned}
			artStatesMu.Lock()
			artHdStates[a] = dock
			artStatesMu.Unlock()
			t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })

			backend := herdr.NewChatBackend("local", srv.URL)
			pane := herdr.ChatPane{
				ID:             "p1",
				WorkspaceLabel: "alma",
				Title:          "CONF: Fix desktop-native header flicker in narrow window",
				Agent:          "claude",
				SessionAgent:   "claude",
				SessionKind:    "id",
				SessionID:      "s1",
				Cwd:            "/tmp/alma",
				AgentStatus:    "working",
			}
			var sibs []herdr.ChatPane
			for i := range tc.siblings {
				sp := pane
				if i > 0 {
					sp.ID = fmt.Sprintf("p%d", i+1)
				}
				sibs = append(sibs, sp)
			}
			sel := &hdcSel{HostID: "local", HostName: "HQ", Remote: tc.remote, Backend: backend, Pane: pane, Siblings: sibs}
			hdcTestSelect = func(*App) *hdcSel { return sel }
			t.Cleanup(func() { hdcTestSelect = nil })

			info := &herdr.AgentSettings{Cwd: "/tmp/alma", GitBranch: "desktop-native-mygo"}
			p := theme.Dark()
			tt := ui.NewTester(func(c *ui.Context) {
				if tc.zoom != 0 && tc.zoom != 1 {
					c.SetZoom(tc.zoom)
				}
				ui.Column(c).Fill().Padding(topBarH, 0, 0, 0).Children(func() {
					_, ps := a.hdcSync(sel)
					if tc.boardCrumb {
						ps.board.board = &bdBoard{ID: "b1", Name: "Sprint Board"}
					}
					a.hdcHeader(c, p, sel, ps, a.hdcRestartOf(sel), tc.chatCapable, "chat", info, "/Users/me")
				})
			}, tc.winW, 640)

			// Settle initial measurement and spring frames.
			tt.Advance(500 * time.Millisecond)
			tt.Frame()

			contentW := float32(tc.winW)
			if tc.zoom != 0 && tc.zoom != 1 {
				contentW = float32(tc.winW) / tc.zoom
			}
			padEnd := a.hdcHeadEnd(p.Dark)
			maxRight := contentW - padEnd + 0.75

			baseCount := len(tbStripRects)
			if baseCount == 0 {
				t.Fatalf("expected at least tb-more in tbStripRects, got 0")
			}
			baseMore := tbStripRects[baseCount-1]
			baseTitle, hasTitle := tt.Find(pane.ConversationTitle())
			baseBranch, hasBranch := tt.Find("desktop-native-mygo")
			if !hasTitle || !hasBranch {
				t.Fatalf("missing title (%v) or branch (%v); texts=%q", hasTitle, hasBranch, tt.Texts())
			}
			if baseTitle.X+baseTitle.W > baseBranch.X+0.5 {
				t.Errorf("title %+v overlaps branch %+v", baseTitle, baseBranch)
			}

			// Step 12 consecutive frames: tool count, "…" position, title, and branch must be rock-solid.
			for frame := range 12 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()

				if len(tbStripRects) != baseCount {
					t.Fatalf("frame %d: strip tool count oscillated %d -> %d (rects=%+v)", frame, baseCount, len(tbStripRects), tbStripRects)
				}
				more := tbStripRects[len(tbStripRects)-1]
				if math.Abs(float64(more.X-baseMore.X)) > 0.5 || math.Abs(float64(more.W-baseMore.W)) > 0.5 {
					t.Fatalf("frame %d: tb-more jumped from %+v to %+v", frame, baseMore, more)
				}
				for i, r := range tbStripRects {
					if r.X+r.W > maxRight {
						t.Errorf("frame %d: strip tool %d/%d %+v overflows header right bound %.1f (contentW=%.1f padEnd=%.1f)",
							frame, i+1, len(tbStripRects), r, maxRight, contentW, padEnd)
					}
				}
				if tr, ok := tt.Find(pane.ConversationTitle()); ok {
					if math.Abs(float64(tr.X-baseTitle.X)) > 0.5 || math.Abs(float64(tr.W-baseTitle.W)) > 0.5 {
						t.Fatalf("frame %d: title jumped from %+v to %+v", frame, baseTitle, tr)
					}
				}
				if br, ok := tt.Find("desktop-native-mygo"); ok {
					if math.Abs(float64(br.X-baseBranch.X)) > 0.5 || math.Abs(float64(br.W-baseBranch.W)) > 0.5 {
						t.Fatalf("frame %d: branch jumped from %+v to %+v", frame, baseBranch, br)
					}
				}
			}

			// Once settled with no animations, hdcHeader must not keep requesting frames.
			if tt.FramePending() {
				t.Errorf("header left a frame pending at idle (potential continuous redraw loop)")
			}

			if tc.winW >= 1200 {
				if want := len(dock.tabs()) + 1; baseCount != want {
					t.Errorf("wide window %d: got %d strip buttons, want all %d", tc.winW, baseCount, want)
				}
			}
		})
	}
}

// TestHdcHeaderDynamicResizeSettlesWithoutOscillation verifies that resizing an
// idle Herdr header between wide and narrow widths updates the visible tool
// count cleanly in one settle cycle without overflowing or oscillating.
func TestHdcHeaderDynamicResizeSettlesWithoutOscillation(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := newHdcHeaderTestServer(t, "desktop-native-mygo")
	defer srv.Close()

	origGOOS := gwmGOOS
	gwmGOOS = "darwin"
	defer func() { gwmGOOS = origGOOS }()

	a := New()
	defer a.Close()
	a.post = func(fn func()) { fn() }
	a.current, a.cv.page = "", "/agents"
	a.cv.barStart = 229

	dock := &artState{hd: true, tab: artTabFiles, open: false, railPinned: true}
	artStatesMu.Lock()
	artHdStates[a] = dock
	artStatesMu.Unlock()
	t.Cleanup(func() { artStatesMu.Lock(); delete(artHdStates, a); artStatesMu.Unlock() })

	backend := herdr.NewChatBackend("local", srv.URL)
	pane := herdr.ChatPane{
		ID:             "p1",
		WorkspaceLabel: "alma",
		Title:          "CONF: Fix desktop-native header flicker in narrow window",
		Agent:          "claude",
		SessionAgent:   "claude",
		SessionKind:    "id",
		SessionID:      "s1",
		Cwd:            "/tmp/alma",
		AgentStatus:    "idle",
	}
	sel := &hdcSel{HostID: "local", HostName: "HQ", Remote: true, Backend: backend, Pane: pane}
	hdcTestSelect = func(*App) *hdcSel { return sel }
	t.Cleanup(func() { hdcTestSelect = nil })

	info := &herdr.AgentSettings{Cwd: "/tmp/alma", GitBranch: "desktop-native-mygo"}
	p := theme.Dark()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(topBarH, 0, 0, 0).Children(func() {
			_, ps := a.hdcSync(sel)
			a.hdcHeader(c, p, sel, ps, a.hdcRestartOf(sel), true, "chat", info, "/Users/me")
		})
	}, 1280, 640)

	allButtons := len(dock.tabs()) + 1
	for _, w := range []int{1280, 541, 680, 1280, 541} {
		tt.SetSize(w, 640)
		tt.Advance(500 * time.Millisecond)

		maxRight := float32(w) - a.hdcHeadEnd(p.Dark) + 0.75
		got := len(tbStripRects)
		if got == 0 {
			t.Fatalf("width %d: no strip buttons rendered", w)
		}
		if w >= 1200 && got != allButtons {
			t.Errorf("width %d: got %d buttons, want all %d", w, got, allButtons)
		}
		if w <= 560 && got != 1 {
			t.Errorf("width %d: expected tools folded into only tb-more (1), got %d (rects=%+v)", w, got, tbStripRects)
		}
		for i, r := range tbStripRects {
			if r.X+r.W > maxRight {
				t.Errorf("width %d: button %d/%d %+v overflows %.1f", w, i+1, got, r, maxRight)
			}
		}
		for frame := range 6 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			if len(tbStripRects) != got {
				t.Fatalf("width %d frame %d: tool count oscillated %d -> %d", w, frame, got, len(tbStripRects))
			}
		}
		if tt.FramePending() {
			t.Errorf("width %d: frame left pending at idle", w)
		}
	}
}
