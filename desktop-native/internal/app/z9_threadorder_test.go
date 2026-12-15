package app

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Project chats default to recent activity (active/updated chats jump to the
// top even if a stale projectThreadOrder exists); switching to manual order
// applies and saves dragged order without discarding it across mode toggles
// (Discord: zyd147_79408, 不想睡觉).
func TestZ9ProjectThreadOrder(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
	})
	ux39Scope, ux39Loaded = "", true // no project or space kept to
	ux72Active, ux72Loaded = "", true
	a := New()
	a.settingsTree = map[string]any{"ui": map[string]any{}}
	now := time.Now().UTC().Truncate(time.Second)
	at := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).UTC().Format(time.RFC3339) }
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj", CreatedAt: at(100)}, {ID: "q", Name: "Quux", CreatedAt: at(100)}}
	p, q := "p", "q"
	a.threads = []api.Thread{
		{ID: "a", WorkspaceID: &p, UpdatedAt: at(1)},
		{ID: "b", WorkspaceID: &p, UpdatedAt: at(2)},
		{ID: "c", WorkspaceID: &p, UpdatedAt: at(3)},
		{ID: "x", WorkspaceID: &q, UpdatedAt: at(1)},
		{ID: "y", WorkspaceID: &q, UpdatedAt: at(2)},
		{ID: "u1", UpdatedAt: at(2)},
		{ID: "u2", UpdatedAt: at(1)},
	}
	a.threadsReady = true
	rows := func() map[string][]string {
		a.sbProjBuild()
		out := map[string][]string{}
		for gi := range a.sb.proj.groups {
			g := &a.sb.proj.groups[gi]
			for _, ti := range g.threads {
				out[g.id] = append(out[g.id], a.sbThread(ti).ID)
			}
		}
		return out
	}
	if got := a.z9SortMode(); got != z9SortRecent {
		t.Fatalf("default sort mode = %q, want %q", got, z9SortRecent)
	}
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("default recent order: %v, want newest first", got)
	}

	// Switch to manual mode and drag c over a: c takes a's place, live
	a.z9SetSortMode(z9SortManual)
	st := a.z9()
	st.dragged, st.group = "c", "p"
	st.initial = []string{"a", "b", "c"}
	st.local = append([]string(nil), st.initial...)
	from, to := w8Index(st.local, "c"), w8Index(st.local, "a")
	next := append([]string(nil), st.local[:from]...)
	next = append(next[:to], append([]string{"c"}, next[to:]...)...)
	st.local = next
	a.sb.proj.rev++
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("while dragging in manual mode: %v", got)
	}
	a.z9Finalize()
	ui0, _ := a.settingsTree["ui"].(map[string]any)
	m, _ := ui0[z9OrderKey].(map[string]any)
	if got, _ := m["p"].([]any); !reflect.DeepEqual(got, []any{"c", "a", "b"}) {
		t.Fatalf("saved %v", ui0[z9OrderKey])
	}
	got := rows()
	if !reflect.DeepEqual(got["p"], []string{"c", "a", "b"}) || !reflect.DeepEqual(got["q"], []string{"x", "y"}) {
		t.Fatalf("after the drop: %v", got)
	}
	if !reflect.DeepEqual(got[sbUncat], []string{"u2", "u1"}) {
		t.Fatalf("Uncategorized: %v", got[sbUncat])
	}

	// In manual mode: a new chat leads; a message in b moves nothing
	a.threads = append(a.threads, api.Thread{ID: "n", WorkspaceID: &p, UpdatedAt: at(5)})
	a.threads[1].UpdatedAt = now.UTC().Format(time.RFC3339)
	a.sbTouch()
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"n", "c", "a", "b"}) {
		t.Fatalf("manual with a new chat: %v", got)
	}

	// Switching back to recent activity immediately sorts by UpdatedAt DESC,
	// ignoring projectThreadOrder without deleting it.
	a.z9SetSortMode(z9SortRecent)
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"b", "a", "c", "n"}) {
		t.Fatalf("recent mode after toggle: %v, want [b a c n]", got)
	}
	if saved, _ := m["p"].([]any); !reflect.DeepEqual(saved, []any{"c", "a", "b"}) {
		t.Fatalf("projectThreadOrder lost after switching to recent: %v", saved)
	}

	// Switching back to manual restores the saved manual order.
	a.z9SetSortMode(z9SortManual)
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"n", "c", "a", "b"}) {
		t.Fatalf("back to manual: %v", got)
	}

	// A drag that ends where it started saves nothing
	st = a.z9()
	st.dragged, st.group = "a", "q"
	st.initial, st.local = []string{"x", "y"}, []string{"x", "y"}
	a.z9Finalize()
	if _, ok := m["q"]; ok {
		t.Fatalf("an unchanged drag saved q")
	}
}

// Live conversation events (generation start/end, new/updated message even in
// a background chat, completion) immediately promote the thread to the top of
// its project; reset syncs and subagent messages do not (Discord: 不想睡觉).
func TestZ9LiveActivityMovesProjectChatToTop(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true
	a := New()
	// Even with a pre-existing projectThreadOrder from earlier dragging,
	// default mode is recent activity.
	a.settingsTree = map[string]any{"ui": map[string]any{
		z9OrderKey: map[string]any{"p": []any{"a", "b", "c"}},
	}}
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	fmtTS := func(d time.Duration) string { return base.Add(d).Format("2006-01-02T15:04:05.000Z") }
	p := "p"
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj", CreatedAt: fmtTS(-time.Hour)}}
	a.threads = []api.Thread{
		{ID: "a", WorkspaceID: &p, UpdatedAt: fmtTS(3 * time.Minute)},
		{ID: "b", WorkspaceID: &p, UpdatedAt: fmtTS(2 * time.Minute)},
		{ID: "c", WorkspaceID: &p, UpdatedAt: fmtTS(1 * time.Minute)},
	}
	a.threadsReady = true
	projOrder := func() []string {
		a.sbProjBuild()
		for gi := range a.sb.proj.groups {
			if a.sb.proj.groups[gi].id == "p" {
				var ids []string
				for _, ti := range a.sb.proj.groups[gi].threads {
					ids = append(ids, a.sbThread(ti).ID)
				}
				return ids
			}
		}
		return nil
	}
	send := func(typ string, ts string, payload any) {
		raw, _ := json.Marshal(payload)
		a.handleEvent(api.Event{Type: typ, Data: raw, Timestamp: ts})
	}

	if got := projOrder(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("initial = %v", got)
	}

	// 1. Reset sync must NOT bump c (postmortem/012).
	send("thread_generating", fmtTS(5*time.Minute), map[string]any{"id": "c", "isGenerating": true, "reason": "reset"})
	if got := projOrder(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("after reset sync = %v, want unchanged", got)
	}

	// 2. Starting generation on c moves c to the top immediately (without manual sbProjKey reset).
	send("thread_generating", fmtTS(6*time.Minute), map[string]any{"id": "c", "isGenerating": true})
	if got := projOrder(); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("after thread_generating(true) = %v, want [c a b]", got)
	}

	// 3. Subagent row in b must NOT bump b.
	send("message_added", fmtTS(7*time.Minute), map[string]any{
		"id": "m-sub", "threadId": "b", "parentToolCallId": "tc1",
		"updatedAt": fmtTS(7 * time.Minute),
		"message":   map[string]any{"id": "u-sub", "role": "assistant", "parts": []any{}},
	})
	if got := projOrder(); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("after subagent message = %v, want [c a b]", got)
	}

	// 4. Reply arriving in background thread b (not open in a.states) promotes b immediately.
	send("message_added", fmtTS(8*time.Minute), map[string]any{
		"id": "m1", "threadId": "b",
		"updatedAt": fmtTS(8 * time.Minute),
		"message":   map[string]any{"id": "u1", "role": "assistant", "parts": []any{}},
	})
	if got := projOrder(); !reflect.DeepEqual(got, []string{"b", "c", "a"}) {
		t.Fatalf("after background message_added = %v, want [b c a]", got)
	}

	// 5. generation_completed on a promotes a immediately.
	send("generation_completed", fmtTS(9*time.Minute), map[string]any{"threadId": "a"})
	if got := projOrder(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("after generation_completed = %v, want [a b c]", got)
	}
}
