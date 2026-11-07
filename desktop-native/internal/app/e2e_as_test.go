//go:build e2e

package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/asdaemon"
)

// asE2EDaemon is a fake AlmaComputerUse daemon: ping, the hotkey monitor,
// frontmost and capture (a real JPEG under out_dir), plus pushed events.
type asE2EDaemon struct {
	mu     sync.Mutex
	conns  []net.Conn
	cmds   []string
	args   []map[string]any
	refuse bool // monitor_start answers started=false (AX not granted)
	shot   string
}

func asE2EStart(t *testing.T) (*asE2EDaemon, string, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "as")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "cu.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	d := &asE2EDaemon{}
	t.Cleanup(func() {
		ln.Close()
		d.mu.Lock()
		for _, c := range d.conns {
			c.Close()
		}
		d.mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.conns = append(d.conns, c)
			d.mu.Unlock()
			go d.serve(c)
		}
	}()
	return d, sock, dir
}

func (d *asE2EDaemon) serve(c net.Conn) {
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var req struct {
			ID   string         `json:"id"`
			Cmd  string         `json:"cmd"`
			Args map[string]any `json:"args"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		d.mu.Lock()
		d.cmds = append(d.cmds, req.Cmd)
		d.args = append(d.args, req.Args)
		refuse := d.refuse
		d.mu.Unlock()
		var data any = map[string]any{}
		switch req.Cmd {
		case "ping":
			data = map[string]any{"pong": true}
		case "appshot_monitor_start":
			if refuse {
				data = map[string]any{"started": false, "supported": false,
					"error": "Alma needs Accessibility permission to watch for the double tap."}
			} else {
				data = map[string]any{"started": true, "supported": true, "hotkey": req.Args["hotkey"]}
			}
		case "appshot_frontmost":
			data = asE2EFront()
		case "appshot_capture":
			out, _ := req.Args["out_dir"].(string)
			p := filepath.Join(out, "appshot-e2e.jpg")
			_ = os.WriteFile(p, asE2EJPEG(), 0o644)
			d.mu.Lock()
			d.shot = p
			d.mu.Unlock()
			data = map[string]any{"imagePath": p, "width": 960, "height": 600, "scaleFactor": 2,
				"axText": "", "app": asE2EFront()}
		}
		b, _ := json.Marshal(map[string]any{"id": req.ID, "ok": true, "data": data})
		c.Write(append(b, '\n'))
	}
}

func (d *asE2EDaemon) push(topic string, payload any) {
	b, _ := json.Marshal(map[string]any{"evt": true, "topic": topic, "payload": payload})
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.conns {
		c.Write(append(b, '\n'))
	}
}

func (d *asE2EDaemon) saw(cmd string) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, c := range d.cmds {
		if c == cmd {
			return d.args[i]
		}
	}
	return nil
}

func asE2EFront() map[string]any {
	return map[string]any{"found": true, "bundleIdentifier": "com.apple.Safari", "name": "Safari", "pid": 4242,
		"windowId": 7, "windowTitle": "Example Domain",
		"windowFrame": map[string]any{"x": 120, "y": 80, "width": 960, "height": 600},
		"iconDataURL": asE2EIcon()}
}

// asE2EJPEG is a window-ish picture: a title bar over a gradient page.
func asE2EJPEG() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 960, 600))
	for y := range 600 {
		for x := range 960 {
			c := color.RGBA{uint8(40 + x*160/960), uint8(90 + y*120/600), 200, 255}
			if y < 44 {
				c = color.RGBA{232, 232, 236, 255}
			}
			im.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, im, &jpeg.Options{Quality: 85})
	return b.Bytes()
}

// asE2EIcon is a blue round "compass" as a PNG data URL.
func asE2EIcon() string {
	im := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			dx, dy := x-32, y-32
			if dx*dx+dy*dy <= 30*30 {
				im.Set(x, y, color.RGBA{30, 136, 229, 255})
				if dx == dy || dx == -dy {
					im.Set(x, y, color.RGBA{255, 255, 255, 255})
				}
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// asE2EInject points the Appshots service at the fake daemon.
func asE2EInject(a *App, sock, dir string) {
	s := a.asSvc()
	s.mu.Lock()
	s.resolved, s.helper, s.dataDir = true, "fake", dir
	s.cl = &asdaemon.Client{Socket: sock}
	s.mu.Unlock()
}

func asE2EHas(v any, sub string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, sub)
	case []any:
		for _, e := range x {
			if asE2EHas(e, sub) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if asE2EHas(e, sub) {
				return true
			}
		}
	}
	return false
}

// TestE2EAsComposer: a double tap from the daemon captures the frontmost
// window, lands it as a badged image chip, late AX text fills its hidden
// context, and the sent message carries the <appshot> block.
func TestE2EAsComposer(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	prov := map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"}
	b, _ := json.Marshal(prov)
	if resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(b)); err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			cmpE2EPost(t, "PUT", base+"/api/providers/fake", prov)
		}
	}
	cmpE2EPost(t, "PUT", base+"/api/providers/fake/models", map[string]any{
		"models": []string{"fake-1"},
		"availableModels": []any{map[string]any{"id": "fake-1", "name": "fake-1", "capabilityOverrides": map[string]any{
			"vision": true, "functionCalling": true, "contextWindow": 200000,
		}}},
	})
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"chat": map[string]any{"defaultModel": "fake:fake-1"},
	}); err != nil {
		t.Fatal(err)
	}
	d, sock, dir := asE2EStart(t)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	asE2EInject(a, sock, dir)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != "" && a.settingsTree != nil
	})
	// The startup restore (no stored hotkey) disarms; arm after it.
	p.until(t, "restore", 5*time.Second, tt, func() bool { return d.saw("appshot_monitor_stop") != nil })
	go a.asSetHotkey("DoubleCommand")
	p.until(t, "armed", 5*time.Second, tt, func() bool { return a.asSvc().state().active })
	if args := d.saw("appshot_monitor_start"); args == nil || args["hotkey"] != "DoubleCommand" {
		t.Fatalf("monitor_start args = %v", args)
	}
	tt.Move(700, 60)
	tt.Advance(500 * time.Millisecond)

	// The double tap: the monitor's cached frontmost is used as is.
	d.push("appshot.monitor", map[string]any{"type": "down", "hotkey": "DoubleCommand", "frontmost": asE2EFront()})
	p.until(t, "chip", 10*time.Second, tt, func() bool {
		atts := a.cmp.atts[""]
		return len(atts) == 1 && !atts[0].uploading && atts[0].thumb != nil
	})
	at := a.cmp.atts[""][0]
	d.mu.Lock()
	shotPath := d.shot
	d.mu.Unlock()
	if at.filePath != shotPath || at.mediaType != "image/jpeg" || !strings.HasPrefix(at.name, "appshot-Safari-appshot-") {
		t.Fatalf("chip = %q %q %q (shot %q)", at.name, at.mediaType, at.filePath, shotPath)
	}
	if args := d.saw("appshot_capture"); args == nil || args["bundle"] != "com.apple.Safari" ||
		args["out_dir"] != filepath.Join(dir, "appshots") || d.saw("appshot_frontmost") != nil {
		t.Fatalf("capture args = %v (frontmost asked: %v)", args, d.saw("appshot_frontmost") != nil)
	}
	// Late AX text fills the hidden context.
	d.push("appshot.update", map[string]any{"type": "ax_text", "imagePath": shotPath,
		"axText": "Example Domain\nThis domain is for use in illustrative examples in documents."})
	p.until(t, "ax text", 5*time.Second, tt, func() bool {
		c := a.asSvc().ctxs[shotPath]
		return c != nil && c.axText != ""
	})
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "as-chip-light")
	if r, ok := tt.Find("Safari"); ok {
		t.Logf("badge tooltip region %v", r)
	}
	tt.SetDark(true)
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "as-chip-dark")
	tt.SetDark(false)
	tt.Advance(300 * time.Millisecond)

	if !a.cmpSubmit("", "What is on this page?") {
		t.Fatal("submit refused")
	}
	if len(a.asSvc().ctxs) != 0 {
		t.Fatalf("contexts not cleared: %d", len(a.asSvc().ctxs))
	}
	p.until(t, "thread", 10*time.Second, tt, func() bool { return a.current != "" })
	want := "<appshot app=\"com.apple.Safari\" name=\"Safari\">\n# Appshot of Safari · Example Domain\n\nExample Domain\n"
	p.until(t, "sent message", 15*time.Second, tt, func() bool {
		resp, err := http.Get(base + "/api/threads/" + a.current + "/messages")
		if err != nil {
			return false
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var v any
		_ = json.Unmarshal(raw, &v)
		return asE2EHas(v, want) && asE2EHas(v, "</appshot>\n\nWhat is on this page?")
	})
	tt.Advance(800 * time.Millisecond)
	shot(t, tt, "as-sent-light")
}

// TestE2EAsSettings shoots the Appshots page armed, refused for
// Accessibility (with the System Settings link) and unsupported.
func TestE2EAsSettings(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	d, sock, dir := asE2EStart(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	asE2EInject(a, sock, dir)
	a.sw.tab = "appshots"
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	p.until(t, "restore", 5*time.Second, tt, func() bool { return d.saw("appshot_monitor_stop") != nil })
	settle := func(dur time.Duration) {
		end := time.Now().Add(dur)
		for virt := time.Duration(0); time.Now().Before(end) || virt < dur; virt += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	remount := func() *asState {
		delete(a.sw.pages, "appshots")
		tt.Frame()
		st := pageState[asState](&a.sw, "appshots")
		p.until(t, "prewarm", 5*time.Second, tt, func() bool { return st.mounted && !st.warming })
		settle(600 * time.Millisecond)
		return st
	}
	both := func(name string) {
		shot(t, tt, name+"-light")
		tt.SetDark(true)
		settle(400 * time.Millisecond)
		shot(t, tt, name+"-dark")
		tt.SetDark(false)
		settle(300 * time.Millisecond)
	}

	// Armed on Double Command.
	if snap := a.asSetHotkey("DoubleCommand"); !snap.active {
		t.Fatalf("not armed: %+v", snap)
	}
	st := remount()
	if st.snap.hotkey != "DoubleCommand" || st.err != "" {
		t.Fatalf("armed state = %+v err %q", st.snap, st.err)
	}
	if _, ok := tt.Find("⌘ + ⌘"); !ok {
		t.Fatalf("hotkey label missing: %v", tt.Texts())
	}
	both("as-settings-armed")

	// The tap refused: Accessibility not granted.
	d.mu.Lock()
	d.refuse = true
	d.mu.Unlock()
	snap := a.asSetHotkey("DoubleOption")
	if snap.err == nil || snap.err.code != "ax_not_granted" || snap.active {
		t.Fatalf("refused state = %+v", snap)
	}
	st = remount()
	if _, ok := tt.Find("Open Accessibility settings"); !ok {
		t.Fatalf("AX link missing: %v", tt.Texts())
	}
	both("as-settings-ax")

	// No helper: the amber notice, the select and Capture disabled.
	s := a.asSvc()
	s.mu.Lock()
	s.helper, s.cl, s.err, s.hotkey = "", nil, nil, ""
	s.mu.Unlock()
	st = remount()
	if st.snap.supported {
		t.Fatal("still supported")
	}
	both("as-settings-unsupported")
}
