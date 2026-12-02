//go:build e2e

package app

// The artifacts dock against a sandboxed server, seeded like the Electron
// references (art-ref.mjs): a small git repo as the thread's workspace.

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artSeedRepo writes art-ref.mjs's workspace: two commits, one modified,
// one staged and one untracked file.
func artSeedRepo(t *testing.T) string {
	t.Helper()
	// Not t.TempDir: the sandbox server may still be writing a turn's
	// snapshot here when the test ends, and TempDir's cleanup fails the
	// test on a non-empty directory. Retry briefly, then leave it.
	ws, err := os.MkdirTemp("", "alma-e2e-ws-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 10 && os.RemoveAll(ws) != nil; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	})
	w := func(p, s string) {
		full := filepath.Join(ws, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("README.md", "# Demo project\n\nA small **demo** workspace for the artifacts dock.\n\n- one\n- two\n\n```ts\nconst x = 1;\n```\n")
	w("src/main.ts", "import { greet } from './util';\n\n// Entry point.\nexport function main(name: string): number {\n    const msg = greet(name);\n    console.log(msg);\n    return msg.length;\n}\n\nmain('world');\n")
	w("src/util.ts", "export const greet = (n: string) => `Hello, ${n}!`;\n")
	w("package.json", "{\n  \"name\": \"demo\",\n  \"version\": \"1.0.0\",\n  \"scripts\": {\n    \"build\": \"tsc\"\n  }\n}\n")
	w("docs/notes.txt", "Plain text notes.\nSecond line.\n")
	img := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 5), uint8(y * 5), 200, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	_ = os.WriteFile(filepath.Join(ws, "logo.png"), buf.Bytes(), 0o644)
	sh := func(cmd string) {
		c := exec.Command("sh", "-c", cmd)
		c.Dir = ws
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Demo", "GIT_AUTHOR_EMAIL=demo@example.com",
			"GIT_COMMITTER_NAME=Demo", "GIT_COMMITTER_EMAIL=demo@example.com",
			"GIT_AUTHOR_DATE=2026-10-01T10:00:00Z", "GIT_COMMITTER_DATE=2026-10-01T10:00:00Z")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", cmd, err, out)
		}
	}
	sh(`git init -q -b main && git add -A && git commit -q -m "Initial commit"`)
	w("src/util.ts", "export const greet = (n: string) => `Hello, ${n}!`;\nexport const bye = (n: string) => `Bye, ${n}.`;\n")
	sh(`git add -A && git commit -q -m "Add bye helper"`)
	w("src/main.ts", "import { greet, bye } from './util';\n\n// Entry point.\nexport function main(name: string): number {\n    const msg = greet(name);\n    console.log(msg, bye(name));\n    return msg.length;\n}\n\nmain('world');\n")
	w("docs/notes.txt", "Plain text notes.\nSecond line, edited.\nThird line.\n")
	sh(`git add docs/notes.txt`)
	w("new-file.txt", "untracked\n")
	return ws
}

func artPostJSON(t *testing.T, base, path string, body, out any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(base+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("POST %s: %d", path, resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

// artE2E is a connected app showing the seeded thread.
type artE2E struct {
	a    *App
	tt   *ui.Tester
	p    *pump
	ws   string
	id   string
	base string
}

// artE2ESetup seeds the server once per base URL (the provider and settings
// are idempotent; each call gets its own workspace and thread) and opens the
// thread in a fresh app.
func artE2ESetup(t *testing.T, dark bool) *artE2E {
	t.Helper()
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	llm := fakeLLM(t)
	prov, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	// The second run finds the provider there: point it at this run's LLM.
	if resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(prov)); err != nil {
		t.Fatal(err)
	} else if resp.Body.Close(); resp.StatusCode >= 300 {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/fake", bytes.NewReader(prov))
		req.Header.Set("Content-Type", "application/json")
		if resp, err := http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		} else {
			resp.Body.Close()
		}
	}
	c := api.NewClient(base)
	ctx := context.Background()
	if err := c.UpdateSettings(ctx, map[string]any{
		"chat":       map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
		"toolModel":  map[string]any{"model": "fake:fake-1"},
	}); err != nil {
		t.Fatal(err)
	}
	ws := artSeedRepo(t)
	var row struct{ ID string }
	artPostJSON(t, base, "/api/workspaces", map[string]any{"path": ws, "name": "demo"}, &row)
	var th struct{ ID string }
	artPostJSON(t, base, "/api/threads", map[string]any{"title": "Dock demo", "model": "fake:fake-1", "workspaceId": row.ID}, &th)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	tt.SetDark(dark)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	a.openThread(th.ID)
	e := &artE2E{a: a, tt: tt, p: p, ws: ws, id: th.ID, base: base}
	e.settle(t, "thread open", func() bool {
		ts := a.states[th.ID]
		return a.current == th.ID && ts != nil && ts.data != nil
	})
	tt.Move(600, 500)
	e.idle(1500 * time.Millisecond)
	return e
}

// settle pumps posted work until cond, then lets animations finish.
func (e *artE2E) settle(t *testing.T, what string, cond func() bool) {
	t.Helper()
	e.p.until(t, what, 20*time.Second, e.tt, cond)
	e.idle(800 * time.Millisecond)
}

// idle runs posted work and advances the clock by d in 16ms steps.
func (e *artE2E) idle(d time.Duration) {
	for el := time.Duration(0); el < d; el += 16 * time.Millisecond {
		e.drain()
		e.tt.Advance(16 * time.Millisecond)
	}
	e.drain()
}

func (e *artE2E) drain() {
	for {
		select {
		case fn := <-e.p.ch:
			fn()
		default:
			return
		}
	}
}

// wait pumps real time (network) until cond, without moving the clock
// past d of frame time.
func (e *artE2E) wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case fn := <-e.p.ch:
			fn()
		case <-time.After(8 * time.Millisecond):
			e.tt.Frame()
		}
	}
	e.tt.Frame()
}

func artScheme(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// artRailButtonAt is the center of the dock tools' i-th button: in a
// conversation's title strip (tb_strip.go), as last laid out; else on the
// floating rail (herdr).
func artRailButtonAt(i int) (float32, float32) {
	if i < len(tbStripRects)-1 { // the last is "…"
		r := tbStripRects[i]
		return r.X + r.W/2, r.Y + r.H/2
	}
	// Rail: right 12, top 45.5, border 1, padding 4.875/3.25; buttons 22.75
	// with a 1.625 gap.
	x := float32(1280 - 12 - 1 - 3.25 - 22.75/2)
	y := float32(45.5+1+4.875+22.75/2) + float32(i)*(22.75+1.625)
	return x, y
}

func TestE2EArtifactsShell(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "art-" + artScheme(dark) + "-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("a1-rail"))

			x, y := artRailButtonAt(0)
			tt.Move(x, y)
			e.idle(800 * time.Millisecond) // past the tip delay and its 150ms entrance
			shot(t, tt, name("a1b-rail-hover"))

			tt.ClickAt(x, y)
			tt.Frame() // t=0 is the frame the transition starts in, as in the reference
			if !s.open {
				t.Fatal("rail click did not open the dock")
			}
			prev := time.Duration(0)
			for _, ms := range []int{50, 100, 150, 200, 250} {
				d := time.Duration(ms) * time.Millisecond
				tt.Advance(d - prev)
				tt.Frame() // the tester refreshes at 60Hz: draw exactly at d
				prev = d
				shot(t, tt, name("a2-open-"+itoa(ms)))
			}
			tt.Move(300, 500)
			e.idle(1500 * time.Millisecond)
			shot(t, tt, name("a3-files"))

			// Resize by the left-edge handle: 60 DIPs wider (80% of the max, 650
			// here, would snap to it), saved to
			// settings.ui.artifactPanelWidth; a double click resets to 420.
			hx := float32(1280-420) + 1.5
			tt.Move(hx, 400)
			tt.Press(hx, 400)
			for i := 1; i <= 6; i++ {
				tt.Move(hx-float32(i*10), 400)
				e.idle(16 * time.Millisecond)
			}
			tt.Release(hx-60, 400)
			e.idle(400 * time.Millisecond)
			if s.width < 479 || s.width > 481 || s.renderedW < 479 {
				t.Fatalf("resize: width %v rendered %v, want 480", s.width, s.renderedW)
			}
			e.wait(t, "width saved", func() bool {
				var w float32
				if set, err := api.NewClient(e.base).Settings(context.Background()); err == nil {
					var u struct {
						ArtifactPanelWidth float32 `json:"artifactPanelWidth"`
					}
					_ = json.Unmarshal(set["ui"], &u)
					w = u.ArtifactPanelWidth
				}
				return w > 479 && w < 481
			})
			shot(t, tt, name("a3r-resized"))
			tt.ClickAt(hx-60, 400)
			tt.ClickAt(hx-60, 400)
			e.idle(500 * time.Millisecond)
			if s.width != artDefaultWidth {
				t.Fatalf("double click: width %v, want %v", s.width, artDefaultWidth)
			}

			a.artSetOpen(false)
			tt.Frame() // a click would have asked for it
			prev = 0
			for _, ms := range []int{50, 150, 250} {
				d := time.Duration(ms) * time.Millisecond
				tt.Advance(d - prev)
				tt.Frame() // the tester refreshes at 60Hz: draw exactly at d
				prev = d
				shot(t, tt, name("a11-close-"+itoa(ms)))
			}
			e.idle(1500 * time.Millisecond)
			if s.open || s.contentVisible {
				t.Fatalf("dock still open: open=%v content=%v", s.open, s.contentVisible)
			}
			shot(t, tt, name("a12-closed"))
		})
	}
}
