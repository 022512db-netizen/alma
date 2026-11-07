//go:build e2e

package app

// The phone's live browser (k3_iablive.go) against a server with
// server-patches/iab-live-host.patch: a fake phone dials /ws/iab/<thread>
// like the iOS app's BrowserLiveModel, the server relays it over the host
// socket, and this app answers in iab-live.ts's protocol. The Tester has
// no web views, so tabs get brIabFake pages (scripted Eval, a blank PNG
// capture); a stock server skips.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

type k3Phone struct {
	c    *websocket.Conn
	mu   sync.Mutex
	msgs []map[string]any
	read int // messages already matched
}

func k3DialPhone(t *testing.T, base, threadID string) *k3Phone {
	t.Helper()
	u := "ws" + strings.TrimPrefix(base, "http") + "/ws/iab/" + threadID
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(32 << 20)
	ph := &k3Phone{c: c}
	go func() {
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(data, &m) == nil {
				ph.mu.Lock()
				ph.msgs = append(ph.msgs, m)
				ph.mu.Unlock()
			}
		}
	}()
	return ph
}

func (ph *k3Phone) send(t *testing.T, m map[string]any) {
	t.Helper()
	b, _ := json.Marshal(m)
	if err := ph.c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

// expect waits for the next message (after the last matched one) that
// satisfies cond and returns it.
func (ph *k3Phone) expect(t *testing.T, p *pump, tt *ui.Tester, what string, cond func(m map[string]any) bool) map[string]any {
	t.Helper()
	var got map[string]any
	p.until(t, what, 15*time.Second, tt, func() bool {
		ph.mu.Lock()
		defer ph.mu.Unlock()
		for i := ph.read; i < len(ph.msgs); i++ {
			if cond(ph.msgs[i]) {
				got, ph.read = ph.msgs[i], i+1
				return true
			}
		}
		return false
	})
	return got
}

func k3Typ(typ string) func(m map[string]any) bool {
	return func(m map[string]any) bool { return m["type"] == typ }
}

func k3Post(t *testing.T, base, path string, body any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(base+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode >= 300 {
		t.Fatalf("POST %s: %d %v", path, resp.StatusCode, out)
	}
	return out
}

func k3Tabs(m map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := m["tabs"].([]any)
	for _, x := range list {
		if tm, ok := x.(map[string]any); ok {
			out = append(out, tm)
		}
	}
	return out
}

func TestE2EK3IabLive(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	resp, err := http.Get(base + "/api/iab/host")
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Skip("server has no /api/iab/host (server-patches/iab-native-host.patch not applied)")
	}
	if info["live"] != true {
		t.Skip("server has no live relay (server-patches/iab-live-host.patch not applied)")
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var fakesMu sync.Mutex
	fakes := map[string]*brIabFake{}
	a.brIab().newFake = func(tab *bpTab) brIabPage {
		f := &brIabFake{url: tab.url}
		fakesMu.Lock()
		fakes[tab.id] = f
		fakesMu.Unlock()
		return f
	}
	fakeOf := func(id string) *brIabFake {
		fakesMu.Lock()
		defer fakesMu.Unlock()
		return fakes[id]
	}
	tt := ui.NewTester(a.View, 1280, 800)
	// A thread in its own workspace.
	ws := k3Post(t, base, "/api/workspaces", map[string]any{"path": t.TempDir(), "name": "k3 live"})
	wsID, _ := ws["id"].(string)
	if wsID == "" {
		t.Fatalf("workspace: %v", ws)
	}
	th := k3Post(t, base, "/api/threads", map[string]any{"title": "k3 live", "workspaceId": wsID})
	threadID, _ := th["id"].(string)
	if threadID == "" {
		t.Fatalf("thread: %v", th)
	}

	// No host yet: Electron's own iab-live.ts serves the phone (headless,
	// so nothing is bound), unchanged by the patch.
	ph0 := k3DialPhone(t, base, threadID)
	if st := ph0.expect(t, p, tt, "status from iab-live.ts", k3Typ("status")); st["bound"] != false {
		t.Fatalf("status without a host: %v", st)
	}
	ph0.c.CloseNow()

	a.Connect(base)
	defer a.Close()
	p.until(t, "host registered", 20*time.Second, tt, func() bool {
		ok, _ := brIabHostInfo(base)
		return ok && a.brIab().host.Live()
	})

	// The agent browses in that workspace, then the phone opens its Browser.
	if code, out := brIabCall(t, p, tt, base, "navigate", map[string]any{"url": "https://example.test/k3", "workspace": wsID}); code != 200 {
		t.Fatalf("navigate: %d %v", code, out)
	}
	ph := k3DialPhone(t, base, threadID)
	defer ph.c.CloseNow()

	st := ph.expect(t, p, tt, "status bound", k3Typ("status"))
	if st["bound"] != true || st["url"] != "https://example.test/k3" {
		t.Fatalf("status: %v", st)
	}
	tabs := ph.expect(t, p, tt, "tabs", k3Typ("tabs"))
	tl := k3Tabs(tabs)
	if len(tl) != 1 || tl[0]["url"] != "https://example.test/k3" || tl[0]["agent"] != true || tabs["activeId"] != tl[0]["id"] {
		t.Fatalf("tabs: %v", tabs)
	}
	agentID := tl[0]["id"].(string)
	vp := ph.expect(t, p, tt, "viewport", k3Typ("viewport"))
	if vp["width"] != 100.0 || vp["height"] != 50.0 {
		t.Fatalf("viewport: %v", vp)
	}
	fr := ph.expect(t, p, tt, "frame", k3Typ("frame"))
	jp, err := base64.StdEncoding.DecodeString(fr["data"].(string))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(jp))
	if err != nil {
		t.Fatalf("frame is not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 100 || fr["width"] != 100.0 || fr["height"] != 50.0 || fr["seq"] != 1.0 {
		t.Fatalf("frame: %dx%d %v %v seq %v", b.Dx(), b.Dy(), fr["width"], fr["height"], fr["seq"])
	}

	// Input reaches the page.
	fk := fakeOf(agentID)
	ph.send(t, map[string]any{"type": "tap", "x": 10, "y": 20})
	ph.send(t, map[string]any{"type": "double_tap", "x": 11, "y": 21})
	ph.send(t, map[string]any{"type": "scroll", "x": 5, "y": 6, "dx": 0, "dy": 120})
	ph.send(t, map[string]any{"type": "text", "text": "hello k3"})
	ph.send(t, map[string]any{"type": "key", "key": "Enter"})
	p.until(t, "input reaches the page", 10*time.Second, tt, func() bool {
		return fk.saw(`(10, 20, "click", "left", 1)`) && fk.saw(`(11, 21, "double_click", "left", 2)`) &&
			fk.saw(`(5, 6, 0, 120)`) && fk.saw(`insertText', false, t)`) && fk.saw(`"hello k3"`) && fk.saw(`(["Enter"], 0)`)
	})

	// "+" opens a blank tab: nothing bound, the strip has two tabs.
	ph.send(t, map[string]any{"type": "tab", "action": "new"})
	st = ph.expect(t, p, tt, "status unbound", k3Typ("status"))
	if st["bound"] != false {
		t.Fatalf("status after new tab: %v", st)
	}
	tabs = ph.expect(t, p, tt, "tabs after new", k3Typ("tabs"))
	if tl = k3Tabs(tabs); len(tl) != 2 || tabs["activeId"] != tl[1]["id"] || tl[1]["url"] != "" {
		t.Fatalf("tabs after new: %v", tabs)
	}
	// Page input with nothing attached is dropped.
	ph.send(t, map[string]any{"type": "tap", "x": 77, "y": 88})

	// Viewing the agent tab binds it again.
	ph.send(t, map[string]any{"type": "tab", "action": "view", "id": agentID})
	st = ph.expect(t, p, tt, "status rebound", k3Typ("status"))
	if st["bound"] != true || st["url"] != "https://example.test/k3" {
		t.Fatalf("status after view: %v", st)
	}
	if fk.saw(`(77, 88,`) {
		t.Fatal("a tap with nothing attached reached a page")
	}

	// Typing an address claims the active tab for the user.
	ph.send(t, map[string]any{"type": "navigate", "url": "example.test/typed"})
	pg := ph.expect(t, p, tt, "page pending", k3Typ("page"))
	if pg["url"] != "https://example.test/typed" || pg["loading"] != true || pg["title"] != "" {
		t.Fatalf("page after navigate: %v", pg)
	}
	ph.expect(t, p, tt, "strip claims the tab", func(m map[string]any) bool {
		if m["type"] != "tabs" {
			return false
		}
		for _, x := range k3Tabs(m) {
			if x["id"] == agentID {
				return x["url"] == "https://example.test/typed" && x["agent"] == false
			}
		}
		return false
	})
	// A search: encodeURIComponent, not form encoding.
	ph.send(t, map[string]any{"type": "navigate", "url": "hello world's (k3)"})
	pg = ph.expect(t, p, tt, "page search", func(m map[string]any) bool {
		u, _ := m["url"].(string)
		return m["type"] == "page" && strings.HasPrefix(u, "https://www.google.com/")
	})
	if pg["url"] != "https://www.google.com/search?q=hello%20world's%20(k3)" {
		t.Fatalf("search url: %v", pg)
	}

	// A new tab with an address opens it in the strip, then closes.
	ph.send(t, map[string]any{"type": "tab", "action": "new", "url": "example.test/second"})
	st = ph.expect(t, p, tt, "status second tab", func(m map[string]any) bool {
		return m["type"] == "status" && m["url"] == "https://example.test/second"
	})
	tabs = ph.expect(t, p, tt, "tabs second", k3Typ("tabs"))
	tl = k3Tabs(tabs)
	if len(tl) != 2 || tabs["activeId"] != tl[1]["id"] || tl[1]["url"] != "https://example.test/second" || tl[1]["agent"] != false {
		t.Fatalf("tabs after new url: %v", tabs)
	}
	ph.send(t, map[string]any{"type": "tab", "action": "close", "id": tl[1]["id"]})
	ph.expect(t, p, tt, "tabs after close", func(m map[string]any) bool {
		return m["type"] == "tabs" && len(k3Tabs(m)) == 1 && m["activeId"] == agentID
	})

	// No video bridge: the phone stays on JPEG frames (the bridge is
	// e2e_z4_test.go's).
	if !herdr.Z4RTCAvailable() {
		ph.send(t, map[string]any{"type": "rtc_start"})
		if r := ph.expect(t, p, tt, "rtc", k3Typ("rtc")); r["state"] != "unavailable" {
			t.Fatalf("rtc: %v", r)
		}
	}

	// The host goes away: the phone is told nothing is bound.
	a.brIab().host.Close()
	ph.expect(t, p, tt, "status after host left", func(m map[string]any) bool {
		return m["type"] == "status" && m["bound"] == false
	})
	ph.expect(t, p, tt, "empty strip after host left", func(m map[string]any) bool {
		return m["type"] == "tabs" && len(k3Tabs(m)) == 0
	})
}
