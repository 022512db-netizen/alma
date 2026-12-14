//go:build e2e

package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// brIabNativeFake is brIabFake with the engine hooks br_iab_*.go use:
// script dialogs, zoom and user agent, a page taller than its viewport,
// and (cdp) the DevTools protocol.
type brIabNativeFake struct {
	*brIabFake
	mu      sync.Mutex
	dialog  func(d *mygo.ScriptDialog) bool
	zoom    float64
	ua      string
	scrollY float64
	cdp     bool
	sent    []string
}

func (f *brIabNativeFake) SetDialogHandler(fn func(d *mygo.ScriptDialog) bool) {
	f.mu.Lock()
	f.dialog = fn
	f.mu.Unlock()
}

// open raises a dialog the way the engine does; true when the host took it.
func (f *brIabNativeFake) open(d *mygo.ScriptDialog) bool {
	f.mu.Lock()
	fn := f.dialog
	f.mu.Unlock()
	return fn != nil && fn(d)
}

func (f *brIabNativeFake) Zoom() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.zoom == 0 {
		return 1
	}
	return f.zoom
}
func (f *brIabNativeFake) SetZoom(z float64) { f.mu.Lock(); f.zoom = z; f.mu.Unlock() }
func (f *brIabNativeFake) SetUserAgent(ua string) {
	f.mu.Lock()
	f.ua = ua
	f.mu.Unlock()
}
func (f *brIabNativeFake) HasDevTools() bool { return f.cdp }
func (f *brIabNativeFake) DevTools(method string, params json.RawMessage) (json.RawMessage, error) {
	f.mu.Lock()
	f.sent = append(f.sent, method+" "+string(params))
	f.mu.Unlock()
	switch method {
	case "DOM.getDocument":
		return json.RawMessage(`{"root":{"nodeId":1}}`), nil
	case "DOM.querySelector":
		if strings.Contains(string(params), "#nope") {
			return json.RawMessage(`{"nodeId":0}`), nil
		}
		return json.RawMessage(`{"nodeId":7}`), nil
	case "Page.captureSnapshot":
		return json.RawMessage(`{"data":"MIME-Version: 1.0\r\n\r\nfake"}`), nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

// Eval answers the measuring scripts; the rest is brIabFake's.
func (f *brIabNativeFake) Eval(js string) (any, error) {
	switch {
	case strings.HasPrefix(js, "[innerWidth, innerHeight, Math.max("):
		f.brIabFake.Eval(js)
		return []any{100.0, 50.0, 120.0, 0.0, 0.0}, nil
	case strings.Contains(js, "window.scrollTo(0, "):
		f.brIabFake.Eval(js)
		f.mu.Lock()
		defer f.mu.Unlock()
		var y float64
		fmt.Sscanf(js[strings.Index(js, "window.scrollTo(0, ")+len("window.scrollTo(0, "):], "%g", &y)
		f.scrollY = min(y, 70) // 120 tall, 50 high
		return f.scrollY, nil
	case strings.Contains(js, "instanceof HTMLInputElement"):
		f.brIabFake.Eval(js)
		if strings.Contains(js, "#nope") {
			return "none", nil
		}
		return "ok", nil
	case strings.Contains(js, "new DataTransfer()"):
		f.brIabFake.Eval(js)
		return "ok", nil
	case strings.Contains(js, "documentElement.outerHTML") && strings.Contains(js, "res: [...res]"):
		f.brIabFake.Eval(js)
		return map[string]any{"url": f.URL(), "title": "Fake", "html": "<!DOCTYPE html>\n<html><body>hi é</body></html>", "res": []any{}, "css": ""}, nil
	}
	return f.brIabFake.Eval(js)
}

// Capture is a @2x viewport, painted with the scroll position so the
// stitched halves are told apart.
func (f *brIabNativeFake) Capture() ([]byte, error) {
	f.mu.Lock()
	y := f.scrollY
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	c := color.RGBA{255, 0, 0, 255}
	if y > 0 {
		c = color.RGBA{0, 0, 255, 255}
	}
	for i := 0; i < 200*100; i++ {
		img.Set(i%200, i/200, c)
	}
	img.Set(0, 0, color.RGBA{1, 2, 3, 255}) // not a flat capture
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

// brIabDirect runs an op through the host handler, pumping the UI.
func brIabDirect(t *testing.T, a *App, p *pump, tt *ui.Tester, op string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	type res struct {
		code int
		out  any
	}
	ch := make(chan res, 1)
	go func() {
		c, o := a.brIabHandle(api.BrIabRequest{Op: op, Body: b})
		ch <- res{c, o}
	}()
	var r res
	got := false
	p.until(t, "iab "+op, 30*time.Second, tt, func() bool {
		select {
		case r = <-ch:
			got = true
		default:
		}
		return got
	})
	raw, _ := json.Marshal(r.out)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return r.code, out
}

// TestE2EBrIabNative: the IAB ops WebKit used to refuse (dialog, viewport,
// cdp, upload, MHTML, fullPage screenshot) and auto-PiP, on the host
// handler with an engine-shaped fake page; then the same ops through a
// WebView2-shaped fake (cdp) send Electron's own DevTools commands.
func TestE2EBrIabNative(t *testing.T) {
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var fk *brIabNativeFake
	var cdp bool
	a.brIab().newFake = func(tab *bpTab) brIabPage {
		fk = &brIabNativeFake{brIabFake: &brIabFake{}, cdp: cdp}
		return fk
	}
	tt := ui.NewTester(a.View, 1280, 800)
	defer a.Close()

	if code, out := brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/a"}); code != 200 || out["url"] != "https://example.test/a" {
		t.Fatalf("navigate: %d %v", code, out)
	}
	tabID := ""
	p.until(t, "agent tab", 5*time.Second, tt, func() bool {
		if w := a.bpS().ws[bpNoWorkspace]; w != nil && w.find(w.agent) != nil {
			tabID = w.find(w.agent).id
		}
		return tabID != ""
	})

	// Auto-PiP: the panel is not on screen, so the agent's tab is mirrored.
	var pip []string
	p.until(t, "auto pip", 5*time.Second, tt, func() bool {
		pip = nil
		for _, it := range a.bpS().pip.items {
			pip = append(pip, it.id)
		}
		return len(pip) == 1
	})
	if pip[0] != "browser:"+bpNoWorkspace { // one mirror per workspace (c4_pip.go)
		t.Fatalf("auto pip item: %v", pip)
	}
	// The user closes it: the next navigate does not bring it back.
	a.brIabPipNoteClose(a.bpPipActive())
	a.bpPipClose()
	brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/a2"})
	if n := len(a.bpS().pip.items); n != 0 {
		t.Fatalf("auto pip came back after the user closed it: %d items", n)
	}
	// Asked for by hand, it is wanted again; and with chat.browserAutoPip
	// false or computerUsePipEnabled false (and browserAutoPip unset)
	// nothing opens (Discord: cheng).
	brIabPipManual(fk.tab(a))
	a.settingsTree = map[string]any{"chat": map[string]any{"browserAutoPip": false}}
	brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/a3"})
	if n := len(a.bpS().pip.items); n != 0 {
		t.Fatalf("auto pip with browserAutoPip false: %d items", n)
	}
	a.settingsTree = map[string]any{"computerUsePipEnabled": false}
	brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/a4"})
	if n := len(a.bpS().pip.items); n != 0 {
		t.Fatalf("auto pip with computerUsePipEnabled false: %d items", n)
	}
	a.settingsTree = nil
	brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/a"})
	if n := len(a.bpS().pip.items); n != 1 {
		t.Fatalf("auto pip after a manual show: %d items", n)
	}

	// Dialogs: watch, a pending confirm, get, accept, nothing left.
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "watch"}); out["success"] != true || out["value"].(map[string]any)["watching"] != true || out["value"].(map[string]any)["auto"] != nil {
		t.Fatalf("dialog watch: %v", out)
	}
	type ans struct {
		accept bool
		text   string
	}
	answers := make(chan ans, 4)
	answer := func(accept bool, text string) { answers <- ans{accept, text} }
	if !fk.open(mygo.NewScriptDialog("prompt", "Name?", "anon", "https://example.test/a", answer)) {
		t.Fatal("watching host did not take the dialog")
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "get"}); out["success"] != true {
		t.Fatalf("dialog get: %v", out)
	} else if v, _ := out["value"].(map[string]any); v["type"] != "prompt" || v["message"] != "Name?" || v["defaultPrompt"] != "anon" || v["url"] != "https://example.test/a" {
		t.Fatalf("dialog get value: %v", out)
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "accept", "text": "Ada"}); out["success"] != true {
		t.Fatalf("dialog accept: %v", out)
	}
	if got := <-answers; !got.accept || got.text != "Ada" {
		t.Fatalf("dialog answered %+v", got)
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "get"}); out["value"] != nil {
		t.Fatalf("dialog still pending: %v", out)
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "dismiss"}); out["success"] != false || !strings.Contains(out["error"].(string), "No dialog is showing") {
		t.Fatalf("dismiss with nothing open: %v", out)
	}
	// auto accept answers a prompt with its default at once.
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "watch", "auto": "accept"}); out["value"].(map[string]any)["auto"] != "accept" {
		t.Fatalf("dialog watch auto: %v", out)
	}
	fk.open(mygo.NewScriptDialog("prompt", "Name?", "anon", "", answer))
	if got := <-answers; !got.accept || got.text != "anon" {
		t.Fatalf("auto accept answered %+v", got)
	}
	// CDP's handleJavaScriptDialog lands on the same session.
	brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "watch", "auto": ""})
	fk.open(mygo.NewScriptDialog("confirm", "Sure?", "", "", answer))
	if code, out := brIabDirect(t, a, p, tt, "cdp", map[string]any{"method": "Page.handleJavaScriptDialog", "params": map[string]any{"accept": false}}); code != 200 {
		t.Fatalf("cdp handleJavaScriptDialog: %d %v", code, out)
	}
	if got := <-answers; got.accept {
		t.Fatalf("cdp dismiss answered %+v", got)
	}
	// stop gives the dialogs back to the engine.
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "stop"}); out["success"] != true {
		t.Fatalf("dialog stop: %v", out)
	}
	if fk.open(mygo.NewScriptDialog("alert", "hi", "", "", answer)) {
		t.Fatal("host still took dialogs after stop")
	}

	// Viewport: the override is kept for the layout and the UA applied;
	// clear drops it (the UA stays, as in Electron).
	if _, out := brIabDirect(t, a, p, tt, "viewport", map[string]any{"width": 390, "height": 844, "mobile": true, "userAgent": "Phone/1"}); out["success"] != true {
		t.Fatalf("viewport: %v", out)
	}
	if vp := brIabVpOf(tabID); vp == nil || vp.w != 390 || vp.h != 844 || fk.ua != "Phone/1" {
		t.Fatalf("viewport state: %+v ua=%q", vp, fk.ua)
	}
	if _, out := brIabDirect(t, a, p, tt, "viewport", map[string]any{}); out["success"] != true || brIabVpOf(tabID) != nil || fk.ua != "Phone/1" {
		t.Fatalf("viewport clear: %v", out)
	}

	// CDP on WebKit: mapped methods answer CDP's shapes, others fail.
	if code, out := brIabDirect(t, a, p, tt, "cdp", map[string]any{"method": "Runtime.evaluate", "params": map[string]any{"expression": "return (6*7)"}}); code != 200 {
		t.Fatalf("cdp evaluate: %d %v", code, out)
	} else if r := out["result"].(map[string]any)["result"].(map[string]any); r["type"] != "number" || r["value"] != 42.0 {
		t.Fatalf("cdp evaluate result: %v", out)
	}
	if code, out := brIabDirect(t, a, p, tt, "cdp", map[string]any{"method": "DOM.enable"}); code != 200 {
		t.Fatalf("cdp enable: %d %v", code, out)
	}
	if code, out := brIabDirect(t, a, p, tt, "cdp", map[string]any{"method": "Tracing.start"}); code != 500 || !strings.Contains(out["error"].(string), "'Tracing.start' wasn't found") {
		t.Fatalf("cdp unknown: %d %v", code, out)
	}

	// Upload: missing file, no element, then the DataTransfer path.
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(file, []byte("hello"), 0o644)
	if _, out := brIabDirect(t, a, p, tt, "upload", map[string]any{"selector": "#f", "files": []string{filepath.Join(dir, "nope.txt")}}); out["success"] != false || !strings.Contains(out["error"].(string), "File not found: ") {
		t.Fatalf("upload missing: %v", out)
	}
	if _, out := brIabDirect(t, a, p, tt, "upload", map[string]any{"selector": "#nope", "file": file}); out["success"] != false || out["error"] != `No element matches #nope (expected an <input type="file">)` {
		t.Fatalf("upload no element: %v", out)
	}
	if _, out := brIabDirect(t, a, p, tt, "upload", map[string]any{"selector": "#f", "file": file}); out["success"] != true {
		t.Fatalf("upload: %v", out)
	} else if fs := out["value"].(map[string]any)["files"].([]any); len(fs) != 1 || fs[0] != file {
		t.Fatalf("upload files: %v", out)
	}
	if !fk.saw(base64.StdEncoding.EncodeToString([]byte("hello"))) || !fk.saw("new DataTransfer()") {
		t.Fatal("upload did not hand the file to the page")
	}

	// MHTML: a multipart/related archive with the page as quoted-printable.
	if _, out := brIabDirect(t, a, p, tt, "export", map[string]any{"format": "mhtml", "out": dir + "/"}); out["success"] != true {
		t.Fatalf("mhtml: %v", out)
	} else {
		v := out["value"].(map[string]any)
		data, _ := os.ReadFile(v["path"].(string))
		s := string(data)
		if v["format"] != "mhtml" || !strings.HasSuffix(v["path"].(string), ".mhtml") || !strings.Contains(s, "Content-Type: multipart/related;") || !strings.Contains(s, "Content-Location: https://example.test/a") || !strings.Contains(s, "hi =C3=A9") {
			t.Fatalf("mhtml file: %v\n%s", out, s)
		}
	}

	// fullPage: two viewports stitched (red over blue) at CSS pixels.
	if code, out := brIabDirect(t, a, p, tt, "screenshot", map[string]any{"fullPage": true}); code != 200 || out["width"] != 100.0 || out["height"] != 120.0 {
		t.Fatalf("fullPage: %d %v", code, out)
	} else {
		raw, _ := base64.StdEncoding.DecodeString(out["image_base64"].(string))
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		top, bottom := img.At(50, 10), img.At(50, 110)
		if r, _, _, _ := top.RGBA(); r>>8 != 255 {
			t.Fatalf("fullPage top is %v (want the first viewport)", top)
		}
		if _, _, b, _ := bottom.RGBA(); b>>8 != 255 {
			t.Fatalf("fullPage bottom is %v (want the scrolled viewport)", bottom)
		}
		if !fk.saw("data-alma-iab-hid") {
			t.Error("fixed elements were not hidden after the first viewport")
		}
	}

	// WebView2-shaped page: Electron's own DevTools commands.
	cdp = true
	fk.cdp = true
	brIabDirect(t, a, p, tt, "viewport", map[string]any{"width": 390, "height": 844, "mobile": true})
	if code, out := brIabDirect(t, a, p, tt, "cdp", map[string]any{"method": "Network.enable", "params": map[string]any{"x": 1}}); code != 200 || out["result"].(map[string]any)["ok"] != true {
		t.Fatalf("cdp passthrough: %d %v", code, out)
	}
	brIabDirect(t, a, p, tt, "upload", map[string]any{"selector": "#f", "file": file})
	brIabDirect(t, a, p, tt, "export", map[string]any{"format": "mhtml", "out": dir + "/w.mhtml"})
	sent := strings.Join(fk.sent, "\n")
	for _, want := range []string{
		`Emulation.setDeviceMetricsOverride {"deviceScaleFactor":3,"height":844,"mobile":true,"screenHeight":844,"screenWidth":390,"width":390}`,
		`Emulation.setTouchEmulationEnabled {"enabled":true,"maxTouchPoints":5}`,
		`Network.enable {"x":1}`,
		`DOM.setFileInputFiles {"files":["` + file + `"],"nodeId":7}`,
		`Page.captureSnapshot {"format":"mhtml"}`,
	} {
		if !strings.Contains(sent, want) {
			t.Errorf("not sent: %s\nsent:\n%s", want, sent)
		}
	}
	if data, _ := os.ReadFile(dir + "/w.mhtml"); !strings.HasSuffix(string(data), "fake") {
		t.Errorf("CDP mhtml not written: %q", data)
	}
}

// tab is the fake's tab (the agent's).
func (f *brIabNativeFake) tab(a *App) *bpTab {
	w := a.bpS().ws[bpNoWorkspace]
	return w.find(w.agent)
}
