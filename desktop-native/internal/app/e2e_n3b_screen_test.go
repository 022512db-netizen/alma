//go:build e2e

package app

// n3b: origin b6f940e6 / e8d91cbe / 16152213 on a herdr pane's screen,
// against a fake herdr host serving the H3 fixtures with the terminal's
// cursor (as n3b-out/n3b-ref.mjs serves the Electron reference): the
// cursor's block and outline and its blink, Page Up / Page Down, a dropped
// or pasted file going up with its path pasted, the upload pill, and a
// sidebar pick focusing the pane's composer.

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// n3bPrompt is the fixture screen's last line with no drawn cursor of its
// own; the terminal's is at (n3bCurRow, n3bCurCol), past its end.
const (
	n3bPrompt = "\x1b[1;32m➜\x1b[0m  \x1b[1;36malma\x1b[0m "
	n3bCurRow = 15
	n3bCurCol = 9
)

// n3bHost is the fake host's record of what the screen sent.
type n3bHost struct {
	mu      sync.Mutex
	texts   []string // pane.send_text
	keys    [][]any  // pane.send_keys
	uploads []http.Header
	names   []string // each upload's ?name
	gate    chan struct{}
}

func (h *n3bHost) sentText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.texts, "")
}

func (h *n3bHost) sentKeys() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.keys)
}

func n3bScreenFixture(t *testing.T) *hdtFixtures {
	f := hdtLoadFixtures(t)
	lines := strings.Split(f.Screen, "\n")
	lines[len(lines)-1] = n3bPrompt
	f.Screen = strings.Join(lines, "\n")
	// The history ends in the screen, as herdr's does.
	h := strings.Split(f.History, "\n")
	h[len(h)-1] = n3bPrompt
	f.History = strings.Join(h, "\n")
	return f
}

func n3bFakeHost(t *testing.T, f *hdtFixtures, h *n3bHost) *httptest.Server {
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	cursor := map[string]any{"row": n3bCurRow, "col": n3bCurCol, "visible": true}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/rpc", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Method {
		case "pane.layout":
			js(w, map[string]any{"result": map[string]any{"layout": map[string]any{"panes": []any{map[string]any{"pane_id": "p1", "rect": map[string]any{"width": 90, "height": 30}}}}}})
		case "pane.read":
			if body.Params["source"] == "recent" {
				js(w, map[string]any{"result": map[string]any{"read": map[string]any{"text": f.History}}})
				return
			}
			js(w, map[string]any{"result": map[string]any{"read": map[string]any{"text": f.Screen, "cursor": cursor}}})
		case "pane.send_text":
			s, _ := body.Params["text"].(string)
			h.mu.Lock()
			h.texts = append(h.texts, s)
			h.mu.Unlock()
			js(w, map[string]any{"result": map[string]any{}})
		case "pane.send_keys":
			k, _ := body.Params["keys"].([]any)
			h.mu.Lock()
			h.keys = append(h.keys, k)
			h.mu.Unlock()
			js(w, map[string]any{"result": map[string]any{}})
		default:
			js(w, map[string]any{"result": map[string]any{}})
		}
	})
	mux.HandleFunc("/api/herdr/upload", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		h.mu.Lock()
		h.uploads = append(h.uploads, r.Header.Clone())
		h.names = append(h.names, r.URL.Query().Get("name"))
		gate := h.gate
		h.mu.Unlock()
		if gate != nil {
			<-gate
		}
		name := r.URL.Query().Get("name")
		if name == "" {
			name = "pasted-1.png"
		}
		js(w, map[string]any{"path": "/tmp/alma uploads/" + name})
	})
	mux.HandleFunc("/ws/herdr/screen", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		b, _ := json.Marshal(map[string]any{"type": "screen", "seq": 1, "cols": 90, "rows": 30, "read": map[string]any{"text": f.Screen}, "cursor": cursor})
		if c.Write(r.Context(), websocket.MessageText, b) != nil {
			return
		}
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// n3bCursorBox is the cursor's cell on the window, in DIPs.
func n3bCursorBox(t *testing.T, st *hdtScreenState) ui.Rect {
	t.Helper()
	m := st.metrics
	for i, rw := range st.rows {
		for _, ru := range rw.runs {
			if ru.style.Cursor {
				return ui.Rect{X: hdtPadX - st.scrollX + ru.x, Y: hdtPadTop - st.scrollY + float32(i)*m.lh + m.half, W: ru.w, H: m.asc + m.desc}
			}
		}
	}
	t.Fatal("no cursor cell on the screen")
	return ui.Rect{}
}

// n3bPx is the window's pixel at (x, y) DIPs, at 2x.
func n3bPx(img image.Image, x, y float32) color.RGBA {
	r, g, b, a := img.At(int(x*2), int(y*2)).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
}

func n3bNear(c color.RGBA, want ui.Color) bool {
	d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
	return d(c.R, want.R) < 40 && d(c.G, want.G) < 40 && d(c.B, want.B) < 40
}

type n3bScreenE2E struct {
	a    *App
	p    *pump
	tt   *ui.Tester
	pal  *theme.Palette
	pane *hdtPane
	h    *n3bHost
}

func (e *n3bScreenE2E) st() *hdtScreenState { return e.a.hdt().screens[e.pane.HostID+"|"+e.pane.ID] }

func n3bScreenSetup(t *testing.T, blink bool) *n3bScreenE2E {
	f := n3bScreenFixture(t)
	h := &n3bHost{}
	srv := n3bFakeHost(t, f, h)
	sb := 200
	e := &n3bScreenE2E{h: h}
	e.pane = &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Scrollback: &sb,
		Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	e.a, e.p, e.tt = hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		e.pal = pal
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, e.pane) })
	})
	e.a.settingsTree = map[string]any{"terminal": map[string]any{"cursorBlink": blink}}
	// What a.update changes is drawn, as the window's Update does.
	e.a.post = func(fn func()) { e.p.post(func() { fn(); e.tt.Frame() }) }
	return e
}

func (e *n3bScreenE2E) ready(t *testing.T) *hdtScreenState {
	t.Helper()
	e.p.until(t, "the screen with its cursor", 10*time.Second, e.tt, func() bool {
		st := e.st()
		return st != nil && st.feed.State().Cursor != nil && st.n3b.curRow != nil
	})
	return e.st()
}

func TestE2EN3bCursor(t *testing.T) {
	e := n3bScreenSetup(t, false)
	tt, p := e.tt, e.p
	for _, scheme := range []string{"light", "dark"} {
		e.a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		st := e.ready(t)
		if c := st.feed.State().Cursor; *c != (herdr.TerminalCursor{Row: n3bCurRow, Col: n3bCurCol, Visible: true}) {
			t.Fatalf("cursor = %+v", c)
		}
		tt.Move(2, 2)
		tt.SetFocused(false) // the screen without the keys, as the reference's blurred page
		hdtSettle(p, tt, 500*time.Millisecond)
		if st.focused {
			t.Fatalf("%s: focused", scheme)
		}
		// Unfocused: an outline in the cell's color, the cell's own inside.
		box := n3bCursorBox(t, st)
		img := tt.Image()
		if c := n3bPx(img, box.X+box.W/2, box.Y+box.H/2); !n3bNear(c, e.pal.Background) {
			t.Errorf("%s: outline cursor's middle = %v, want the background", scheme, c)
		}
		if c := n3bPx(img, box.X+0.25, box.Y+box.H/2); !n3bNear(c, e.pal.Foreground) {
			t.Errorf("%s: outline cursor's edge = %v, want the foreground", scheme, c)
		}
		shot(t, tt, "n3b-outline-"+scheme)
		// Focused: a block in the cell's color.
		tt.SetFocused(true)
		tt.ClickAt(100, 652)
		hdtSettle(p, tt, 400*time.Millisecond)
		if !st.focused {
			t.Fatalf("%s: a click did not focus the terminal", scheme)
		}
		box = n3bCursorBox(t, st)
		if c := n3bPx(tt.Image(), box.X+box.W/2, box.Y+box.H/2); !n3bNear(c, e.pal.Foreground) {
			t.Errorf("%s: block cursor = %v, want the foreground", scheme, c)
		}
		shot(t, tt, "n3b-block-"+scheme)
		tt.Key(0, ui.KeyEscape)
	}
}

func TestE2EN3bCursorBlink(t *testing.T) {
	e := n3bScreenSetup(t, true)
	tt, p := e.tt, e.p
	st := e.ready(t)
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 50*time.Millisecond)
	if !st.focused {
		t.Fatal("a click did not focus the terminal")
	}
	// The blink: the block for 0.53s, the cell's own colors for 0.53s,
	// from when the cursor's row was drawn.
	box := n3bCursorBox(t, st)
	mid := func() color.RGBA { return n3bPx(tt.Image(), box.X+box.W/2, box.Y+box.H/2) }
	from := st.n3b.blinkFrom
	if from.IsZero() {
		t.Fatal("no blink start")
	}
	in := tt.Now().Sub(from) % n3bBlinkPeriod
	tt.Advance(n3bBlinkPeriod - in + 100*time.Millisecond) // the next period's first half
	if c := mid(); !n3bNear(c, e.pal.Foreground) {
		t.Errorf("blink's first half = %v, want the block", c)
	}
	tt.Advance(n3bBlinkPeriod / 2)
	if c := mid(); !n3bNear(c, e.pal.Background) {
		t.Errorf("blink's second half = %v, want the cell's own", c)
	}
	tt.Advance(n3bBlinkPeriod / 2)
	if c := mid(); !n3bNear(c, e.pal.Foreground) {
		t.Errorf("blink's next period = %v, want the block", c)
	}
	// A blur shows the outline, without a blink.
	tt.SetFocused(false)
	hdtSettle(p, tt, 100*time.Millisecond)
	if st.focused {
		t.Fatal("still focused")
	}
	for i := 0; i < 3; i++ {
		if c := mid(); !n3bNear(c, e.pal.Background) {
			t.Errorf("outline's middle = %v at step %d", c, i)
		}
		tt.Advance(530 * time.Millisecond)
	}
}

func TestE2EN3bPageKeys(t *testing.T) {
	e := n3bScreenSetup(t, false)
	tt, p := e.tt, e.p
	st := e.ready(t)
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 300*time.Millisecond)
	if !st.focused {
		t.Fatal("a click did not focus the terminal")
	}
	// herdr keeps lines above: Page Up at the top reads the history.
	tt.Key(0, ui.KeyPageUp)
	p.until(t, "the history", 10*time.Second, tt, func() bool { return st.history != nil })
	hdtSettle(p, tt, 300*time.Millisecond)
	if e.h.sentKeys() != 0 {
		t.Fatalf("Page Up went to the app: %d", e.h.sentKeys())
	}
	if st.maxY <= 0 || st.scrollY < st.maxY-2 {
		t.Fatalf("history at %v of %v, want its end in view (rows %d, content %v, view %v, history %d bytes, pinned %v)", st.scrollY, st.maxY, len(st.rows), st.contentH, st.viewH, len(*st.history), st.pinned)
	}
	// A screenful less two lines a press.
	y0 := st.scrollY
	tt.Key(0, ui.KeyPageUp)
	hdtSettle(p, tt, 100*time.Millisecond)
	step := max(st.metrics.lh, st.viewH-2*st.metrics.lh)
	if d := y0 - st.scrollY; hdsAbs(d-min(step, y0)) > 1 {
		t.Errorf("Page Up scrolled %v, want %v", d, min(step, y0))
	}
	if st.pinned {
		t.Error("paged up and still pinned")
	}
	shot(t, tt, "n3b-paged")
	// Down to the end, then once more: back to the live screen.
	for i := 0; i < 20 && st.maxY-st.scrollY >= 2; i++ {
		tt.Key(0, ui.KeyPageDown)
		hdtSettle(p, tt, 60*time.Millisecond)
	}
	if st.history == nil {
		t.Fatal("the history went before the end")
	}
	tt.Key(0, ui.KeyPageDown)
	hdtSettle(p, tt, 200*time.Millisecond)
	if st.history != nil || !st.pinned {
		t.Fatalf("Page Down at the end: history %v, pinned %v", st.history != nil, st.pinned)
	}
	if e.h.sentKeys() != 0 {
		t.Fatalf("a paging key went to the app")
	}
	// A full-screen app (nothing kept above) takes a plain Page Up; Shift
	// still pages the view, and ⌘ leaves the key alone.
	zero := 0
	e.pane.Scrollback = &zero
	tt.Key(0, ui.KeyPageUp)
	hdtSettle(p, tt, 400*time.Millisecond)
	if e.h.sentKeys() == 0 && !strings.Contains(e.h.sentText(), "\x1b[5~") {
		t.Fatal("a full-screen app's Page Up did not go to it")
	}
	n := e.h.sentKeys()
	tt.Key(ui.Shift, ui.KeyPageUp)
	hdtSettle(p, tt, 600*time.Millisecond)
	if e.h.sentKeys() != n || st.history == nil {
		t.Fatalf("Shift+Page Up: keys %d→%d, history %v", n, e.h.sentKeys(), st.history != nil)
	}
}

// n3bPNG is a small PNG.
func n3bPNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestE2EN3bUpload(t *testing.T) {
	e := n3bScreenSetup(t, false)
	tt, p, h := e.tt, e.p, e.h
	dir := t.TempDir()
	shotPath := filepath.Join(dir, "shot one.png")
	if err := os.WriteFile(shotPath, n3bPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.bin")
	if fh, err := os.Create(big); err != nil {
		t.Fatal(err)
	} else {
		_ = fh.Truncate(hdcMaxFile + 1)
		_ = fh.Close()
	}
	for _, scheme := range []string{"light", "dark"} {
		e.a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		st := e.ready(t)
		tt.Move(2, 2)
		hdtSettle(p, tt, 300*time.Millisecond)
		from := len(h.sentText())
		// A dropped file: the pill while it goes, focus to the screen.
		h.mu.Lock()
		h.gate = make(chan struct{})
		gate := h.gate
		h.mu.Unlock()
		if !tt.DropFiles(400, 300, shotPath) {
			t.Fatal("the screen did not take the drop")
		}
		hdtSettle(p, tt, 400*time.Millisecond)
		if !tt.HasText("Uploading shot one.png…") {
			t.Fatalf("%s: no upload pill: %q", scheme, tt.Texts())
		}
		if !st.focused {
			t.Errorf("%s: a drop did not focus the screen", scheme)
		}
		shot(t, tt, "n3b-uploading-"+scheme)
		close(gate)
		p.until(t, "the path pasted", 10*time.Second, tt, func() bool { return len(h.sentText()) > from })
		hdtSettle(p, tt, 300*time.Millisecond)
		if got := h.sentText()[from:]; got != "\x1b[200~\"/tmp/alma uploads/shot one.png\" \x1b[201~" {
			t.Errorf("%s: pasted %q", scheme, got)
		}
		if tt.HasText("Uploading shot one.png…") {
			t.Errorf("%s: the pill stayed", scheme)
		}
		h.mu.Lock()
		if n := h.names[len(h.names)-1]; n != "shot one.png" {
			t.Errorf("%s: a dropped file went up as %q", scheme, n)
		}
		if ct := h.uploads[len(h.uploads)-1].Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("%s: a named file went up as %q, want bytes", scheme, ct)
		}
		h.gate = nil
		h.mu.Unlock()
		// Too big: what went wrong, until a click.
		tt.DropFiles(400, 300, big)
		hdtSettle(p, tt, 400*time.Millisecond)
		if !tt.HasText("big.bin is over 30 MB.") {
			t.Fatalf("%s: no too-big pill: %q", scheme, tt.Texts())
		}
		shot(t, tt, "n3b-toobig-"+scheme)
		if err := tt.Click("big.bin is over 30 MB."); err != nil {
			t.Fatal(err)
		}
		hdtSettle(p, tt, 200*time.Millisecond)
		if tt.HasText("big.bin is over 30 MB.") {
			t.Errorf("%s: a click did not clear the error", scheme)
		}
		tt.SetFocused(false)
		hdtSettle(p, tt, 200*time.Millisecond)
		tt.SetFocused(true)
	}
	// A pasted image goes up unnamed, over the name it comes with as text.
	st := e.st()
	tt.ClickAt(100, 652)
	hdtSettle(p, tt, 200*time.Millisecond)
	from := len(h.sentText())
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, n3bPNG(t)), transfer.Bytes(transfer.Text, []byte("image.png")))))
	tt.Command("paste")
	p.until(t, "the pasted image's path", 10*time.Second, tt, func() bool { return len(h.sentText()) > from })
	if got := h.sentText()[from:]; got != "\x1b[200~\"/tmp/alma uploads/pasted-1.png\" \x1b[201~" {
		t.Errorf("pasted image: %q", got)
	}
	h.mu.Lock()
	if n := h.names[len(h.names)-1]; n != "" {
		t.Errorf("a pasted image went up named %q", n)
	}
	if ct := h.uploads[len(h.uploads)-1].Get("Content-Type"); ct != "image/png" {
		t.Errorf("a pasted image went up as %q", ct)
	}
	h.mu.Unlock()
	// Text alone pastes as text.
	from = len(h.sentText())
	tt.SetClipboard("echo hi")
	tt.Command("paste")
	p.until(t, "the pasted text", 10*time.Second, tt, func() bool { return len(h.sentText()) > from })
	if got := h.sentText()[from:]; !strings.Contains(got, "echo hi") {
		t.Errorf("pasted text: %q", got)
	}
	_ = st
}

// A pick in the sidebar opens the pane ready to type into: its chat's
// composer; any other way of opening it leaves focus be, and an old ask
// is dropped.
func TestE2EN3bPaneFocus(t *testing.T) {
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.until(t, "the first pane", func() bool { return tt.HasText("Keep the ledger merge-only") })
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("the composer took the focus without a pick")
	}
	// Another pane by the siblings' switch or a link: no focus.
	e.cur = "p2"
	e.a.navigate(herdr.PaneRoute("local", "p2"))
	e.until(t, "the second pane", func() bool { return tt.HasText("Run the tests") })
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("opening a pane without a pick focused its composer")
	}
	// Picked in the sidebar.
	e.cur = "p1"
	e.a.hdsOpenPane("local", "p1")
	e.until(t, "the first pane again", func() bool { return tt.HasText("Keep the ledger merge-only") })
	if on, _ := tt.TextInputActive(); !on {
		t.Fatal("a sidebar pick did not focus the composer")
	}
	shot(t, tt, "n3b-pick-focus")
	// An ask past its 5s, or for another pane, is not taken.
	n3bRequestPaneFocus("p2", time.Now().Add(-6*time.Second))
	if n3bTakePaneFocusAsk("p2", time.Now()) {
		t.Error("a stale ask was taken")
	}
	n3bRequestPaneFocus("p2", time.Now())
	if n3bTakePaneFocusAsk("p1", time.Now()) || !n3bTakePaneFocusAsk("p2", time.Now()) || n3bTakePaneFocusAsk("p2", time.Now()) {
		t.Error("an ask is for its pane, once")
	}
}
