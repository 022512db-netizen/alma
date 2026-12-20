//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestE2EHdcTodoGlobalCollapsibleBar(t *testing.T) {
	push := make(chan []byte, 8)
	hdcE2EChatPush = push
	t.Cleanup(func() { hdcE2EChatPush = nil })

	initialTodos := []map[string]any{
		{"content": "Inspect backend, CLI, channels, team, and native clients", "status": "completed"},
		{"content": "Finalize schema, runtime contracts, and cross-platform UI plan", "status": "completed"},
		{"content": "Add SQLite schema and migrations for bots, rooms, goals, and group memberships", "status": "completed"},
		{"content": "Implement BotRegistry, multi-bot SOUL/memory isolation, and PersonalAgent multi-bot support", "status": "in_progress"},
		{"content": "Implement RoomOrchestrator, perspective projection, GoalBlackboard, and turn token auth", "status": "pending"},
		{"content": "Integrate bots into external group chats and Team channels", "status": "pending"},
		{"content": "Wire REST/WS routes, CLI commands, and bundled bots skill", "status": "pending"},
		{"content": "Build Desktop Native UI for Bots, Rooms, Goal Board, and Group Bot assignment", "status": "pending"},
		{"content": "Build iOS Native UI for Bots, Rooms, Goal Board, and Group Bot assignment", "status": "pending"},
		{"content": "Build Android Native UI for Bots, Rooms, Goal Board, and Group Bot assignment", "status": "pending"},
		{"content": "Write and run unit tests for backend, CLI, Desktop Go, iOS, and Android", "status": "pending"},
		{"content": "Build server and native artifacts and verify end-to-end flows", "status": "pending"},
		{"content": "Commit, push to main, release all platforms, and verify published artifacts", "status": "pending"},
	}

	hdcE2EChatPage = func(r *http.Request) any {
		if r.URL.Query().Get("pane") != "p1" || r.URL.Query().Get("before") != "" {
			return nil
		}
		return map[string]any{
			"page": map[string]any{
				"start": 100,
				"end":   200,
				"items": []map[string]any{
					{"id": "u1", "kind": "user", "text": "Keep the ledger merge-only"},
					{"id": "a1", "kind": "assistant", "text": "Working through the bot registry and isolation layer now."},
				},
			},
			"queued":   []any{},
			"todos":    initialTodos,
			"settings": map[string]any{"model": "claude-opus-4-6", "cwd": "/work/alma", "gitBranch": "main"},
			"home":     "/Users/me",
		}
	}
	t.Cleanup(func() { hdcE2EChatPage = nil })

	e := hdcE2ESetup(t, true)
	tt := e.tt
	waitAnim := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				st := e.a.hdcSt().store.State()
				ps := e.a.hdcSt().panes["local:p1"]
				t.Fatalf("timed out waiting for %s; todos=%d dismissed=%q open=%v texts=%v", what, len(st.Todos), ps.todoDismissedSig, ps.todoOpen, tt.Texts())
			}
			e.drain()
			// The store's change is posted work: drain runs it, and the
			// window builds again as a.update has it do in the app, not
			// on a working agent's clock rebuilding the window each second
			// (it ticks as it paints now, mg_roll.go mgClock).
			tt.Invalidate()
			tt.Advance(16 * time.Millisecond)
			time.Sleep(4 * time.Millisecond)
		}
		e.idle(400 * time.Millisecond)
	}

	// 1. Collapsed by default: active task summary + 3/13 counter pill visible; list rows hidden.
	e.until(t, "todo bar collapsed", func() bool {
		return tt.HasText("3/13") && tt.HasText("Implement BotRegistry, multi-bot SOUL/memory isolation, and PersonalAgent multi-bot support")
	})
	if tt.HasText("Wire REST/WS routes, CLI commands, and bundled bots skill") {
		t.Fatal("expected checklist rows to be collapsed initially")
	}
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-todo-collapsed-dark")

	// 2. Click summary bar to expand scrollable checklist.
	r := e.find(t, "3/13")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(700 * time.Millisecond)
	e.until(t, "todo bar expanded", func() bool {
		return tt.HasText("Tasks") &&
			tt.HasText("Inspect backend, CLI, channels, team, and native clients") &&
			tt.HasText("Implement RoomOrchestrator, perspective projection, GoalBlackboard, and turn token auth")
	})
	tt.Move(640, 5)
	e.idle(400 * time.Millisecond)
	shot(t, tt, "hdc-todo-expanded-dark")

	// 3. Click toggle again to collapse (advance spring clock so hdcReveal settles).
	r = e.find(t, "3/13")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(900 * time.Millisecond)
	if tt.HasText("Inspect backend, CLI, channels, team, and native clients") {
		t.Fatal("expected checklist rows to collapse after toggling")
	}

	// 4. Dismiss via Hide task list button, then verify live WS todos update brings it back.
	hideBtn := e.find(t, "Hide task list")
	tt.ClickAt(hideBtn.X+hideBtn.W/2, hideBtn.Y+hideBtn.H/2)
	e.idle(900 * time.Millisecond)
	if tt.HasText("3/13") {
		t.Fatal("expected todo bar to dismiss after clicking Hide task list")
	}

	nextTodos := make([]map[string]any, len(initialTodos))
	for i, td := range initialTodos {
		cp := map[string]any{"content": td["content"], "status": td["status"]}
		if i == 3 {
			cp["status"] = "completed"
		} else if i == 4 {
			cp["status"] = "in_progress"
		}
		nextTodos[i] = cp
	}
	payload, _ := json.Marshal(map[string]any{"type": "todos", "todos": nextTodos})
	push <- payload
	waitAnim("todo bar reappeared on WS update", func() bool {
		return tt.HasText("4/13") && tt.HasText("Implement RoomOrchestrator, perspective projection, GoalBlackboard, and turn token auth")
	})

	// Expand, then push all-completed update -> auto-collapses with All tasks completed.
	r = e.find(t, "4/13")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	waitAnim("todo bar expanded before completion", func() bool {
		return tt.HasText("Inspect backend, CLI, channels, team, and native clients")
	})

	allDone := make([]map[string]any, len(initialTodos))
	for i, td := range initialTodos {
		allDone[i] = map[string]any{"content": td["content"], "status": "completed"}
	}
	donePayload, _ := json.Marshal(map[string]any{"type": "todos", "todos": allDone})
	push <- donePayload
	waitAnim("todo bar received all completed", func() bool {
		return tt.HasText("13/13") && tt.HasText("All tasks completed")
	})
	e.idle(900 * time.Millisecond)
	if tt.HasText("Inspect backend, CLI, channels, team, and native clients") {
		t.Fatal("expected checklist rows to auto-collapse on all completed")
	}
	tt.Move(640, 5)
	e.idle(400 * time.Millisecond)
	shot(t, tt, "hdc-todo-alldone-dark")
}
