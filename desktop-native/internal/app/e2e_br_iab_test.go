//go:build e2e

package app

// The in-app browser host bridge (br_iab.go) against a server with
// server-patches/iab-native-host.patch: `alma iab`'s REST calls are
// forwarded over /ws/iab-host to this app. The Tester has no web views,
// so the tabs get a scripted page; the real-WebKit proof is the run on
// mac1 described in the report. A stock server skips (capability check).

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type brIabFake struct {
	mu      sync.Mutex
	url     string
	engine  bool
	scripts []string
}

func (f *brIabFake) Eval(js string) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts = append(f.scripts, js)
	switch {
	case js == "window.__almaIab ? true : false":
		return f.engine, nil
	case strings.Contains(js, "if (window.__almaIab) return true;"):
		f.engine = true
		return true, nil
	case strings.HasPrefix(js, "window.__almaIab.run("):
		return map[string]any{"success": true}, nil
	case js == "document.title":
		return "Fake " + f.url, nil
	case js == "[innerWidth, innerHeight]":
		return []any{100.0, 50.0}, nil
	case strings.Contains(js, "return (6*7)"):
		return 42.0, nil
	case strings.Contains(js, "innerText || ''"):
		return map[string]any{"url": f.url, "title": "Fake", "text": "hello page"}, nil
	}
	return true, nil
}
func (f *brIabFake) LoadURL(u string) error {
	f.mu.Lock()
	f.url = u
	f.engine = false
	f.mu.Unlock()
	return nil
}
func (f *brIabFake) URL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.url
}
func (f *brIabFake) CanGoBack() bool    { return false }
func (f *brIabFake) CanGoForward() bool { return false }
func (f *brIabFake) GoBack()            {}
func (f *brIabFake) GoForward()         {}
func (f *brIabFake) Reload()            {}
func (f *brIabFake) Capture() ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 200, 100))) // a @2x capture
	return buf.Bytes(), err
}
func (f *brIabFake) PDF() ([]byte, error) { return []byte("%PDF-1.4 fake"), nil }

func (f *brIabFake) saw(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.scripts {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// brIabCall posts like the CLI and pumps the UI until the answer comes.
func brIabCall(t *testing.T, p *pump, tt *ui.Tester, base, op string, body any) (int, map[string]any) {
	t.Helper()
	type res struct {
		code int
		out  map[string]any
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		b, _ := json.Marshal(body)
		resp, err := http.Post(base+"/api/iab/"+op, "application/json", bytes.NewReader(b))
		if err != nil {
			ch <- res{err: err}
			return
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		ch <- res{code: resp.StatusCode, out: out}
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
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r.code, r.out
}

func brIabHostInfo(base string) (bool, int) {
	resp, err := http.Get(base + "/api/iab/host")
	if err != nil {
		return false, 0
	}
	defer resp.Body.Close()
	var out struct {
		Connected bool `json:"connected"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out.Connected, resp.StatusCode
}

func TestE2EBrIabHost(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	if _, code := brIabHostInfo(base); code != 200 {
		t.Skip("server has no /api/iab/host (server-patches/iab-native-host.patch not applied)")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var fakesMu sync.Mutex
	fakes := map[string]*brIabFake{}
	a.brIab().newFake = func(tab *bpTab) brIabPage {
		f := &brIabFake{}
		fakesMu.Lock()
		fakes[tab.id] = f
		fakesMu.Unlock()
		return f
	}
	tt := ui.NewTester(a.View, 1280, 800)
	a.Connect(base)
	defer a.Close()
	p.until(t, "host registered", 20*time.Second, tt, func() bool {
		ok, _ := brIabHostInfo(base)
		return ok && a.brIab().host.Live()
	})

	// Nothing open yet: forwarded, answered by the host.
	if code, out := brIabCall(t, p, tt, base, "status", map[string]any{}); code != 200 || len(out["targets"].([]any)) != 0 {
		t.Fatalf("status before navigate: %d %v", code, out)
	}
	if _, out := brIabCall(t, p, tt, base, "click", map[string]any{"selector": "#go"}); out["success"] != false || !strings.Contains(out["error"].(string), "No in-app browser is open") {
		t.Fatalf("click with nothing open: %v", out)
	}

	// An unknown environment is a 400 with Electron's message.
	if code, out := brIabCall(t, p, tt, base, "navigate", map[string]any{"url": "https://example.test/a", "env": "nope"}); code != 400 || !strings.Contains(out["error"].(string), `No browser environment named "nope". Environments: "default"`) {
		t.Fatalf("navigate bad env: %d %v", code, out)
	}

	// navigate opens the agent's tab and answers IabPageInfo.
	code, out := brIabCall(t, p, tt, base, "navigate", map[string]any{"url": "https://example.test/a"})
	if code != 200 || out["url"] != "https://example.test/a" || out["title"] != "Fake https://example.test/a" || out["env"] != "Default" {
		t.Fatalf("navigate: %d %v", code, out)
	}
	var tab *bpTab
	p.until(t, "agent tab", 5*time.Second, tt, func() bool {
		w := a.bpS().ws[bpNoWorkspace]
		if w != nil {
			tab = w.find(w.agent)
		}
		return tab != nil && tab.origin == "agent" && tab.url == "https://example.test/a"
	})
	fakesMu.Lock()
	fk := fakes[tab.id]
	fakesMu.Unlock()

	// The published targets reach the server's status.
	p.until(t, "targets published", 5*time.Second, tt, func() bool {
		resp, err := http.Get(base + "/api/iab/host")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var h struct {
			Targets []struct {
				WorkspaceID string `json:"workspaceId"`
				URL         string `json:"url"`
			} `json:"targets"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&h)
		return len(h.Targets) == 1 && h.Targets[0].URL == "https://example.test/a"
	})

	// Locator ops install the server's engine, then run through it.
	if _, out := brIabCall(t, p, tt, base, "click", map[string]any{"selector": "#go"}); out["success"] != true {
		t.Fatalf("click: %v", out)
	}
	if !fk.saw("if (window.__almaIab) return true;") || !fk.saw(`\"args\":[\"#go\"]`) {
		t.Fatalf("click did not install the engine and run the locator: %q", fk.scripts)
	}
	if _, out := brIabCall(t, p, tt, base, "type", map[string]any{"selector": "#q", "text": "hi", "pressEnter": true}); out["success"] != true || !fk.saw(`\"m\":\"press\"`) {
		t.Fatalf("type: %v", out)
	}
	if _, out := brIabCall(t, p, tt, base, "eval", map[string]any{"code": "6*7"}); out["success"] != true || out["value"] != 42.0 {
		t.Fatalf("eval: %v", out)
	}
	if _, out := brIabCall(t, p, tt, base, "read", map[string]any{}); out["success"] != true {
		t.Fatalf("read: %v", out)
	} else if v, _ := out["value"].(map[string]any); v["text"] != "hello page" {
		t.Fatalf("read value: %v", out)
	}
	// The @2x capture comes back at CSS pixels.
	if code, out := brIabCall(t, p, tt, base, "screenshot", map[string]any{}); code != 200 || out["width"] != 100.0 || out["height"] != 50.0 || out["image_base64"] == "" {
		t.Fatalf("screenshot: %d %v", code, out)
	}
	if code, out := brIabCall(t, p, tt, base, "info", map[string]any{"workspace": bpNoWorkspace}); code != 200 || out["url"] != "https://example.test/a" {
		t.Fatalf("info: %d %v", code, out)
	}
	if code, out := brIabCall(t, p, tt, base, "info", map[string]any{"workspace": "ws-nope"}); code != 500 || !strings.Contains(out["error"].(string), "No in-app browser bound for workspace ws-nope") {
		t.Fatalf("info unknown ws: %d %v", code, out)
	}
	if _, out := brIabCall(t, p, tt, base, "cua", map[string]any{"action": "keypress", "keys": []string{"shift"}}); out["success"] != false {
		t.Fatalf("cua modifiers only: %v", out)
	}
	if _, out := brIabCall(t, p, tt, base, "cua", map[string]any{"action": "click", "x": 10, "y": 20}); out["success"] != true || !fk.saw("elementFromPoint(x, y)") {
		t.Fatalf("cua click: %v", out)
	}
	if code, out := brIabCall(t, p, tt, base, "cdp", map[string]any{"method": "Page.reload"}); code != 200 || out["result"] == nil {
		t.Fatalf("cdp: %d %v", code, out)
	}
	dir := t.TempDir()
	if _, out := brIabCall(t, p, tt, base, "export", map[string]any{"format": "pdf", "out": dir + "/"}); out["success"] != true {
		t.Fatalf("export: %v", out)
	} else if v, _ := out["value"].(map[string]any); v == nil || !strings.HasSuffix(v["path"].(string), ".pdf") {
		t.Fatalf("export value: %v", out)
	}
	// A second navigate reuses the agent's tab.
	if code, out := brIabCall(t, p, tt, base, "navigate", map[string]any{"url": "https://example.test/b"}); code != 200 || out["url"] != "https://example.test/b" {
		t.Fatalf("navigate again: %d %v", code, out)
	}
	if n := len(a.bpS().ws[bpNoWorkspace].tabs); n != 1 {
		t.Fatalf("second navigate opened a new tab: %d tabs", n)
	}
	// Routes the host does not own stay on the server.
	if resp, err := http.Get(base + "/api/iab/envs"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("envs: %v %v", resp, err)
	}

	// The host leaving: the server reports no host, /api/iab/* falls back.
	a.brIab().host.Close()
	p.until(t, "host gone", 10*time.Second, tt, func() bool {
		ok, _ := brIabHostInfo(base)
		return !ok
	})
}
