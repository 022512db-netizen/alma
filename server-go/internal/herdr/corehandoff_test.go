package herdr

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type handoffHC struct {
	*restHC
	gui, current, stuck bool
}

func (h *handoffHC) Call(method string, params any, timeout time.Duration) (any, error) {
	switch method {
	case "hello":
		return obj("login_session", obj("gui", h.gui)), nil
	case "server.status":
		old := obj("pid", 101.0, "current", h.current)
		active := obj("pid", 102.0, "current", true)
		return obj("holders", []any{old, active}, "holder", active), nil
	}
	return h.restHC.Call(method, params, timeout)
}

func (h *handoffHC) Type(address, data string, cols, rows int, timeout time.Duration) error {
	h.typed = append(h.typed, data)
	if !h.stuck {
		h.terms[address] = keptShell(43)
	}
	return nil
}

func keptShell(pid float64) *jsonx.Object {
	t := restTerm("t1", "/bin/zsh", "-l")
	t.Set("pid", pid)
	t.Set("keep", true)
	objOf(t.Val("foreground")).Set("pid", pid)
	return t
}

func TestKeptShellHandoff(t *testing.T) {
	for _, tc := range []string{"ssh", "current", "upgrade", "headless", "nested", "remote", "unkept", "busy", "resting", "changed", "stuck", "wrong holder"} {
		t.Run(tc, func(t *testing.T) {
			pane, term := "t1", keptShell(42)
			h := &handoffHC{restHC: &restHC{terms: map[string]*jsonx.Object{"t1": term}, screen: map[string]string{"t1": "mac % "}}, gui: true}
			switch tc {
			case "current":
				h.current = true
			case "headless":
				h.gui = false
			case "nested":
				term.Set("pid", 20.0)
			case "remote":
				pane = "other/t1"
			case "unkept":
				term.Set("keep", false)
			case "busy":
				objOf(term.Val("foreground")).Set("name", "claude")
			case "resting":
				objOf(term.Val("foreground")).Set("argv", []any{"/bin/sh", "/x/alma-rest.sh", "zsh"})
			case "changed":
				h.terms[pane] = keptShell(99)
			case "stuck":
				h.stuck = true
			}
			parent := func(pid int) (int, bool) {
				if pid == 42 {
					return 101, tc != "upgrade"
				}
				if tc == "wrong holder" {
					return 103, false
				}
				return 102, false
			}
			now := 1000.0
			src := NewCoreSource(h, CoreSourceOptions{Home: t.TempDir(), Now: func() float64 { return now }, Sleep: func(ms int) { now += float64(ms) }})
			got, err := src.handoffShell(pane, term, parent)
			switch tc {
			case "ssh":
				if err != nil || fgPid(got) != 43 || len(h.typed) != 1 || !strings.Contains(h.typed[0], `"$$" = 42`) || !strings.Contains(h.typed[0], "jobs -p") {
					t.Fatalf("handoff: %v %v %q", got, err, h.typed)
				}
			case "stuck", "wrong holder", "changed":
				if err == nil || got != nil || (tc == "changed" && len(h.typed) != 0) {
					t.Fatalf("unsafe launch: %v %v %q", got, err, h.typed)
				}
			default:
				if got != term || err != nil || len(h.typed) != 0 {
					t.Fatalf("unwanted handoff: %v %v %q", got, err, h.typed)
				}
			}
		})
	}
}
