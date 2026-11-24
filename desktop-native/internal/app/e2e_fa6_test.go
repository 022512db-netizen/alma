//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// fa6Post posts body to url while the test pumps the UI goroutine.
func fa6Post(t *testing.T, p *pump, tt *ui.Tester, url string, body any) (int, []byte) {
	t.Helper()
	type res struct {
		code int
		b    []byte
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		b, _ := json.Marshal(body)
		resp, err := http.Post(url, "application/json", bytes.NewReader(b))
		if err != nil {
			ch <- res{err: err}
			return
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		ch <- res{code: resp.StatusCode, b: out}
	}()
	var r res
	got := false
	p.until(t, "POST "+url, 40*time.Second, tt, func() bool {
		select {
		case r = <-ch:
			got = true
		default:
		}
		return got
	})
	if r.err != nil {
		t.Fatalf("POST %s: %v", url, r.err)
	}
	return r.code, r.b
}

// TestE2EFa6WindowCapture is `alma capture` (POST /api/window-capture)
// against the native app: the server forwards it to the app
// (fa6_capture_host.go), which grabs the window with the thread titles
// redacted and composes background, padding and shadow, light and dark.
func TestE2EFa6WindowCapture(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	resp, err := http.Post(base+"/api/window-capture/native-host", "application/json", strings.NewReader(`{"url":"https://example.com","token":"0123456789abcdef0123"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		t.Skip("server has no /api/window-capture/native-host (server-patches/fa6-window-capture-host.patch not applied)")
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a non-loopback capture host registered: %d", resp.StatusCode)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ALMA_DATA_DIR", home+"/data")
	for _, title := range []string{"Quarterly revenue forecast", "Trip to Lisbon", "Refactor the auth middleware"} {
		b, _ := json.Marshal(map[string]any{"title": title})
		if resp, err := http.Post(base+"/api/threads", "application/json", bytes.NewReader(b)); err == nil {
			resp.Body.Close()
		}
	}
	defer func(g func(*App, bool) ([]byte, bool, error), w func(*App) error, every time.Duration) {
		gwcGrab, gwcWindowState, k2UpdEvery = g, w, every
	}(gwcGrab, gwcWindowState, k2UpdEvery)
	k2UpdEvery = 500 * time.Millisecond

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	var redacted []bool // a.gwcRedacting() at each grab
	var frames []image.Image
	gwcGrab = func(a *App, preferNative bool) ([]byte, bool, error) {
		ch := make(chan []byte, 1)
		p.post(func() {
			redacted = append(redacted, a.gwcRedacting())
			img := tt.Image()
			frames = append(frames, img)
			var buf bytes.Buffer
			_ = png.Encode(&buf, img)
			ch <- buf.Bytes()
		})
		select {
		case b := <-ch:
			return b, false, nil
		case <-time.After(8 * time.Second):
			return nil, false, errors.New("test grab timed out")
		}
	}
	var windowErr error
	gwcWindowState = func(*App) error { return windowErr }
	a.Connect(base)
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	tt.Advance(time.Second)

	shots := os.Getenv("ALMA_E2E_SHOTS")
	out := t.TempDir()
	capture := func(body map[string]any) (int, map[string]any) {
		code, b := fa6Post(t, p, tt, base+"/api/window-capture", body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return code, m
	}
	// The registration takes a beat after connect.
	deadline := time.Now().Add(15 * time.Second)
	for {
		code, m := capture(map[string]any{"output": filepath.Join(out, "probe.png")})
		if code == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server never used the app: %d %v", code, m)
		}
		next := time.Now().Add(500 * time.Millisecond)
		p.until(t, "a beat", 2*time.Second, tt, func() bool { return time.Now().After(next) })
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Advance(500 * time.Millisecond)
		file := filepath.Join(out, "fa6-capture-"+scheme+".png")
		redacted = nil
		code, m := capture(map[string]any{"output": file, "background": "rgb(255, 0, 0)", "padding": 40, "shadow": false})
		if code != http.StatusOK || m["path"] != file {
			t.Fatalf("%s: capture: %d %v", scheme, code, m)
		}
		if len(redacted) != 1 || !redacted[0] {
			t.Errorf("%s: the grab was not redacted by default: %v", scheme, redacted)
		}
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if int(m["bytes"].(float64)) == 0 {
			t.Errorf("%s: bytes %v", scheme, m["bytes"])
		}
		// 1280×820 DIPs at 2x, 40 DIPs of padding each side.
		if b := img.Bounds(); b.Dx() != 2560+160 || b.Dy() != 1640+160 {
			t.Errorf("%s: size %v", scheme, b)
		}
		if r, g, bl, al := img.At(10, 10).RGBA(); r>>8 != 255 || g>>8 != 0 || bl>>8 != 0 || al>>8 != 255 {
			t.Errorf("%s: background %v %v %v %v, want red", scheme, r>>8, g>>8, bl>>8, al>>8)
		}
		if shots != "" {
			b, _ := os.ReadFile(file)
			_ = os.WriteFile(filepath.Join(shots, "fa6-capture-"+scheme+".png"), b, 0o644)
		}
		shot(t, tt, "fa6-window-"+scheme)
	}

	// redact:false and a transparent background: no bars, clear corners.
	redacted = nil
	file := filepath.Join(out, "plain.png")
	if code, m := capture(map[string]any{"output": file, "redact": false, "background": "transparent", "padding": 20}); code != http.StatusOK {
		t.Fatalf("plain capture: %d %v", code, m)
	}
	if len(redacted) != 1 || redacted[0] {
		t.Errorf("redact:false grabbed redacted: %v", redacted)
	}
	if f, err := os.Open(file); err == nil {
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, al := img.At(1, 1).RGBA(); al != 0 {
			t.Errorf("transparent background has alpha %d", al>>8)
		}
	}

	// A minimized window answers origin's message.
	windowErr = errors.New("The Alma window is minimized — restore it and try again")
	if code, m := capture(map[string]any{}); code != http.StatusInternalServerError || !strings.Contains(m["error"].(string), "minimized") {
		t.Errorf("minimized: %d %v", code, m)
	}
	windowErr = nil

	// The host refuses requests without its token.
	h := a.fa6Cap()
	if r, err := http.Post(h.url+"/capture", "application/json", strings.NewReader(`{}`)); err != nil || r.StatusCode != http.StatusForbidden {
		t.Errorf("tokenless request: %v %v", r, err)
	} else {
		r.Body.Close()
	}

	// Once the app is gone the server falls back to its renderer bridge.
	a.Close()
	time.Sleep(300 * time.Millisecond)
	code, m := capture(map[string]any{})
	if code != http.StatusInternalServerError || !strings.Contains(m["error"].(string), "main window") {
		t.Errorf("after close: %d %v", code, m)
	}
}

// TestE2EFa6Power is the power feed (fa6_power.go) against the patched
// server: the route takes idle time, focus and events and refuses junk,
// the app's feed lands, and the server's blockers reach the app's
// /keep-awake (a server registering the host sends its own, none here).
func TestE2EFa6Power(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	post := func(body string) int {
		resp, err := http.Post(base+"/api/native-power", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post(`{}`) == http.StatusNotFound {
		t.Skip("server has no /api/native-power (server-patches/fa6-power-host.patch not applied)")
	}
	for body, want := range map[string]int{
		`{"idleSeconds": 12.5, "focused": true}`: 200,
		`{"event": "lock-screen"}`:               200,
		`{"event": "unlock-screen"}`:             200,
		`{"event": "resume"}`:                    200,
		`{"idleSeconds": -1}`:                    400,
		`{"idleSeconds": "x"}`:                   400,
		`{"event": "explode"}`:                   400,
	} {
		if got := post(body); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ALMA_DATA_DIR", home+"/data")
	defer func(i func() (time.Duration, bool), k func(bool) func(), w func(), every, upd time.Duration) {
		fa6IdleTime, fa6KeepAwake, fa6WakeDisplay, fa6PowerEvery, k2UpdEvery = i, k, w, every, upd
	}(fa6IdleTime, fa6KeepAwake, fa6WakeDisplay, fa6PowerEvery, k2UpdEvery)
	var woke atomic.Int32
	fa6WakeDisplay = func() { woke.Add(1) }
	fa6IdleTime = func() (time.Duration, bool) { return 90 * time.Second, true }
	var held atomic.Int32
	fa6KeepAwake = func(display bool) func() {
		held.Add(1)
		return func() { held.Add(-1) }
	}
	fa6PowerEvery, k2UpdEvery = 200*time.Millisecond, 500*time.Millisecond

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	a.Connect(base)
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected })
	s := a.fa6Power()
	p.until(t, "the feed", 10*time.Second, tt, func() bool { return s.fed.Load() >= 3 })
	p.until(t, "the server's blockers", 10*time.Second, tt, func() bool { return s.awakeCalls.Load() >= 1 })
	if h, _ := a.fa6KeepAwakeHeld(); h || held.Load() != 0 {
		t.Errorf("held with no blockers: %v %d", h, held.Load())
	}
	// The host's /keep-awake as the server calls it.
	h := a.fa6Cap()
	keep := func(body string) {
		req, _ := http.NewRequest("POST", h.url+"/keep-awake", strings.NewReader(body))
		req.Header.Set("X-Alma-Capture-Token", h.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("keep-awake %s: %v %v", body, resp, err)
		}
		resp.Body.Close()
	}
	keep(`{"blockers": {"1": true}}`)
	if h, d := a.fa6KeepAwakeHeld(); !h || !d || held.Load() != 1 {
		t.Errorf("one display blocker: %v %v %d", h, d, held.Load())
	}
	// A phone that comes to watch wakes an asleep display, once; a second
	// phone wakes it again; a system-only blocker does not.
	if woke.Load() != 1 {
		t.Errorf("woke %d times for the first phone, want 1", woke.Load())
	}
	keep(`{"blockers": {"1": true}}`)
	keep(`{"blockers": {"1": true, "3": false}}`)
	if woke.Load() != 1 {
		t.Errorf("woke %d times with no new phone, want 1", woke.Load())
	}
	keep(`{"blockers": {"1": true, "4": true}}`)
	if woke.Load() != 2 {
		t.Errorf("woke %d times after a second phone, want 2", woke.Load())
	}
	keep(`{"blockers": {}}`)
	if h, _ := a.fa6KeepAwakeHeld(); h || held.Load() != 0 {
		t.Errorf("released: %v %d", h, held.Load())
	}
	keep(`{"blockers": {"2": false}}`)
	a.Close()
	time.Sleep(200 * time.Millisecond)
	if held.Load() != 0 {
		t.Error("still held after the app closed")
	}
	fed := s.fed.Load()
	time.Sleep(600 * time.Millisecond)
	if s.fed.Load() != fed {
		t.Error("the feed runs after close")
	}
}

// TestE2EFa6Zoom is the View menu's Actual Size / Zoom In / Zoom Out on
// the main window: Chromium's steps, on top of ui.fontSize, kept across a
// restart, light and dark.
func TestE2EFa6Zoom(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	file := filepath.Join(t.TempDir(), "native-zoom")
	defer func(f func() string) { fa6ZoomFile = f; fa6ZoomReset() }(fa6ZoomFile)
	fa6ZoomFile = func() string { return file }
	fa6ZoomReset()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	a.Connect(base)
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	tt.Advance(time.Second)

	menu := a.fa6ViewMenu()
	item := map[string]*mygo.MenuItem{}
	for _, it := range menu.Submenu {
		item[string(it.Role)] = it
	}
	choose := func(role string) {
		item[role].Click(item[role], nil)
		tt.Advance(300 * time.Millisecond)
	}
	if menu.Role != mygo.RoleViewMenu || item["zoomIn"] == nil || item["zoomOut"] == nil || item["resetZoom"] == nil || item["togglefullscreen"] == nil {
		t.Fatalf("View menu: %+v", menu.Submenu)
	}
	label := "New Chat"
	height := func() float32 {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %q on screen: %v", label, tt.Texts())
		}
		return r.H
	}
	h1 := height()
	choose("zoomIn")
	choose("zoomIn")
	if z := fa6ZoomLevel(); z != 1.25 {
		t.Fatalf("zoom after two Zoom In: %v", z)
	}
	if h := height(); h < h1*1.15 {
		t.Errorf("text %v high at 125%%, %v at 100%%", h, h1)
	}
	if b, _ := os.ReadFile(file); strings.TrimSpace(string(b)) != "1.25" {
		t.Errorf("saved %q", b)
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, "fa6-zoom125-"+scheme)
	}
	tt.SetDark(false)
	// A restart reads it back.
	fa6ZoomReset()
	if z := fa6ZoomLevel(); z != 1.25 {
		t.Errorf("zoom after a restart: %v", z)
	}
	for range 3 {
		choose("zoomOut")
	}
	if z := fa6ZoomLevel(); z != 0.9 {
		t.Errorf("zoom after three Zoom Out: %v", z)
	}
	choose("resetZoom")
	if z := fa6ZoomLevel(); z != 1 {
		t.Errorf("zoom after Actual Size: %v", z)
	}
	if h := height(); h < h1*0.98 || h > h1*1.02 {
		t.Errorf("text %v high after Actual Size, %v before", h, h1)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(file); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Actual Size left the saved level")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
