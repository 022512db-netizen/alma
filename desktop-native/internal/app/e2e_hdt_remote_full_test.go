//go:build e2e

package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtFullFakeHost is a computer showing its screen in stills and keeping the
// keys and text it is sent.
func hdtFullFakeHost(t *testing.T, f *hdtFixtures) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/screen", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for _, m := range []map[string]any{
			{"type": "status", "bound": true, "width": 320, "height": 208},
			{"type": "frame", "data": base64.StdEncoding.EncodeToString(f.desk)},
		} {
			b, _ := json.Marshal(m)
			_ = c.Write(context.Background(), websocket.MessageText, b)
		}
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			mu.Lock()
			switch msg["type"] {
			case "key":
				got = append(got, "key "+hdtFullStr(msg["key"]))
			case "text":
				got = append(got, "text "+hdtFullStr(msg["text"]))
			default:
				got = append(got, "("+hdtFullStr(msg["type"])+")")
			}
			mu.Unlock()
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func hdtFullStr(v any) string { s, _ := v.(string); return s }

// hdtFullSurface is the picture: the largest thing named Remote Screen
// (the page's header says it too).
func hdtFullSurface(tt *ui.Tester) (ui.Rect, bool) {
	var best ui.Rect
	for _, r := range tt.FindAll(i18n.T("herdr.remoteScreen.title", "Remote Screen")) {
		if r.W*r.H > best.W*best.H {
			best = r
		}
	}
	return best, best.W > 0
}

// TestE2EHdtRemoteFull: the toolbar's Full Screen takes the window full
// screen with the picture alone, as large as it fits; keys, Esc included,
// still go there; the way out at the top edge puts the page back.
func TestE2EHdtRemoteFull(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv, sent := hdtFullFakeHost(t, f)
	win := &hdtFakeFullWin{}
	hdtUseFullWin(t, win)
	const W, H = 1014, 784
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, W, H, func(a *App, c *ui.Context, pal *theme.Palette) {
		// As View: full screen draws alone, else the shell (a stand-in
		// sidebar) with the page.
		if a.hdtFullHost() != "" {
			if a.hdtFullScreen(c, pal, pane) {
				return
			}
			a.hdtSetFull(pane.HostID, false)
		}
		ui.Column(c).Width(220).FillHeight().Background(pal.Muted).Padding(16).Children(func() {
			ui.Text(c, "Sidebar chrome").FontSize(13)
		})
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtRemoteScreen(c, pal, pane, func() {}) })
	})
	t.Cleanup(func() {
		if st := a.hdt().remotes[pane.HostID]; st != nil {
			st.live.Close()
		}
		hdtMu.Lock()
		delete(hdtStates, a)
		hdtMu.Unlock()
	})
	a.cv.page = herdr.ScreenRoute(pane.HostID)
	a.themeSetting = "dark"
	tt.SetDark(true)

	p.until(t, "the remote picture", 15*time.Second, tt, func() bool {
		st := a.hdt().remotes[pane.HostID]
		return st != nil && st.img != nil && st.live.State().Phase == herdr.ScreenLivePhase
	})
	hdtSettle(p, tt, 400*time.Millisecond)
	shot(t, tt, "hdt-remote-full-before")
	surfaceBefore, _ := hdtFullSurface(tt)

	tip := hdtFullTip(i18n.T("herdr.remoteScreen.fullScreen", "Full Screen"))
	if err := tt.Click(tip); err != nil {
		t.Fatalf("the toolbar's full screen: %v (%q)", err, tt.Texts())
	}
	hdtSettle(p, tt, 400*time.Millisecond)
	if a.hdtFullHost() != pane.HostID || !win.full {
		t.Fatalf("not full screen: %q, window %v", a.hdtFullHost(), win.full)
	}
	for _, chrome := range []string{"Sidebar chrome", "Studio Mac", tip} {
		if tt.HasText(chrome) {
			t.Errorf("full screen still shows %q", chrome)
		}
	}
	// The picture fills the window, its aspect kept, centred on black.
	st := a.hdt().remotes[pane.HostID]
	fw, fh := hdtFit(W, H, st.imgW, st.imgH)
	r, ok := hdtFullSurface(tt)
	if !ok || math.Abs(float64(r.W-fw)) > 1 || math.Abs(float64(r.H-fh)) > 1 ||
		math.Abs(float64(r.X-(W-fw)/2)) > 1 || math.Abs(float64(r.Y-(H-fh)/2)) > 1 {
		t.Errorf("the picture is %+v, want %.0f×%.0f centred (page: %+v)", r, fw, fh, surfaceBefore)
	}
	if r.W <= surfaceBefore.W {
		t.Errorf("full screen picture %.0f wide, no larger than the page's %.0f", r.W, surfaceBefore.W)
	}
	shot(t, tt, "hdt-remote-full-on")

	// Keys go there, Esc and F11 too, and leave full screen as it is.
	tt.Type("a")
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyF11)
	if !st.focused {
		t.Errorf("full screen: the picture hasn't the keys")
	}
	p.until(t, "the keys there", 5*time.Second, tt, func() bool {
		got := strings.Join(sent(), "|")
		return strings.Contains(got, "text a") && strings.Contains(got, "key escape") && strings.Contains(got, "key f11")
	})
	if a.hdtFullHost() != pane.HostID || !win.full {
		t.Fatalf("a key left full screen: %q, window %v", a.hdtFullHost(), win.full)
	}

	// The way out shows at the top edge.
	exit := i18n.T("herdr.remoteScreen.exitFullScreen", "Exit Full Screen")
	if tt.HasText(exit) {
		t.Errorf("the way out shows without the pointer at the top")
	}
	tt.Move(W/2, 3)
	hdtSettle(p, tt, 300*time.Millisecond)
	if !tt.HasText(exit) {
		t.Fatalf("no way out at the top edge: %q", tt.Texts())
	}
	shot(t, tt, "hdt-remote-full-exit")
	if err := tt.Click(exit); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 400*time.Millisecond)
	if a.hdtFullHost() != "" || win.full {
		t.Fatalf("still full screen: %q, window %v", a.hdtFullHost(), win.full)
	}
	for _, chrome := range []string{"Sidebar chrome", "Studio Mac"} {
		if !tt.HasText(chrome) {
			t.Errorf("%q is not back", chrome)
		}
	}
	if r, _ := hdtFullSurface(tt); r != surfaceBefore {
		t.Errorf("the picture is %+v after, %+v before", r, surfaceBefore)
	}
	if !st.focused || !tt.HasText(i18n.T("herdr.remoteScreen.typing", "Typing goes there")) {
		t.Errorf("back on the page, the picture hasn't the keys: %v %q", st.focused, tt.Texts())
	}
	shot(t, tt, "hdt-remote-full-after")

	// The window's own full screen (the green button, ⌃⌘F) takes the
	// picture with it, and its leaving brings the page back.
	// (The window's events come through a.update, which here only posts:
	// the real window draws after them.)
	winChange := func(v bool) {
		win.change(v)
		hdtSettle(p, tt, 100*time.Millisecond)
		tt.Frame()
		hdtSettle(p, tt, 200*time.Millisecond)
	}
	winChange(true)
	if a.hdtFullHost() != pane.HostID || tt.HasText("Sidebar chrome") {
		t.Fatalf("the window's full screen didn't take the picture: %q", a.hdtFullHost())
	}
	winChange(false)
	if a.hdtFullHost() != "" || !tt.HasText("Sidebar chrome") {
		t.Fatalf("the window's leaving didn't bring the page back: %q", a.hdtFullHost())
	}

	// F11 (not macOS) leaves once the picture hasn't the keys: a click on
	// the black around it.
	if runtime.GOOS != "darwin" {
		if err := tt.Click(tip); err != nil {
			t.Fatal(err)
		}
		hdtSettle(p, tt, 300*time.Millisecond)
		tt.ClickAt(W/2, H-8)
		hdtSettle(p, tt, 200*time.Millisecond)
		if a.hdtFullHost() != pane.HostID {
			t.Fatalf("a click on the black left full screen")
		}
		tt.Key(0, ui.KeyF11)
		hdtSettle(p, tt, 300*time.Millisecond)
		if a.hdtFullHost() != "" || win.full || !tt.HasText("Sidebar chrome") {
			t.Fatalf("F11 off the picture didn't leave: %q, window %v", a.hdtFullHost(), win.full)
		}
	}

	// Disconnecting ends full screen and the window's with it.
	if err := tt.Click(tip); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 200*time.Millisecond)
	a.hdtCloseRemote(pane.HostID)
	if a.hdtFullHost() != "" || win.full {
		t.Fatalf("disconnected, still full screen: %q, window %v", a.hdtFullHost(), win.full)
	}
}
