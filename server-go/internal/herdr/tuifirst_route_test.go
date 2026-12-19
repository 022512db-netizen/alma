package herdr

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Settings → General → New workspaces open in: herdr TUI (Discord: xy).
// new-workspace-route.service.test.ts holds the same cases for Node.
func TestNewWorkspaceTuiFirst(t *testing.T) {
	type up struct{ herdr, core bool }
	run := func(on up, tuiFirst bool, params ...*jsonx.Object) []string {
		var went []string
		core := &crCore{c: jsonx.NewObject(), answer: func(string) (any, error) { return nil, nil }, record: func(x ...any) {
			went = append(went, x[0].(string)+" "+x[1].(string))
		}}
		r := NewCallRouter(t.TempDir(),
			func(method string, _ any, _ time.Duration) (any, error) {
				went = append(went, "old "+method)
				return nil, nil
			},
			core,
			func() (bool, bool) { return on.herdr, on.core },
			func() *jsonx.Object { return obj("workspaces", []any{}, "panes", []any{}) },
			func() {},
		)
		r.TuiFirst = func() bool { return tuiFirst }
		for _, p := range params {
			if _, err := r.CallDirect("workspace.create", p, 10*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		return went
	}
	plain := func() *jsonx.Object { return obj("label", "x", "cwd", "/x") }
	eq := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("went %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("went %v, want %v", got, want)
			}
		}
	}
	eq(run(up{true, true}, false, plain()), "core workspace.create")
	eq(run(up{true, true}, true, plain(), obj("label", "x", "cwd", "/x", "backend", "hc")), "old workspace.create", "core workspace.create")
	eq(run(up{false, true}, true, plain()), "core workspace.create")
	eq(run(up{true, false}, false, plain()), "old workspace.create")
}

// With new workspaces in the herdr TUI, its chats stay there.
func TestSettledStaysWithTuiFirst(t *testing.T) {
	m := NewMigration(MigrationOptions{
		Online:   func() bool { return true },
		Backends: func() (bool, bool) { return true, true },
		Snapshot: func() any { t.Fatal("looked at the chats to move"); return nil },
		TuiFirst: func() bool { return true },
	})
	m.auto = true
	if n := m.Settled(); n != 0 {
		t.Fatalf("settled %d", n)
	}
}
