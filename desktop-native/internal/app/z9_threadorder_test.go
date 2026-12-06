package app

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A project's chats follow the order they were dragged to, each project its
// own; a chat the order doesn't know leads; Uncategorized stays newest
// first (Discord: zyd147_79408).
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
	now := time.Now()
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
		a.sb.projKey = sbProjKey{}
		a.sb.proj.rev++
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
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("unsaved: %v, want newest first", got)
	}

	// c dragged over a: c takes a's place, live
	st := a.z9()
	st.dragged, st.group = "c", "p"
	st.initial = []string{"a", "b", "c"}
	st.local = append([]string(nil), st.initial...)
	from, to := w8Index(st.local, "c"), w8Index(st.local, "a")
	next := append([]string(nil), st.local[:from]...)
	next = append(next[:to], append([]string{"c"}, next[to:]...)...)
	st.local = next
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("while dragging: %v", got)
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

	// a new chat leads; a message in b moves nothing
	a.threads = append(a.threads, api.Thread{ID: "n", WorkspaceID: &p, UpdatedAt: at(5)})
	a.threads[1].UpdatedAt = now.UTC().Format(time.RFC3339)
	if got := rows()["p"]; !reflect.DeepEqual(got, []string{"n", "c", "a", "b"}) {
		t.Fatalf("with a new chat: %v", got)
	}

	// a drag that ends where it started saves nothing
	st = a.z9()
	st.dragged, st.group = "a", "q"
	st.initial, st.local = []string{"x", "y"}, []string{"x", "y"}
	a.z9Finalize()
	if _, ok := m["q"]; ok {
		t.Fatalf("an unchanged drag saved q")
	}
}
