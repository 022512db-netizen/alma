package herdr

import "testing"

type wslCore struct {
	crCore
	wsl map[string]bool
}

func (w *wslCore) IsWslMachine(name string) bool { return w.wsl[name] }

// Discord (Ray): a chat in WSL could not be archived ("chats on another
// computer stay open"): a WSL distro is one of hc's machines, but it is
// this computer's own. Another computer's chat still stays open.
func TestElsewhereLeavesWslHere(t *testing.T) {
	r := &CallRouter{Core: &wslCore{wsl: map[string]bool{"wsl-ubuntu": true}}}
	for id, want := range map[string]string{
		coreID("wsl-ubuntu/t4"): "",
		coreID("mini/t2"):       "mini/t2",
		coreID("t1"):            "",
		"w1:p1":                 "",
	} {
		if got := r.elsewhere(id); got != want {
			t.Errorf("elsewhere(%q) = %q, want %q", id, got, want)
		}
	}
	if got := r.remoteAddress(coreID("wsl-ubuntu/t4")); got != "wsl-ubuntu/t4" {
		t.Errorf("remoteAddress of a WSL pane = %q: the transcript is still read from the distro", got)
	}
	plain := &CallRouter{Core: &crCore{}}
	if got := plain.elsewhere(coreID("wsl-ubuntu/t4")); got != "wsl-ubuntu/t4" {
		t.Errorf("a core that knows no WSL machines: %q", got)
	}
}
