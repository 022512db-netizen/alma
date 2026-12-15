//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EChatviewCrew shoots the agent crew pill and panel (and the
// sprint-harness timeline inside it) as the scratchpad's crew/crew.mjs
// shoots Electron, then checks the live refetch and the jump.
//
// Missions have no HTTP create route (only the Task tool's
// agentCrewService writes them), so testdata/crew_seed.sql is inserted into
// the sandbox server's chat_threads.db (found from the process listening on
// the server's port), exactly as the reference script crew-ref.mjs does.
func TestE2EChatviewCrew(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	db := cvCrewTestDB(t, base)
	cvCrewSpinStill = true
	llm := fakeLLM(t)
	req := func(method, path string, body any, out any) {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		r, err := http.NewRequest(method, base+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
	}
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"}, nil)
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}}, nil)
	type th struct{ id, root string }
	mk := func(title string) th {
		var t0 struct {
			ID string `json:"id"`
		}
		req("POST", "/api/threads", map[string]any{"title": title, "model": "fake:fake-1"}, &t0)
		for i := 1; i <= 4; i++ {
			role := "assistant"
			if i%2 == 1 {
				role = "user"
			}
			text := fmt.Sprintf("Message %d: the quick brown fox jumps over the lazy dog, and then keeps running across the field until the evening light fades.", i)
			req("POST", "/api/threads/"+t0.ID+"/inject-test-message", map[string]any{"role": role, "parts": []any{map[string]any{"type": "text", "text": text}}}, nil)
		}
		var full struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
		}
		req("GET", "/api/threads/"+t0.ID, nil, &full)
		if len(full.Messages) < 2 {
			t.Fatalf("thread %s: %d messages", title, len(full.Messages))
		}
		return th{t0.ID, full.Messages[1].ID}
	}
	A, B := mk("Crew thread"), mk("Harness thread")
	runSeed := func(file string) {
		sql, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		q := strings.NewReplacer("__AROOT__", A.root, "__BROOT__", B.root, "__A__", A.id, "__B__", B.id).Replace(string(sql))
		cmd := exec.Command("sqlite3", "-cmd", ".timeout 5000", db)
		cmd.Stdin = strings.NewReader(q)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("seed %s: %v\n%s", file, err, out)
		}
	}
	runSeed("crew_seed.sql")

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	// settle runs posted I/O and advances the UI clock by at least d (and
	// at least d of wall time), so motion always completes however slow
	// frames are.
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for n := d / (8 * time.Millisecond); n > 0 || time.Now().Before(end); n-- {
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
	step := func(d time.Duration) {
		for ; d > 0; d -= 4 * time.Millisecond {
			tt.Advance(min(d, 4*time.Millisecond))
			tt.Frame()
		}
	}
	missions := func(id string) []cvCrewMV {
		if d := a.crew.cache[id]; d != nil {
			return d.missions
		}
		return nil
	}
	enter := func(id string) {
		a.navigate(id)
		settle(500 * time.Millisecond)
		// openThread's fence and its fetch's requestedAt can land in the
		// same millisecond, and the ledger then blocks that snapshot
		// (requestedAt > entryFence is strict): refetch, as a reconnect would.
		if ts := a.states[id]; ts != nil && ts.data == nil {
			a.fetchThread(id)
		}
		p.until(t, "crew "+id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return a.current == id && ts != nil && ts.data != nil && len(missions(id)) > 0
		})
		settle(1500 * time.Millisecond)
		tt.Move(10, 400)
		settle(300 * time.Millisecond)
	}
	for _, id := range []string{A.id, B.id} {
		tl, err := a.client.CVCrew(a.ctx, id)
		if err != nil || len(tl.Missions) == 0 {
			t.Fatalf("agent-crew %s: %v %+v", id, err, tl)
		}
	}
	// The pill (Electron: 1155.5, 8.1, 71.5 x 22.8).
	const pillX, pillY = 1191, 19.5

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		a.sidebarShown = true
		a.crew.missionOpen, a.crew.nodeOpen = nil, nil
		a.crew.sprintOpen, a.crew.attemptOpen = nil, nil

		enter(A.id)
		shot(t, tt, name("crew-1-pill"))
		// On the title strip's line, with the buttons beside it (Discord: Luka).
		if r, ok := tt.Find("Crew"); !ok || math.Abs(float64(r.Y+r.H/2-chromeMid)) > 1 {
			t.Fatalf("the crew pill's label is at %+v (found %v), the title line at %.2f", r, ok, chromeMid)
		}
		tt.Move(pillX, pillY)
		settle(400 * time.Millisecond)
		shot(t, tt, name("crew-1b-pill-hover"))
		tt.ClickAt(pillX, pillY)
		step(50 * time.Millisecond)
		shot(t, tt, name("crew-2a-open-50"))
		step(50 * time.Millisecond)
		shot(t, tt, name("crew-2a-open-100"))
		settle(700 * time.Millisecond)
		tt.Move(10, 400)
		settle(400 * time.Millisecond)
		shot(t, tt, name("crew-2-open"))
		if !a.crew.open {
			t.Fatal("crew panel did not open")
		}
		// Hover the first delegation tree card.
		if r, ok := tt.Find("Find out how the launch team"); ok {
			tt.Move(r.X+12, r.Y+6)
		} else {
			tt.Move(898.3, 250)
		}
		settle(400 * time.Millisecond)
		shot(t, tt, name("crew-2b-card-hover"))
		tt.Move(10, 400)
		settle(300 * time.Millisecond)
		tt.Move(1005.5, 308.1)
		tt.Scroll(1005.5, 308.1, 0, 600)
		settle(600 * time.Millisecond)
		// Electron's headless overlay scrollbar never shows; let ours fade.
		settle(1500 * time.Millisecond)
		tt.Move(10, 400)
		settle(300 * time.Millisecond)
		shot(t, tt, name("crew-2c-scrolled"))
		tt.Key(0, ui.KeyEscape)
		step(50 * time.Millisecond)
		shot(t, tt, name("crew-2d-close-50"))
		step(50 * time.Millisecond)
		shot(t, tt, name("crew-2d-close-100"))
		settle(500 * time.Millisecond)
		if a.crew.open {
			t.Fatal("Escape did not close the crew panel")
		}

		enter(B.id)
		tt.ClickAt(pillX, pillY)
		settle(1500 * time.Millisecond)
		tt.Move(10, 400)
		settle(300 * time.Millisecond)
		shot(t, tt, name("crew-3-harness"))
		if err := tt.Click("Checklist data model"); err != nil {
			t.Fatal(err)
		}
		tt.Move(10, 400)
		settle(800 * time.Millisecond)
		shot(t, tt, name("crew-3b-sprint1"))
		if err := tt.Click("Attempt 1"); err != nil {
			t.Fatal(err)
		}
		tt.Move(10, 400)
		settle(800 * time.Millisecond)
		shot(t, tt, name("crew-3c-attempt1"))
		tt.Key(0, ui.KeyEscape)
		settle(400 * time.Millisecond)
	}

	// Live update: a fourth run lands; generation_completed refetches at once.
	enter(A.id)
	runSeed("crew_seed_extra.sql")
	data, _ := json.Marshal(map[string]any{"threadId": A.id})
	a.handleEvent(api.Event{Type: "generation_completed", Data: data})
	p.until(t, "live refetch", 10*time.Second, tt, func() bool {
		m := missions(A.id)
		return len(m) > 0 && len(m[0].m.Runs) == 4
	})
	// An event for another thread is ignored.
	seq := a.crew.seq[A.id]
	other, _ := json.Marshal(map[string]any{"threadId": B.id})
	a.handleEvent(api.Event{Type: "generation_completed", Data: other})
	if a.crew.seq[A.id] != seq {
		t.Fatal("crew refetched for another thread's event")
	}

	// Jump: a click on a delegation node card scrolls the list to its message
	// and leaves the message array alone (view-only, postmortem/011).
	before := len(a.states[A.id].data.Messages)
	tt.ClickAt(pillX, pillY)
	settle(800 * time.Millisecond)
	tt.Move(10, 400)
	settle(300 * time.Millisecond)
	if r, ok := tt.Find("Find out how the launch team"); ok {
		tt.ClickAt(r.X+12, r.Y+6)
	} else {
		tt.ClickAt(898.3, 250)
	}
	p.until(t, "jump resolved", 10*time.Second, tt, func() bool { return a.crew.jump == nil })
	settle(300 * time.Millisecond)
	if !a.crew.open {
		t.Fatal("the panel closed on jump; Electron keeps it open")
	}
	if got := len(a.states[A.id].data.Messages); got != before {
		t.Fatalf("jump changed messages: %d -> %d", before, got)
	}
	tt.Key(0, ui.KeyEscape)
	settle(300 * time.Millisecond)
}

// cvCrewTestDB is the sandbox server's chat_threads.db: the file the
// process listening on base's port holds open (lsof).
func cvCrewTestDB(t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("lsof", "-nP", "-iTCP:"+u.Port(), "-sTCP:LISTEN", "-t").Output()
	if err != nil {
		t.Fatalf("lsof port %s: %v", u.Port(), err)
	}
	for _, pid := range strings.Fields(string(out)) {
		files, _ := exec.Command("lsof", "-nP", "-p", pid, "-Fn").Output()
		for _, l := range strings.Split(string(files), "\n") {
			if strings.HasPrefix(l, "n") && strings.HasSuffix(l, "/chat_threads.db") {
				return l[1:]
			}
		}
	}
	t.Fatalf("no chat_threads.db open by the server on port %s", u.Port())
	return ""
}
