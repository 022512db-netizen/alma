//go:build !windows

package terminal

import (
	"os/exec"
	"runtime"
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
	// bash: a file whose process reports its own name (macOS's /bin/sh
	// runs as "bash", which Node lists busy at the prompt; see below).
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	spec := shSpec(t)
	spec.File = bash
	s, err := m.create(spec, "ws1", "th1", "n", false, true)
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

// Node compares names, not process groups: macOS's /bin/sh runs as bash,
// so an idle /bin/sh session is listed busy with process "bash"; a remote
// session (no shell name) lists neither key.
func TestSessionsListForegroundByName(t *testing.T) {
	nl := &nodeLog{}
	m := NewManager(nl.node)
	defer m.Shutdown()
	sh, err := m.create(shSpec(t), "ws1", "th1", "n", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		waitFor(t, "/bin/sh listed as bash", 5*time.Second, func() bool {
			busy, name := sessionFg(m, sh.id)
			return busy == true && name == "bash"
		})
	} else {
		waitFor(t, "/bin/sh idle", 5*time.Second, func() bool {
			busy, name := sessionFg(m, sh.id)
			return busy == false && name == nil
		})
	}
	rem, err := m.create(shSpec(t), "ws1", "th1", "r", true, true)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if busy, name := sessionFg(m, rem.id); busy != nil || name != nil {
		t.Fatalf("remote session lists busy=%v process=%v, want neither", busy, name)
	}
}
