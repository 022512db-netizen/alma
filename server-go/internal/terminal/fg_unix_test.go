//go:build !windows

package terminal

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// sessionFg is the busy/process the sessions route lists for id.
func sessionFg(m *Manager, id string) (busy any, process any) {
	_, out := m.routeSessions(map[string]any{})
	list, _ := out.(*jsonx.Object).Val("sessions").([]any)
	for _, s := range list {
		o, _ := jsonx.AsObject(s)
		if o.Val("id") == id {
			return o.Val("busy"), o.Val("process")
		}
	}
	return nil, nil
}

func TestSessionsListForegroundProcess(t *testing.T) {
	nl := &nodeLog{}
	m := NewManager(nl.node)
	defer m.Shutdown()
	s, err := m.create(shSpec(t), "ws1", "th1", "n", false, true)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "an idle shell", 5*time.Second, func() bool {
		busy, _ := sessionFg(m, s.id)
		return busy == false
	})
	m.write(s.id, []byte("sleep 60\n"))
	waitFor(t, "sleep in the foreground", 5*time.Second, func() bool {
		busy, name := sessionFg(m, s.id)
		return busy == true && name == "sleep"
	})
	m.write(s.id, []byte{3}) // ^C
	waitFor(t, "the shell back in front", 5*time.Second, func() bool {
		busy, name := sessionFg(m, s.id)
		return busy == false && name == nil
	})
}
