package screenlive

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G202l: the shown monitor's workspaces (Hyprland, Sway) go to the phone
// when they change, and the phone switches them in turn with its input.
func TestG202lWorkspaces(t *testing.T) {
	f := &fakeOwn{}
	r := linuxRig(t, f)
	var mu sync.Mutex
	active, fail := "1", false
	var asked []string
	open := r.hub.d.OpenOwn
	r.hub.d.OpenOwn = func(ctx context.Context) (*OwnScreen, string) {
		sc, problem := open(ctx)
		sc.Workspaces = func(_ context.Context, id *int64) ([]*jsonx.Object, error) {
			mu.Lock()
			defer mu.Unlock()
			if id != nil {
				asked = append(asked, jsonx.MarshalString(*id))
			}
			return []*jsonx.Object{
				obj("id", "1", "name", "1", "active", active == "1", "apps", []any{"kitty"}),
				obj("id", "2", "name", "2", "active", active == "2", "apps", []any{}),
			}, nil
		}
		sc.SwitchWorkspace = func(_ context.Context, id string) error {
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return errors.New("hyprctl couldn't switch to workspace " + id)
			}
			active = id
			return nil
		}
		return sc, problem
	}
	s := r.hub.Open(r.conn, Options{})
	t.Cleanup(s.Close)
	settle(t, "opened", opened(s))
	settle(t, "told", func() bool { return len(r.conn.sent("workspaces")) == 1 })
	first := `{"type":"workspaces","workspaces":[{"id":"1","name":"1","active":true,"apps":["kitty"]},{"id":"2","name":"2","active":false,"apps":[]}]}`
	if got := jsonx.MarshalString(r.conn.sent("workspaces")[0]); got != first {
		t.Fatal(got)
	}
	// The same again: nothing new to say.
	r.clock.advance(workspacePoll)
	settle(t, "polled", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.workspaceChecking })
	if n := len(r.conn.sent("workspaces")); n != 1 {
		t.Fatal(n)
	}
	mu.Lock()
	if len(asked) == 0 || asked[0] != "65537" {
		t.Fatal(asked)
	}
	mu.Unlock()

	// The phone switches: the change is told at once.
	s.Message([]byte(`{"type":"workspace","id":"2"}`))
	settle(t, "switched", func() bool { return len(r.conn.sent("workspaces")) == 2 })
	if got := r.conn.sent("workspaces")[1]; jsonx.MarshalString(got.Val("workspaces")) != `[{"id":"1","name":"1","active":false,"apps":["kitty"]},{"id":"2","name":"2","active":true,"apps":[]}]` {
		t.Fatal(got)
	}
	// Switched on the desk: the poll sees it.
	mu.Lock()
	active = "1"
	mu.Unlock()
	settle(t, "seen", func() bool {
		r.clock.advance(workspacePoll)
		return len(r.conn.sent("workspaces")) == 3
	})
	// A switch that fails says so; no id, no switch.
	mu.Lock()
	fail = true
	mu.Unlock()
	s.Message([]byte(`{"type":"workspace","id":""}`))
	s.Message([]byte(`{"type":"workspace","id":"2"}`))
	settle(t, "refused", func() bool {
		for _, e := range r.conn.sent("error") {
			if e.Val("message") == "Couldn't switch workspace: hyprctl couldn't switch to workspace 2" {
				return true
			}
		}
		return false
	})
}
