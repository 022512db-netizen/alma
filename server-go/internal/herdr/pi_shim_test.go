package herdr

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// hans (Discord): on Windows the chat of a pi pane stayed empty with "Alma
// can't tell which pi session this pane is". A pi started through a shim
// (`pi.exe` of bun, scoop or volta) runs in a process below the one named pi,
// and it reports its session under its own pid.
func TestPiSessionOfAPiStartedThroughAShim(t *testing.T) {
	const start = 1_000_000_000_000.0
	home := t.TempDir()
	report := func(pid int, id, terminal string, at float64) {
		t.Helper()
		dir := herdrtranscript.PiSessionsDir(home)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"v":1,"pid":%d,"sessionId":%q,"terminalId":%q,"at":%.0f}`, pid, id, terminal, at)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pid)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report(102, "real", "t2", start+5_000)
	report(202, "elsewhere", "t9", start+5_000)
	report(302, "recycled", "t4", start-900_000)
	report(402, "left", "t5", start+5_000)
	report(403, "current", "t5", start+9_000)

	const list = "100\t1\t1000000000000\tpwsh.exe\n" +
		"101\t100\t1000000000000\tC:\\Users\\h\\scoop\\shims\\pi.exe\n" +
		"102\t101\t1000000000000\t\"C:\\node.exe\" C:\\pi\\dist\\cli.js\n" +
		"200\t1\t1000000000000\tpwsh.exe\n" +
		"201\t200\t1000000000000\tC:\\Users\\h\\scoop\\shims\\pi.exe\n" +
		"202\t201\t1000000000000\t\"C:\\node.exe\" C:\\pi\\dist\\cli.js\n" +
		"301\t1\t1000000000000\tpi.exe\n" +
		"302\t301\t1000000000000\tnode.exe\n" +
		"400\t1\t1000000000000\tpwsh.exe\n" +
		"402\t400\t1000000000000\tnode.exe\n" +
		"403\t400\t1000000000000\tnode.exe\n"
	asked := 0
	cc := NewCoreClaude(CoreClaudeDeps{Home: home, Windows: true, AskProcesses: func() { asked++ },
		Now: func() float64 { return start + 60_000 }})
	s := NewCoreSessions(CoreSessionsDeps{Home: home, Windows: true, Claude: cc,
		PidAlive: func(float64) bool { return true }, Now: func() float64 { return start + 60_000 }})
	term := func(raw string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return objOf(v)
	}

	// Nothing is known of the processes yet: they are asked for.
	front := `{"address":"t2","pid":100,"foreground":{"pid":101,"name":"pi.exe","argv":["pi.exe"]}}`
	if pid, _, _ := s.piPidOf(term(front), "pi"); pid != 101 || asked != 1 {
		t.Errorf("before the process list: pid %v, asked %d times", pid, asked)
	}
	cc.SetProcesses(ParseWindowsProcesses(list))

	for _, c := range []struct {
		name, term string
		pid        float64
		id         string
	}{
		{"the shell in front", `{"address":"t2","pid":100,"foreground":{"pid":100,"name":"pwsh.exe","argv":["pwsh.exe"]}}`, 102, "real"},
		{"the shim in front", front, 102, "real"},
		{"nothing said to be in front", `{"address":"t2","pid":100,"foreground":null}`, 102, "real"},
		{"another terminal's report", `{"address":"t3","pid":200,"foreground":{"pid":201,"name":"pi.exe","argv":["pi.exe"]}}`, 201, ""},
		{"a report older than the process", `{"address":"t4","pid":301,"foreground":{"pid":301,"name":"pi.exe","argv":["pi.exe"]}}`, 301, ""},
		{"the one that spoke last of two", `{"address":"t5","pid":400,"foreground":null}`, 403, "current"},
		{"labelled by the process below",
			`{"address":"t3","pid":200,"foreground":{"pid":201,"name":"pi.exe","argv":["pi.exe"]},"labels":{"alma.session":"pi:id:said","alma.session.by":"pi-ext:202"}}`, 202, "said"},
		{"labelled by a process that is gone",
			`{"address":"t3","pid":200,"foreground":{"pid":201,"name":"pi.exe","argv":["pi.exe"]},"labels":{"alma.session":"pi:id:said","alma.session.by":"pi-ext:999"}}`, 201, ""},
	} {
		tm := term(c.term)
		pid, _, _ := s.piPidOf(tm, "pi")
		if pid != c.pid {
			t.Errorf("%s: pid %v, want %v", c.name, pid, c.pid)
		}
		if id := s.piExtSession(tm, "pi", pid); id != c.id {
			t.Errorf("%s: session %q, want %q", c.name, id, c.id)
		}
	}
}
