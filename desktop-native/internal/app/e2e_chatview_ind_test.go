//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// cvIndFakes are the stateful plan / goal / loop / recipe / suggestion
// fakes the scratchpad's cvind/ref.mjs serves Electron (page.route), here
// served by a reverse proxy in front of the sandbox server.
type cvIndFakes struct {
	mu   sync.Mutex
	plan map[string]any
	goal map[string]any
	loop map[string]any
	recs []any
	sugg map[string]any
}

func cvIndNewFakes() *cvIndFakes {
	at := func(s int) string {
		return time.Date(2026, 10, 30, 10, 0, s, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
	}
	var f cvIndFakes
	_ = json.Unmarshal([]byte(`{
		"exists": true, "workspacePath": "/tmp", "ownerThreadId": "cvi-a", "title": "Ship the release", "goal": "Release 1.2",
		"tasks": [
			{"id": "t1", "title": "Prepare the build", "status": "done", "deps": [], "blocks": [
				{"ref": "t1.b1", "id": "b1", "type": "implementation", "title": "Bump the version", "status": "done", "runs": 1, "cycles": 0},
				{"ref": "t1.r1", "id": "r1", "type": "review", "title": "Review the changelog", "status": "done", "runs": 3, "cycles": 3, "maxReviewCycles": 3, "outcome": "max_cycles"}]},
			{"id": "t2", "title": "Publish", "status": "in_progress", "deps": ["t1"], "blocks": [
				{"ref": "t2.b1", "id": "b1", "type": "implementation", "title": "Upload the artifacts", "status": "in_progress", "runs": 1, "cycles": 0},
				{"ref": "t2.r1", "id": "r1", "type": "review", "title": "Verify the feed", "status": "ready", "runs": 0, "cycles": 1, "maxReviewCycles": 3}]},
			{"id": "t3", "title": "Announce", "status": "pending", "deps": ["t2"], "blocks": [
				{"ref": "t3.b1", "id": "b1", "type": "implementation", "title": "Post to Discord", "status": "blocked", "runs": 0, "cycles": 0, "blockedReason": "no token"},
				{"ref": "t3.b2", "id": "b2", "type": "implementation", "title": "Write the notes", "status": "pending", "runs": 0, "cycles": 0}]}],
		"current": {"kind": "block", "id": "t2.b1"},
		"openFeedback": {"id": "f1", "sourceRef": "t1.r1", "content": "Changelog misses the fix", "status": "open"},
		"progress": {"done": 2, "total": 6}}`), &f.plan)
	f.goal = map[string]any{"condition": "All tests pass on CI", "setAt": 1, "turnsEvaluated": 2, "lastReason": "Two tests still fail"}
	f.loop = map[string]any{"prompt": "Check the deploy status", "intervalMs": 300000, "startedAt": 1, "iterations": 3}
	_ = json.Unmarshal([]byte(`[{"id": "weekly", "title": "Weekly report", "description": "", "slots": [
		{"key": "a", "label": "Sales data", "filled": true}, {"key": "b", "label": "Team notes", "filled": true},
		{"key": "c", "label": "Last summary", "filled": true}], "extractPrompt": "Extract a weekly report from the materials above."}]`), &f.recs)
	_ = json.Unmarshal([]byte(`{"id": "sg1", "kind": "create", "workspaceId": null, "threadIds": ["cvi-a", "cvi-b"],
		"reason": "Both conversations are about shipping the release.", "status": "open", "createdAt": "`+at(0)+`",
		"draft": {"name": "Release pipeline", "brief": "Getting version 1.2 built, published and announced.",
			"focus": "Installers build; notes are next.", "threads": [
				{"id": "cvi-a", "title": "Release work", "topic": "Building and publishing"},
				{"id": "cvi-b", "title": "Wrap-up", "topic": "Closing the checklist"}],
			"conclusions": ["Ship to the beta channel first"], "location": "/tmp/release-pipeline", "revisions": []}}`), &f.sugg)
	return &f
}

var (
	cvIndGoalRe = regexp.MustCompile(`^/api/threads/([^/]+)/goal$`)
	cvIndLoopRe = regexp.MustCompile(`^/api/threads/([^/]+)/loop$`)
	cvIndSugRe  = regexp.MustCompile(`^/api/project-suggestions/([^/]+)/dismiss$`)
)

// serve answers the faked routes, reporting whether it did.
func (f *cvIndFakes) serve(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	js := func(v any) bool {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
		return true
	}
	body := map[string]any{}
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
	}
	p, m := r.URL.Path, r.Method
	switch {
	case p == "/api/tool-model" && m == "GET":
		return js(map[string]any{"model": "fake:fake-1", "isAutoDetected": false})
	case p == "/api/plan" && m == "GET":
		if r.URL.Query().Get("threadId") == "cvi-a" {
			return js(f.plan)
		}
		return js(map[string]any{"exists": false, "workspacePath": "/tmp", "tasks": []any{}, "current": nil, "openFeedback": nil,
			"progress": map[string]any{"done": 0, "total": 0}})
	case cvIndGoalRe.MatchString(p):
		on := cvIndGoalRe.FindStringSubmatch(p)[1] == "cvi-b"
		switch m {
		case "GET":
			if !on || f.goal == nil {
				return js(map[string]any{"goal": nil, "active": false})
			}
			return js(map[string]any{"goal": f.goal, "active": true})
		case "PUT":
			if f.goal != nil {
				if e, _ := body["edit"].(bool); e {
					f.goal["condition"] = body["condition"]
				} else if v, ok := body["paused"].(bool); ok {
					if v {
						f.goal["pausedAt"] = 2
					} else {
						delete(f.goal, "pausedAt")
					}
				}
			}
			return js(map[string]any{"goal": f.goal})
		case "DELETE":
			f.goal = nil
			return js(map[string]any{"cleared": "x"})
		}
	case cvIndLoopRe.MatchString(p):
		on := cvIndLoopRe.FindStringSubmatch(p)[1] == "cvi-b"
		switch m {
		case "GET":
			if !on || f.loop == nil {
				return js(map[string]any{"loop": nil, "active": false})
			}
			return js(map[string]any{"loop": f.loop, "active": true})
		case "DELETE":
			f.loop = nil
			return js(map[string]any{"stopped": "x"})
		}
	case p == "/api/refs/recipes":
		open := []any{}
		if r.URL.Query().Get("threadId") == "cvi-b" {
			open = f.recs
		}
		return js(map[string]any{"threadId": r.URL.Query().Get("threadId"), "open": open, "all": []any{}})
	case p == "/api/refs/recipes/state":
		next := []any{}
		for _, x := range f.recs {
			if x.(map[string]any)["id"] != body["recipeId"] {
				next = append(next, x)
			}
		}
		f.recs = next
		return js(map[string]any{"ok": true})
	case p == "/api/project-suggestions":
		if f.sugg == nil {
			return js(map[string]any{"suggestions": []any{}})
		}
		return js(map[string]any{"suggestions": []any{f.sugg}})
	case cvIndSugRe.MatchString(p):
		s := f.sugg
		f.sugg = nil
		return js(s)
	}
	return false
}

// TestE2EChatviewInd shoots the todo list, the plan, the goal and loop
// rows, the recipe and project-suggestion banners and the suggestion
// dialog as cvind/ref.mjs shoots Electron.
func TestE2EChatviewInd(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	cvIndPulseStill, cvCrewSpinStill = true, true
	llm := fakeLLM(t)
	req := func(method, path string, body any) {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	type todo = map[string]any
	todosA := []todo{
		{"content": "Read the release checklist", "activeForm": "Reading the release checklist", "status": "completed"},
		{"content": "Bump the version", "activeForm": "Bumping the version", "status": "completed"},
		{"content": "Build the installers", "activeForm": "Building the installers", "status": "in_progress"},
		{"content": "Publish the release notes", "activeForm": "Publishing the release notes", "status": "pending"},
	}
	var todosB []todo
	for _, x := range todosA {
		todosB = append(todosB, todo{"content": x["content"], "activeForm": x["activeForm"], "status": "completed"})
	}
	part := func(todos []todo) map[string]any {
		var outs []todo
		for _, x := range todos {
			outs = append(outs, todo{"content": x["content"], "activeForm": x["activeForm"], "status": x["status"], "updatedAt": at(5)})
		}
		return map[string]any{"type": "tool-TodoWrite", "toolCallId": "call-todo-4", "state": "output-available",
			"input": map[string]any{"todos": todos}, "output": map[string]any{"todos": outs, "count": len(todos), "savedAt": at(5)}}
	}
	thread := func(id, title string, todos []todo) map[string]any {
		return map[string]any{"id": id, "title": title, "model": "fake:fake-1", "metadata": map[string]any{"activePath": []any{id + "-1", id + "-2"}},
			"createdAt": at(0), "updatedAt": at(20), "messages": []any{
				map[string]any{"id": id + "-1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "Ship the release"}},
					"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at(10)},
				map[string]any{"id": id + "-2", "role": "assistant", "parts": []any{map[string]any{"type": "step-start"}, part(todos),
					map[string]any{"type": "text", "text": "On it.", "state": "done"}},
					"_parentId": id + "-1", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": at(20)},
			}}
	}
	req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{
		thread("cvi-a", "Release work", todosA), thread("cvi-b", "Wrap-up", todosB)}}})

	var fmu sync.Mutex
	fakes := cvIndNewFakes()
	target, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmu.Lock()
		f := fakes
		fmu.Unlock()
		if f.serve(w, r) {
			return
		}
		rp.ServeHTTP(w, r)
	}))
	defer srv.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(srv.URL)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	// settle runs d of the Tester's clock (8ms a step), taking the
	// network's replies as they come: animations land where Electron's do
	// however slow a frame is here.
	settle := func(d time.Duration) {
		for ; d > 0; d -= 8 * time.Millisecond {
			for drained := false; !drained; {
				select {
				case fn := <-p.ch:
					fn()
				default:
					drained = true
				}
			}
			tt.Advance(8 * time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
		tt.Frame()
	}
	step := func(d time.Duration) {
		for ; d > 0; d -= 4 * time.Millisecond {
			tt.Advance(min(d, 4*time.Millisecond))
			tt.Frame()
		}
	}
	rest := func() { tt.Move(10, 400); settle(500 * time.Millisecond) }
	enter := func(id string, ready func() bool) {
		a.navigate(id)
		settle(500 * time.Millisecond)
		if ts := a.states[id]; ts != nil && ts.data == nil {
			a.fetchThread(id)
		}
		p.until(t, "enter "+id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return a.current == id && ts != nil && ts.data != nil && ready()
		})
		settle(1500 * time.Millisecond)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	// frames: act, then shoot at each time (ms after the act).
	frames := func(name string, act func(), times ...int) {
		act()
		t0 := 0
		for _, ms := range times {
			step(time.Duration(ms-t0) * time.Millisecond)
			t0 = ms
			shot(t, tt, name+"-"+itoa(ms))
		}
		settle(600 * time.Millisecond)
	}
	headAt := func(s string) (float32, float32) {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q", s)
		}
		return r.X + 40, r.Y + r.H/2
	}
	progress := "2 out of 4 tasks completed"

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		fmu.Lock()
		fakes = cvIndNewFakes()
		fmu.Unlock()
		delete(cvIndStates, a)
		a.draft["cvi-b"] = ""
		a.sidebarShown = true
		name := func(s string) string { return scheme + "-" + s }

		enter("cvi-a", func() bool {
			pl := a.cvIndThread("cvi-a").plan
			return pl != nil && pl.Exists && a.cvIndThread("cvi-a").sugg != nil
		})
		rest()
		shot(t, tt, name("ind-1-a"))
		x, y := headAt(progress)
		tt.Move(x, y)
		settle(400 * time.Millisecond)
		shot(t, tt, name("ind-1b-todo-hover"))
		frames(name("ind-1c-todo-out"), func() { tt.ClickAt(x, y) }, 50, 100, 150)
		rest()
		shot(t, tt, name("ind-2-todo-collapsed"))
		// "Ship the release" is also the user message: click the plan's count.
		click("(2/6)")
		rest()
		shot(t, tt, name("ind-2b-both-collapsed"))
		x, y = headAt("Building the installers")
		frames(name("ind-2c-todo-in"), func() { tt.ClickAt(x, y) }, 50, 100, 150)
		rest()

		enter("cvi-b", func() bool {
			th := a.cvIndThread("cvi-b")
			return th.goal != nil && th.loop != nil && len(th.recipes) > 0 && th.sugg != nil
		})
		rest()
		shot(t, tt, name("ind-3-b"))
		x, y = headAt("Extract")
		tt.Move(x-40, y)
		settle(400 * time.Millisecond)
		shot(t, tt, name("ind-3b-extract-hover"))
		rest()
		click("暂停")
		settle(800 * time.Millisecond)
		rest()
		shot(t, tt, name("ind-4-paused"))
		click("编辑")
		settle(400 * time.Millisecond)
		rest()
		shot(t, tt, name("ind-5-edit"))
		tt.Key(0, ui.KeyEscape)
		settle(300 * time.Millisecond)
		frames(name("ind-6a-dialog-in"), func() { click("See the draft") }, 100, 200)
		tt.Move(10, 10)
		settle(300 * time.Millisecond)
		shot(t, tt, name("ind-6-dialog"))
		tt.Key(0, ui.KeyEscape)
		settle(600 * time.Millisecond)
		click("Extract")
		settle(800 * time.Millisecond)
		rest()
		shot(t, tt, name("ind-7-extracted"))
		if a.draft["cvi-b"] != "Extract a weekly report from the materials above." {
			t.Fatalf("extract did not prefill the composer: %q", a.draft["cvi-b"])
		}
		click("Not now")
		settle(100 * time.Millisecond)
		click("停止")
		settle(800 * time.Millisecond)
		rest()
		shot(t, tt, name("ind-8-dismissed"))
		if th := a.cvIndThread("cvi-b"); th.sugg != nil || th.loop != nil {
			t.Fatalf("dismiss/stop left sugg=%v loop=%v", th.sugg != nil, th.loop != nil)
		}
	}

	// Realtime: a todo_update overrides the parts' list; a plan_update for
	// another owner is ignored.
	a.cvIndOnEvent(cvIndEv(t, "todo_update", map[string]any{"threadId": "cvi-b", "todos": []any{map[string]any{"content": "Live", "status": "pending"}}}))
	if th := a.cvIndThread("cvi-b"); !th.hasRT || len(th.rt) != 1 {
		t.Fatal("todo_update not applied")
	}
	a.cvIndOnEvent(cvIndEv(t, "plan_update", map[string]any{"threadId": "cvi-b", "snapshot": map[string]any{"exists": true, "ownerThreadId": "other"}}))
	if th := a.cvIndThread("cvi-b"); th.plan != nil && th.plan.Exists {
		t.Fatal("plan_update for another owner applied")
	}
}

func cvIndEv(t *testing.T, typ string, data any) api.Event {
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return api.Event{Type: typ, Data: b}
}
