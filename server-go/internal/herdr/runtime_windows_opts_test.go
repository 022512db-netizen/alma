package herdr

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// On Windows the runtime's CoreSource looks under a terminal's shell for its
// agent; elsewhere it doesn't (Discord: Dawson).
func TestCoreSourceOptionsWindows(t *testing.T) {
	if !coreSourceOptions("/h", "/d", "windows").Windows {
		t.Fatal("windows: Windows false")
	}
	if coreSourceOptions("/h", "/d", "darwin").Windows || coreSourceOptions("/h", "/d", "linux").Windows {
		t.Fatal("not windows: Windows true")
	}
}

// With Windows set, an agy under a terminal's PowerShell is the terminal's
// agent; without it the terminal reads as a plain shell.
func TestWindowsShellTerminalFindsAgyUnderIt(t *testing.T) {
	procs := ParseWindowsProcesses("100\t1\t0\tC:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe\n" +
		"200\t100\t0\t\"C:\\Users\\me\\AppData\\Local\\Programs\\agy\\agy.exe\"\n")
	term, err := jsonx.Parse([]byte(`{"address":"hc:t1","pid":100,"foreground":{"pid":100,"argv":["powershell.exe"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	to := objOf(term)
	if !IsShellTerminal(to) {
		t.Fatal("powershell terminal not taken for a shell")
	}
	for _, windows := range []bool{true, false} {
		c := &CoreClaude{Deps: CoreClaudeDeps{Windows: windows}}
		c.SetProcesses(procs)
		got := c.AgentOf(to)
		want := ""
		if windows {
			want = "agy"
		}
		if got != want {
			t.Fatalf("windows=%v: agent %q, want %q", windows, got, want)
		}
	}
}
