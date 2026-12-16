package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcTodoSyncStateLifecycle(t *testing.T) {
	ps := &hdcPaneSt{}

	// Empty list stays hidden.
	if hdcTodoSyncState(ps, hdcTodoAnalyze(nil)) {
		t.Fatal("expected hidden for empty todos")
	}

	// First appearance defaults to collapsed.
	active := []herdr.TodoItem{
		{Content: "Step 1", Status: "completed"},
		{Content: "Step 2", Status: "in_progress", ActiveForm: "Running step 2"},
		{Content: "Step 3", Status: "pending"},
	}
	stats := hdcTodoAnalyze(active)
	if stats.done != 1 || stats.total != 3 || stats.all || stats.current == nil || stats.current.Content != "Step 2" {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if !hdcTodoSyncState(ps, stats) {
		t.Fatal("expected visible for active todos")
	}
	if ps.todoOpen {
		t.Fatal("expected default collapsed on initial appearance")
	}

	// User expands and stays expanded across updates while still in progress.
	ps.todoOpen = true
	active[2].Status = "in_progress"
	if !hdcTodoSyncState(ps, hdcTodoAnalyze(active)) || !ps.todoOpen {
		t.Fatal("expected expanded state preserved while incomplete")
	}

	// Transitioning to all completed auto-collapses, while keeping bar visible.
	allDone := []herdr.TodoItem{
		{Content: "Step 1", Status: "completed"},
		{Content: "Step 2", Status: "completed"},
		{Content: "Step 3", Status: "completed"},
	}
	doneStats := hdcTodoAnalyze(allDone)
	if !doneStats.all || doneStats.done != 3 {
		t.Fatalf("expected all completed: %+v", doneStats)
	}
	if !hdcTodoSyncState(ps, doneStats) {
		t.Fatal("expected completed list to remain visible until dismissed")
	}
	if ps.todoOpen {
		t.Fatal("expected auto-collapse when transitioning to all completed")
	}

	// Dismissing hides the current snapshot...
	ps.todoDismissedSig = doneStats.sig
	if hdcTodoSyncState(ps, doneStats) {
		t.Fatal("expected dismissed snapshot to stay hidden")
	}

	// ...until a new/updated todo list arrives with a different signature.
	next := append(allDone, herdr.TodoItem{Content: "Step 4", Status: "in_progress"})
	if !hdcTodoSyncState(ps, hdcTodoAnalyze(next)) {
		t.Fatal("expected new todo update to clear dismissal and reappear")
	}

	// Explicit clear resets state.
	if hdcTodoSyncState(ps, hdcTodoAnalyze(nil)) || ps.todoSeen || ps.todoDismissedSig != "" {
		t.Fatalf("expected full reset on empty todos, got seen=%v dismissed=%q", ps.todoSeen, ps.todoDismissedSig)
	}
}
