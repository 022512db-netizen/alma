package herdr

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The patterns the process list was read with before it was read by hand:
// what psFields, ParseEtime and firstWords must still answer.
var (
	psLineRef = regexp.MustCompile(`^[` + jsSpace + `]*(\d+)[` + jsSpace + `]+(\d+)[` + jsSpace + `]+([^` + jsSpace + `]+)[` + jsSpace + `]+([^\n\r\x{2028}\x{2029}]*)$`)
	etimeRef  = regexp.MustCompile(`^(?:(\d+)-)?(?:(\d+):)?(\d+):(\d+)$`)
)

func TestPsFieldsAsTheRegexp(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	pieces := []string{" ", "  ", "\t", "\r", "\v", "\u00a0", "\u2028", "\u2029", "\ufeff", "\u3000", "1", "42", "18345", "x", "-", ":", "02:11", "1-02:03:04", "/bin/sh -c", "程序", "\xff", "\xe2", ""}
	for i := 0; i < 200_000; i++ {
		var b strings.Builder
		for n := rnd.Intn(12); n > 0; n-- {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		line := b.String()
		if i%2 == 0 { // mostly right: the shape itself, with odd joints
			line = pieces[rnd.Intn(10)] + "12" + pieces[rnd.Intn(10)] + "7" + pieces[rnd.Intn(10)] + "01:02" + pieces[rnd.Intn(10)] + line
		}
		m := psLineRef.FindStringSubmatch(line)
		pid, ppid, age, command, ok := psFields(line)
		if ok != (m != nil) || (ok && fmt.Sprintf("%q", []string{pid, ppid, age, command}) != fmt.Sprintf("%q", m[1:])) {
			t.Fatalf("%q: %v %q %q %q %q, the regexp %q", line, ok, pid, ppid, age, command, m)
		}
		words := append(jsSpaces.Split(jsonx.TrimJS(line), -1), "")
		if a, b := firstWords(jsonx.TrimJS(line)); a != words[0] || b != words[1] {
			t.Fatalf("%q: first words %q %q, the regexp %q", line, a, b, words)
		}
	}
}

func TestParseEtimeAsTheRegexp(t *testing.T) {
	rnd := rand.New(rand.NewSource(2))
	pieces := []string{"1", "02", "59", "120", ":", ":", "-", " ", "x"}
	for i := 0; i < 200_000; i++ {
		var b strings.Builder
		for n := rnd.Intn(9); n > 0; n-- {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		s := b.String()
		m := etimeRef.FindStringSubmatch(jsonx.TrimJS(s))
		want := 0.0
		if m != nil {
			want = (((num(m[1])*24+num(m[2]))*60+num(m[3]))*60 + num(m[4])) * 1000
		}
		if got, ok := ParseEtime(s); ok != (m != nil) || got != want {
			t.Fatalf("%q: %v %v, the regexp %v %q", s, got, ok, want, m)
		}
	}
}

func TestClaudeArgKeepsFlagsApart(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-000000000001"
	line := "claude --resume " + id + " --session-id=" + strings.Replace(id, "0a", "ff", 1)
	for range 2 { // the second time from the kept patterns
		if got := ClaudeArg(line, "--resume"); got != id {
			t.Fatalf("--resume: %q", got)
		}
		if got := ClaudeArg(line, "--session-id"); got != strings.Replace(id, "0a", "ff", 1) {
			t.Fatalf("--session-id: %q", got)
		}
		if got := ClaudeArg("claude --resumed "+id, "--resume"); got != "" {
			t.Fatalf("--resumed taken for --resume: %q", got)
		}
	}
}

// A list without command lines reads each when it is first wanted, and once.
func TestProcessesAtReadsOnce(t *testing.T) {
	asked := map[int]int{}
	procs := &Processes{command: func(pid int) string { asked[pid]++; return fmt.Sprint("program ", pid) }}
	procs.set(7, ProcessInfo{PPID: 1, Start: 5})
	procs.set(8, ProcessInfo{PPID: 7, Command: "<defunct>", read: true})
	for range 3 {
		if info, ok := procs.At(7); !ok || info.Command != "program 7" || info.PPID != 1 || info.Start != 5 {
			t.Fatalf("%+v %v", info, ok)
		}
		if info, ok := procs.At(8); !ok || info.Command != "<defunct>" {
			t.Fatalf("%+v %v", info, ok)
		}
		if _, ok := procs.At(9); ok {
			t.Fatal("a process that isn't there")
		}
	}
	if len(asked) != 1 || asked[7] != 1 {
		t.Errorf("asked %v", asked)
	}
	all := &Processes{}
	all.set(3, ProcessInfo{Command: "from ps"})
	if info, ok := all.At(3); !ok || info.Command != "from ps" {
		t.Errorf("%+v %v", info, ok)
	}
}
