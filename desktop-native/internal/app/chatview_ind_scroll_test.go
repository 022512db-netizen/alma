package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// indScrollPlan is a plan of 34 tasks of 3 steps, its step cur being worked
// on (43 of 102, as in the report).
func indScrollPlan(cur int) string {
	n := 0
	var tasks []map[string]any
	for i := range 34 {
		var blocks []map[string]any
		for range 3 {
			st := "pending"
			switch {
			case n < cur:
				st = "done"
			case n == cur:
				st = "in_progress"
			}
			blocks = append(blocks, map[string]any{"ref": fmt.Sprintf("T%d#%d", i, n), "id": fmt.Sprint(n),
				"type": "implementation", "title": fmt.Sprintf("step %03d", n), "status": st})
			n++
		}
		tasks = append(tasks, map[string]any{"id": fmt.Sprintf("T%d", i), "title": fmt.Sprintf("task %02d", i), "status": "ready", "deps": []string{}, "blocks": blocks})
	}
	b, _ := json.Marshal(map[string]any{"exists": true, "ownerThreadId": "t0", "title": "Asset inventory", "tasks": tasks,
		"current":  map[string]any{"kind": "block", "id": fmt.Sprintf("T%d#%d", cur/3, cur)},
		"progress": map[string]any{"done": cur, "total": n}})
	return string(b)
}

func indScrollTodos(n, cur int) (out []api.CVIndTodo) {
	for i := range n {
		st := "pending"
		switch {
		case i < cur:
			st = "completed"
		case i == cur:
			st = "in_progress"
		}
		out = append(out, api.CVIndTodo{Content: fmt.Sprintf("todo %03d", i), Status: st})
	}
	return out
}

// TestLongPlanScrolls: a plan and a todo list of a hundred steps keep to a
// part of the window, open at the step being worked on, follow it as it
// moves on, stay put under the pointer, and scroll to their last step.
func TestLongPlanScrolls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/plan" {
			w.Write([]byte(indScrollPlan(43)))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	defer a.Close()
	posted := make(chan func(), 64)
	a.post = func(fn func()) { posted <- fn }
	a.postQuiet = a.post
	a.client = api.NewClient(srv.URL)
	a.current = "t0"
	ts := &threadState{id: "t0"}
	const winW, winH, composerH = 760, 680, 90
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.For(false)
		ui.Column(c).Fill().Background(p.Background).TextColor(p.Foreground).Children(func() {
			ui.Box(c.Key("messages")).Grow(1).MinHeight(0)
			ui.Column(c.Key("below")).Shrink(0).Padding(0, 9.75).Children(func() { a.cvIndAbove(c, p, ts) })
			ui.Box(c.Key("composer")).Height(composerH).Shrink(0).Background(p.Muted)
		})
	}, winW, winH)
	frames := func(n int) {
		for range n {
			for more := true; more; {
				select {
				case fn := <-posted:
					fn()
				default:
					more = false
				}
			}
			tt.Invalidate()
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(1)
	th := a.cvIndThread("t0")
	for end := time.Now().Add(5 * time.Second); th.plan == nil || !th.plan.Exists; frames(1) {
		if time.Now().After(end) {
			t.Fatal("no plan")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// box is the open list's bounds, by its card's header and what follows.
	seen := func(s string, top, bottom float32) bool {
		r, ok := tt.Find(s)
		return ok && r.Y >= top && r.Y+r.H <= bottom
	}
	head := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q", s)
		}
		return r
	}

	frames(60)
	wtdShot(t, tt, "plan-open")
	plan := head("Asset inventory")
	top, bottom := plan.Y+plan.H, float32(winH-composerH)
	if plan.Y < winH/3 {
		t.Fatalf("the plan takes the window: its header is at %v of %v", plan.Y, winH)
	}
	for _, s := range []string{"step 043", "step 044", "step 045"} {
		if !seen(s, top, bottom) {
			t.Fatalf("%s is not in view on opening", s)
		}
	}
	// The work moves on: the list follows.
	next := func(cur int) {
		var pl api.CVIndPlan
		if err := json.Unmarshal([]byte(indScrollPlan(cur)), &pl); err != nil {
			t.Fatal(err)
		}
		th.plan = &pl
		frames(30)
	}
	next(60)
	if !seen("step 060", top, bottom) {
		t.Fatal("the list did not follow the work")
	}
	// Scrolled by hand, it reaches the end, and stays there under the pointer.
	tt.Move(winW/2, bottom-60)
	tt.Scroll(winW/2, bottom-60, 0, 9000)
	frames(30)
	wtdShot(t, tt, "plan-end")
	if !seen("step 101", top, bottom) {
		t.Fatal("the last step can't be scrolled to")
	}
	next(61)
	if !seen("step 101", top, bottom) {
		t.Fatal("the list moved away under the pointer")
	}
	// Closed and opened again: at the step being worked on.
	tt.ClickAt(plan.X+20, plan.Y+plan.H/2)
	frames(60)
	closed, _ := tt.Find("step 061")
	tt.ClickAt(closed.X+20, closed.Y+closed.H/2)
	frames(60)
	plan = head("Asset inventory")
	if !seen("step 061", plan.Y+plan.H, bottom) {
		t.Fatal("opened again, the plan is not at its current step")
	}

	// The todo list over the same composer, with the plan still open.
	tt.Move(5, 5)
	th.rt, th.hasRT = indScrollTodos(100, 50), true
	frames(60)
	wtdShot(t, tt, "plan-and-todos")
	plan = head("Asset inventory")
	if plan.Y < 20 {
		t.Fatalf("with both lists open the plan's header is at %v", plan.Y)
	}
	if !seen("todo 050", plan.Y+plan.H, bottom) || !seen("todo 052", plan.Y+plan.H, bottom) {
		t.Fatal("the todo list is not at its current item")
	}
	tt.Move(winW/2, bottom-60)
	tt.Scroll(winW/2, bottom-60, 0, 9000)
	frames(30)
	if !seen("todo 099", plan.Y+plan.H, bottom) {
		t.Fatal("the last todo can't be scrolled to")
	}
}
