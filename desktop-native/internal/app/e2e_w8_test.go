//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// w8E2E seeds two projects with a few threads and connects an App to the
// server through a proxy that records the activate calls.
type w8E2E struct {
	*sbE2E
	mu       sync.Mutex
	activate []string
}

func (w *w8E2E) activated() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.activate...)
}

func w8Setup(t *testing.T) *w8E2E {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	local := filepath.Join(t.TempDir(), "local.json")
	oldPath := cvLocalPath
	cvLocalPath = func() string { return local }
	t.Cleanup(func() { cvLocalPath = oldPath })
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()

	llm := fakeLLM(t)
	x := &sbE2E{t: t, base: base, ids: map[string]string{}}
	w := &w8E2E{sbE2E: x}
	x.req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm, "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	x.req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1", "autoGenerateTitle": false}, "onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	wsA, _ := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/w8ref/alma-app", "name": "alma-app"})["id"].(string)
	wsB, _ := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/w8ref/notes", "name": "notes"})["id"].(string)
	x.ids["wsA"], x.ids["wsB"] = wsA, wsB
	for _, s := range []string{"Benchmark runs", "Grocery list", "Fix login bug", "Reading notes", "Refactor sidebar", "Parser cleanup"} {
		ws := wsA
		if s == "Grocery list" || s == "Reading notes" {
			ws = wsB
		}
		id, _ := x.req("POST", "/api/threads", map[string]any{"title": s, "model": "fake:fake-1", "workspaceId": ws})["id"].(string)
		x.ids[s] = id
		time.Sleep(30 * time.Millisecond)
	}
	x.req("PUT", "/api/settings", map[string]any{"ui": map[string]any{"sidebarMode": "simple"}})

	// The proxy the App talks through (websockets included).
	u, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(u)
	rp.FlushInterval = -1
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/activate") {
			w.mu.Lock()
			w.activate = append(w.activate, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/threads/"), "/activate"))
			w.mu.Unlock()
		}
		rp.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)

	x.p = &pump{ch: make(chan func(), 4096)}
	x.a = New()
	x.a.post = x.p.post
	x.tt = ui.NewTester(x.a.View, 1280, 820)
	x.tt.SetScale(2)
	x.a.Connect(srv.URL)
	t.Cleanup(x.a.Close)
	x.p.until(t, "connect + threads", 20*time.Second, x.tt, func() bool {
		return x.a.connected && x.a.threadsReady && x.a.settingsTree != nil
	})
	x.tt.SetFocused(true)
	x.wait(1500 * time.Millisecond)
	return w
}

// drag presses at from, moves to to in steps, lets the cues settle,
// shoots name (when given) and releases.
func (x *sbE2E) w8Drag(fx, fy, tx, ty float32, name string) {
	x.tt.Move(fx, fy)
	x.tt.Frame()
	x.tt.Press(fx, fy)
	x.step(16 * time.Millisecond)
	const n = 12
	for i := 1; i <= n; i++ {
		k := float32(i) / n
		x.tt.Move(fx+(tx-fx)*k, fy+(ty-fy)*k)
		x.step(16 * time.Millisecond)
	}
	x.wait(300 * time.Millisecond)
	if name != "" {
		x.shot(name)
	}
	x.tt.Release(tx, ty)
	x.tt.Frame()
	x.wait(400 * time.Millisecond)
}

func (x *sbE2E) w8Open(id string) {
	x.a.navigate(id)
	x.sbmoUntil("thread "+id, func() bool { ts := x.a.states[id]; return ts != nil && ts.data != nil })
	x.tt.Move(700, 300)
	x.wait(600 * time.Millisecond)
}

func (x *sbE2E) w8FormCenter() (float32, float32) {
	r := x.a.w8().formR
	if r.W == 0 {
		x.t.Fatalf("no composer form bounds")
	}
	return r.X + r.W/2, r.Y + r.H/2
}

// TestE2EW8Drag drags sidebar rows and a reference chip: to a pane's edge
// (a split), to the composer and the new-chat page (an @ mention), and
// checks the activate calls of the routed thread and its split partner.
func TestE2EW8Drag(t *testing.T) {
	w := w8Setup(t)
	x := w.sbE2E
	a := x.a
	cur, groc, fix := x.ids["Parser cleanup"], x.ids["Grocery list"], x.ids["Fix login bug"]
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		a.cvSplitSet(nil)
		x.w8Open(cur)
		a.draft[cur] = ""

		// A row onto the composer: an @ mention.
		gx, gy := x.at("Grocery list")
		cx, cy := x.w8FormCenter()
		x.w8Drag(gx, gy, cx, cy, scheme+"-w8-row-composer")
		if !strings.Contains(a.draft[cur], groc) && !strings.Contains(a.draft[cur], "Grocery list") {
			t.Errorf("%s: composer draft after the drop = %q", scheme, a.draft[cur])
		}
		x.shot(scheme + "-w8-row-composer-dropped")
		t.Logf("%s draft: %q", scheme, a.draft[cur])
		a.draft[cur] = ""

		// A row onto the pane's right edge: a split.
		fx, fy := x.at("Fix login bug")
		x.w8Drag(fx, fy, 1230, 320, scheme+"-w8-row-split")
		x.wait(800 * time.Millisecond)
		tr := cvSplitTreeOf(a.cvs.trees, cur)
		if tr == nil || !strings.Contains(strings.Join(cvSplitLeaves(cvSplitNode{br: tr}, nil), ","), fix) {
			t.Errorf("%s: no split with the dropped row: %v", scheme, a.cvs.trees)
		}
		x.shot(scheme + "-w8-row-split-dropped")
		if scheme == "light" {
			x.wait(500 * time.Millisecond)
			acts := w.activated()
			has := func(id string) bool {
				for _, s := range acts {
					if s == id {
						return true
					}
				}
				return false
			}
			if !has(cur) || !has(fix) {
				t.Errorf("activate calls %v miss %s or %s", acts, cur, fix)
			}
			t.Logf("activate: %v", acts)
		}
		a.cvSplitSet(nil)
		x.wait(400 * time.Millisecond)

		// A reference chip in a user message, dragged to the pane's edge.
		if scheme == "light" {
			a.send("Compare with @[Grocery list](alma://thread/" + groc + ") please")
			x.sbmoUntil("the reply", func() bool {
				ts := a.states[cur]
				return !a.generating[cur] && ts != nil && ts.data != nil && len(ts.data.Messages) >= 2
			})
			x.wait(800 * time.Millisecond)
			x.shot(scheme + "-w8-chip-sent")
			t.Logf("sent: msgs=%d rects=%d", len(a.states[cur].data.Messages), len(a.srcS().rects))
		}
		var chip ui.Rect
		for k, r := range a.srcS().rects {
			if strings.HasPrefix(k, "u:") && r.W > 0 && r.X > 300 {
				chip = r
			}
		}
		if chip.W == 0 {
			t.Errorf("%s: no reference chip found", scheme)
		} else {
			x.w8Drag(chip.X+chip.W/2, chip.Y+chip.H/2, 1230, 320, scheme+"-w8-chip-split")
			x.wait(800 * time.Millisecond)
			tr := cvSplitTreeOf(a.cvs.trees, cur)
			if tr == nil || !strings.Contains(strings.Join(cvSplitLeaves(cvSplitNode{br: tr}, nil), ","), groc) {
				t.Errorf("%s: the chip drop opened no split: %v", scheme, a.cvs.trees)
			}
			a.cvSplitSet(nil)
			x.wait(400 * time.Millisecond)
			// ... and to the composer.
			for k, r := range a.srcS().rects {
				if strings.HasPrefix(k, "u:") && r.W > 0 && r.X > 300 {
					chip = r
				}
			}
			cx, cy = x.w8FormCenter()
			a.draft[cur] = ""
			x.w8Drag(chip.X+chip.W/2, chip.Y+chip.H/2, cx, cy, scheme+"-w8-chip-composer")
			if !strings.Contains(a.draft[cur], groc) && !strings.Contains(a.draft[cur], "Grocery list") {
				t.Errorf("%s: chip drop draft = %q", scheme, a.draft[cur])
			}
			a.draft[cur] = ""
		}

		// A row onto the new-chat page: an @ mention in its composer.
		a.navigate("")
		x.tt.Move(700, 300)
		x.wait(600 * time.Millisecond)
		a.draft[""] = ""
		rx, ry := x.at("Reading notes")
		x.w8Drag(rx, ry, 800, 260, scheme+"-w8-row-home")
		if !strings.Contains(a.draft[""], x.ids["Reading notes"]) && !strings.Contains(a.draft[""], "Reading notes") {
			t.Errorf("%s: home draft after the drop = %q", scheme, a.draft[""])
		}
		x.shot(scheme + "-w8-row-home-dropped")
		a.draft[""] = ""
	}
}

// TestE2EW8Project drags in the Project sidebar: a project's "+" onto a
// chat (a new conversation beside it), a header over another (the order,
// persisted), and a folder dropped on the list (a new project).
func TestE2EW8Project(t *testing.T) {
	w := w8Setup(t)
	x := w.sbE2E
	a := x.a
	cur := x.ids["Parser cleanup"]
	header := func(name string) (float32, float32) {
		for _, r := range x.tt.FindAll(name) {
			if r.X < 270 && r.H < 40 {
				return r.X + r.W/2, r.Y + r.H/2
			}
		}
		t.Fatalf("no header %q", name)
		return 0, 0
	}
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		x.setMode("project", nil)
		a.cvSplitSet(nil)
		x.w8Open(cur)

		// "+" onto the pane's right edge.
		hx, hy := header("notes")
		x.tt.Move(hx, hy)
		x.wait(300 * time.Millisecond)
		plus := i18nNewChatDragHint()
		var pr ui.Rect
		for _, r := range x.tt.FindAll(plus) {
			if r.X < 270 && r.Y > hy-20 && r.Y < hy+20 {
				pr = r
			}
		}
		if pr.W == 0 {
			t.Fatalf("%s: no + on the notes header", scheme)
		}
		before := len(a.threads)
		x.w8Drag(pr.X+pr.W/2, pr.Y+pr.H/2, 1230, 320, scheme+"-w8-plus-split")
		x.sbmoUntil("the new chat", func() bool { return len(a.threads) > before && cvSplitTreeOf(a.cvs.trees, cur) != nil })
		if tr := cvSplitTreeOf(a.cvs.trees, cur); tr == nil {
			t.Errorf("%s: the + drop opened no split", scheme)
		} else {
			t.Logf("%s + split leaves: %v", scheme, cvSplitLeaves(cvSplitNode{br: tr}, nil))
		}
		x.wait(600 * time.Millisecond)
		x.shot(scheme + "-w8-plus-split-dropped")
		a.cvSplitSet(nil)
		x.wait(400 * time.Millisecond)

		// Reorder: "notes" over the header above it.
		order0 := append([]string(nil), a.w8ProjCurrent()...)
		nx, ny := header("notes")
		ax, ay := header("alma-app")
		ty := ay
		if ay > ny {
			ty = ay + 4
		} else {
			ty = ay - 2
		}
		// Held over the header it swapped with, the order stays put: the
		// swap moved that header, still under the pointer for a frame, and
		// the two traded places every frame (Discord: Been).
		x.tt.Move(nx, ny)
		x.tt.Frame()
		x.tt.Press(nx, ny)
		x.step(16 * time.Millisecond)
		for i := 1; i <= 12; i++ {
			k := float32(i) / 12
			x.tt.Move(nx+(ax-nx)*k, ny+(ty-ny)*k)
			x.step(16 * time.Millisecond)
		}
		held := strings.Join(a.w8ProjOrder(), "|")
		flips := 0
		for i := 0; i < 20; i++ {
			x.step(16 * time.Millisecond)
			if o := strings.Join(a.w8ProjOrder(), "|"); o != held {
				flips++
				held = o
			}
		}
		if flips > 0 {
			t.Errorf("%s: the held order changed %d times in 20 frames", scheme, flips)
		}
		x.shot(scheme + "-w8-proj-reorder")
		x.tt.Release(ax, ty)
		x.tt.Frame()
		x.wait(400 * time.Millisecond)
		var got []any
		x.sbmoUntil("the saved order", func() bool {
			u, _ := x.req("GET", "/api/settings", nil)["ui"].(map[string]any)
			got, _ = u["projectSidebarOrder"].([]any)
			return len(got) > 0
		})
		t.Logf("%s order %v -> %v", scheme, order0, got)
		if len(got) == 0 {
			t.Errorf("%s: ui.projectSidebarOrder not saved", scheme)
		}
		x.wait(500 * time.Millisecond)
		x.shot(scheme + "-w8-proj-reordered")

		// A folder onto the project list.
		dir := filepath.Join(t.TempDir(), "dropped-"+scheme)
		_ = os.MkdirAll(dir, 0o755)
		lx, ly := header("alma-app")
		x.tt.DropFiles(lx, ly+60, dir)
		x.sbmoUntil("the new project", func() bool {
			for _, ws := range a.sb.workspaces {
				if ws.Path == dir {
					return true
				}
			}
			return false
		})
		found := false
		for _, ws := range a.sb.workspaces {
			found = found || ws.Path == dir
		}
		if !found {
			t.Errorf("%s: the dropped folder is no project", scheme)
		}
		x.wait(600 * time.Millisecond)
		x.shot(scheme + "-w8-proj-folder-added")
	}
}

// TestE2EW8Shell checks the unread marks (focus rule, quiet completions,
// persistence), the title's delete dust and the prompt app's not-found.
func TestE2EW8Shell(t *testing.T) {
	w := w8Setup(t)
	x := w.sbE2E
	a := x.a
	cur, other := x.ids["Parser cleanup"], x.ids["Benchmark runs"]
	x.w8Open(cur)
	done := func(id string, quiet bool) {
		b, _ := json.Marshal(map[string]any{"threadId": id, "quiet": quiet})
		a.handleEvent(api.Event{Type: "generation_completed", Data: b})
		x.tt.Frame()
	}
	done(cur, false)
	if a.unread[cur] {
		t.Errorf("a reply finished in front of the user is marked unread")
	}
	done(other, true)
	if a.unread[other] {
		t.Errorf("a quiet completion is marked unread")
	}
	done(other, false)
	if !a.unread[other] {
		t.Errorf("a background reply is not marked unread")
	}
	x.tt.SetFocused(false)
	x.wait(100 * time.Millisecond)
	done(cur, false)
	if !a.unread[cur] {
		t.Errorf("the open thread's reply while unfocused is not marked unread")
	}
	x.wait(100 * time.Millisecond)
	raw, _ := cvLocalGet(w8UnreadKey)
	if !strings.Contains(raw, cur) || !strings.Contains(raw, other) {
		t.Errorf("unread not persisted: %q", raw)
	}
	x.tt.Move(700, 300)
	x.wait(300 * time.Millisecond)
	x.shot("light-w8-unread")
	x.tt.SetFocused(true)
	x.wait(100 * time.Millisecond)
	if a.unread[cur] {
		t.Errorf("focus did not read the open thread")
	}
	raw, _ = cvLocalGet(w8UnreadKey)
	if strings.Contains(raw, cur) {
		t.Errorf("the read mark was not persisted: %q", raw)
	}
	b, _ := json.Marshal(map[string]any{"id": other})
	a.handleEvent(api.Event{Type: "thread_deleted", Data: b})
	if a.unread[other] {
		t.Errorf("a deleted thread stays unread")
	}

	// A new App loads the persisted marks.
	cvLocalSet(w8UnreadKey, `["`+other+`"]`)
	b2 := New()
	tt2 := ui.NewTester(func(c *ui.Context) {
		b2.w8Unread(c, b2.w8())
		ui.Box(c)
	}, 100, 100)
	tt2.Frame()
	if !b2.unread[other] {
		t.Errorf("the persisted marks were not loaded")
	}

	// The delete dust, both schemes.
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		id := x.ids["Reading notes"]
		x.tt.Move(700, 300)
		x.wait(300 * time.Millisecond)
		m1TitleGenerated(id, "Reading notes", "Notes")
		x.tt.Frame()
		prev := 0
		for _, ms := range []int{500, 700, 850, 950, 1050, 1150} {
			x.step(time.Duration(ms-prev) * time.Millisecond)
			prev = ms
			if ms >= 700 && len(w8Dust[id]) == 0 && ms < 1150 {
				t.Logf("%s: no dust at %dms", scheme, ms)
			}
			x.shot(scheme + "-w8-dust-" + itoa(ms))
		}
		x.wait(1500 * time.Millisecond)
		x.req("PUT", "/api/threads/"+id, map[string]any{"title": "Reading notes"})
		x.wait(300 * time.Millisecond)
	}

	// The prompt app runner's errors.
	a.w8PaErrNote(&api.Error{Status: 404, Message: "Prompt app not found"})
	if a.w8PaErrText() != "Prompt app not found" {
		t.Errorf("404 → %q", a.w8PaErrText())
	}
	a.w8PaErrNote(&api.Error{Status: 500, Message: "boom"})
	if a.w8PaErrText() != "Failed to load prompt app" {
		t.Errorf("500 → %q", a.w8PaErrText())
	}
}

func i18nNewChatDragHint() string {
	return i18n.T("chat.newChatDragHint", "New chat (drag onto a chat to split)")
}
