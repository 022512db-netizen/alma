package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type seenLines struct{ lines []string }

func newSeen() *seenLines { return &seenLines{} }

func onSeen(s *seenLines, line []byte, at int64) {
	s.lines = append(s.lines, fmt.Sprintf("%s@%d", line, at))
}

func seenNow(t *testing.T, c *lineScans[*seenLines], file string) []string {
	t.Helper()
	var out []string
	if !c.scan(file, func(s *seenLines) { out = slices.Clone(s.lines) }) {
		return nil
	}
	return out
}

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestScanLinesGrowing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	c := newLineScans(newSeen, onSeen)
	os.WriteFile(file, []byte("ab\ncdé\npart"), 0o600)
	if got := seenNow(t, c, file); !slices.Equal(got, []string{"ab@0", "cdé@3"}) {
		t.Fatal(got)
	}
	appendTo(t, file, "ial\n\nz\n")
	// é is two bytes.
	if got := seenNow(t, c, file); !slices.Equal(got[2:], []string{"partial@8", "z@17"}) {
		t.Fatal(got)
	}
	if c.scan(filepath.Join(t.TempDir(), "none"), nil) {
		t.Fatal("a missing file was read")
	}
}

func TestScanLinesInBackground(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	c := newLineScans(newSeen, onSeen)
	long := strings.Repeat("x", lineChunk+100)
	lines := []string{"first", long}
	for i := range readAtOnce/1000 + 1 {
		lines = append(lines, fmt.Sprintf("%-999s", fmt.Sprint(i)))
	}
	lines = append(lines, "last")
	body := strings.Join(lines, "\n") + "\n"
	os.WriteFile(file, []byte(body), 0o600)
	if c.scan(file, nil) {
		t.Fatal("read on the caller's turn")
	}
	c.settled(file)
	got := seenNow(t, c, file)
	if len(got) != len(lines) {
		t.Fatal(len(got), len(lines))
	}
	at := int64(0)
	for i, l := range lines {
		if got[i] != fmt.Sprintf("%s@%d", l, at) {
			t.Fatalf("line %d: %.40q", i, got[i])
		}
		at += int64(len(l)) + 1
	}
	// A scan read whole is given while more is read in the background.
	appendTo(t, file, strings.Repeat("y", readAtOnce+10)+"\nend\n")
	if got := seenNow(t, c, file); len(got) != len(lines) {
		t.Fatal(len(got))
	}
	c.settled(file)
	if got := seenNow(t, c, file); len(got) != len(lines)+2 || got[len(got)-1] != fmt.Sprintf("end@%d", at+readAtOnce+11) {
		t.Fatal(len(got))
	}
}

func TestScanLinesStartAtAndRewrite(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	c := newLineScans(newSeen, onSeen)
	c.startAt = func(*os.File, int64) int64 { return 2 }
	os.WriteFile(file, []byte("old line\nnew\n"), 0o600)
	if got := seenNow(t, c, file); !slices.Equal(got, []string{"new@9"}) {
		t.Fatal(got)
	}
	c.startAt = nil
	os.WriteFile(file, []byte("a\n"), 0o600)
	if got := seenNow(t, c, file); !slices.Equal(got, []string{"a@0"}) {
		t.Fatal(got)
	}
	c.trim(0)
	if len(c.m) != 0 || len(c.order) != 0 {
		t.Fatal(c.order)
	}
}

// trim lets go of the file used longest ago: a chat read every round
// keeps its scan while files read once come and go.
func TestLineScansTrimLeastRecentlyUsed(t *testing.T) {
	dir := t.TempDir()
	c := newLineScans(newSeen, onSeen)
	file := func(n string) string {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err != nil {
			os.WriteFile(p, []byte(n+"\n"), 0o600)
		}
		return p
	}
	hot := file("hot")
	for i := range 10 {
		c.scan(hot, nil)
		c.trim(3)
		c.scan(file(fmt.Sprint("cold", i)), nil)
		c.trim(3)
	}
	if c.m[hot] == nil || len(c.m) != 3 {
		t.Fatal(c.order)
	}
	if want := []string{file("cold8"), hot, file("cold9")}; !slices.Equal(c.order, want) {
		t.Fatal(c.order)
	}
}

func noticeLine(uuid, id string) string {
	return `{"type":"user","uuid":"` + uuid + `","message":{"role":"user","content":"<task-notification>\n<task-id>` + id + `</task-id>\n<summary>done</summary>\n<result>ok</result>\n</task-notification>"}}`
}

func launchLines(use, name, input, launched string) []string {
	return []string{
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"` + use + `","name":"` + name + `","input":` + input + `}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + use + `","content":"` + launched + `"}]}}`,
	}
}

func noticeTool(t *testing.T, file, uuid string) *Tool {
	t.Helper()
	page, err := (&Transcript{Path: file}).ReadBefore(-1, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.ID == uuid {
			return it.Tool
		}
	}
	t.Fatalf("no %s", uuid)
	return nil
}

func writeLines(t *testing.T, lines ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// Claude Code names a background Agent's job only as `agentId: …` in its
// launch result, and a Bash moved to the background on its timeout as
// `(ID: …)`: neither notice carries a tool-use-id.
func TestBackgroundJobNamedOtherwise(t *testing.T) {
	for _, c := range []struct{ id, name, input, launched string }{
		{"a25d145a046cd5bba", "Agent", `{"description":"Port it","prompt":"Do the port"}`, `Async agent launched successfully.\nagentId: a25d145a046cd5bba (internal ID)`},
		{"bekaavpwu", "Bash", `{"command":"make test"}`, `Command did not complete within its 120s timeout and was moved to the background (ID: bekaavpwu). Output is being written to: x`},
	} {
		file := writeLines(t, append(launchLines("tu5", c.name, c.input, c.launched), noticeLine("u2", c.id))...)
		tool := noticeTool(t, file, "u2")
		if tool.Name() != c.name || tool.Input().String() != c.input {
			t.Fatal(c.id, tool.Name(), tool.Input())
		}
	}
}

func TestBackgroundJobLooksBackFromItsNotice(t *testing.T) {
	// A launch written after the notice never started the job it names.
	file := writeLines(t, append([]string{noticeLine("n1", "b7")}, launchLines("tu1", "Bash", `{"command":"later"}`, "Command running in background with ID: b7.")...)...)
	tool := noticeTool(t, file, "n1")
	if tool.vals["result"] != "ok" || tool.Input() != nil {
		t.Fatal(tool.vals)
	}
}

func TestBackgroundJobInALongSession(t *testing.T) {
	lines := launchLines("tu9", "Bash", `{"command":"make all"}`, "Command running in background with ID: b9.")
	for i := range 2400 {
		lines = append(lines, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+fmt.Sprintf("%-4000s", fmt.Sprint(i))+`"}]}}`)
	}
	file := writeLines(t, append(lines, noticeLine("n9", "b9"))...)
	// Never blocking on the index: the notice shows without its call...
	first := noticeTool(t, file, "n9")
	if first.vals["result"] != "ok" || first.Input() != nil {
		t.Fatal(first.vals)
	}
	// ...and with it once the session has been read.
	JobIndexSettled(file)
	if in := noticeTool(t, file, "n9").Input(); in.String() != `{"command":"make all"}` {
		t.Fatal(in)
	}
}

func TestScanLinesInBackgroundPanicDoesNotDeadlock(t *testing.T) {
	prevLenient := Lenient()
	SetLenient(false)
	t.Cleanup(func() { SetLenient(prevLenient) })

	for _, tc := range []struct {
		name string
		blow func()
	}{
		{"unsure", unsure},
		{"runtime", func() { panic("boom") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "big.jsonl")
			other := filepath.Join(dir, "other.jsonl")
			pad := strings.Repeat("x", readAtOnce+10)
			if err := os.WriteFile(file, []byte("before\nbad\n"+pad+"\nafter\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other, []byte("ok\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c := newLineScans(newSeen, func(s *seenLines, line []byte, at int64) {
				if string(line) == "bad" {
					tc.blow()
				}
				if len(line) < 16 {
					onSeen(s, line, at)
				}
			})
			if c.scan(file, nil) {
				t.Fatal("expected background scan")
			}
			settled := make(chan struct{})
			go func() {
				c.settled(file)
				close(settled)
			}()
			select {
			case <-settled:
			case <-time.After(5 * time.Second):
				t.Fatal("background scan deadlocked after panic")
			}
			got := seenNow(t, c, file)
			wantAfter := fmt.Sprintf("after@%d", len("before\nbad\n")+len(pad)+1)
			if !slices.Equal(got, []string{"before@0", wantAfter}) {
				t.Fatalf("got %v, want [before@0 %s]", got, wantAfter)
			}
			if gotOther := seenNow(t, c, other); !slices.Equal(gotOther, []string{"ok@0"}) {
				t.Fatalf("other file got %v", gotOther)
			}
		})
	}
}

func TestScanLinesPerFileIsolation(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.jsonl")
	fileB := filepath.Join(dir, "b.jsonl")
	if err := os.WriteFile(fileA, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	enteredA := make(chan struct{})
	releaseA := make(chan struct{})
	c := newLineScans(newSeen, func(s *seenLines, line []byte, at int64) {
		if string(line) == "a" {
			close(enteredA)
			<-releaseA
		}
		onSeen(s, line, at)
	})
	doneA := make(chan struct{})
	go func() {
		c.scan(fileA, nil)
		close(doneA)
	}()
	<-enteredA
	doneB := make(chan []string, 1)
	go func() {
		doneB <- seenNow(t, c, fileB)
	}()
	select {
	case got := <-doneB:
		if !slices.Equal(got, []string{"b@0"}) {
			close(releaseA)
			t.Fatalf("fileB got %v", got)
		}
	case <-time.After(5 * time.Second):
		close(releaseA)
		t.Fatal("scanning fileB blocked on fileA")
	}
	close(releaseA)
	<-doneA
}

func TestBackgroundCallInflightClearedOnPanic(t *testing.T) {
	prevLenient := Lenient()
	SetLenient(false)
	t.Cleanup(func() { SetLenient(prevLenient) })

	file := writeLines(t,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu_lone","name":"Bash","input":{"command":"echo \ud800"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_lone","content":"Command running in background with ID: jl1"}]}}`,
	)
	tr := &Transcript{Path: file}
	panicked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		tr.backgroundCall("jl1", "tu_lone", -1)
	}()
	if !panicked {
		t.Fatal("expected strict lone-surrogate lookup to panic")
	}
	SetLenient(true)
	done := make(chan *bgCall, 1)
	go func() {
		done <- tr.backgroundCall("jl1", "tu_lone", -1)
	}()
	select {
	case got := <-done:
		if got == nil || got.name != "Bash" {
			t.Fatalf("retry after panic returned %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("subsequent backgroundCall deadlocked on stale inflight entry")
	}
}

// TestJobIndexNodeSource pins the TypeScript this file ports.
func TestJobIndexNodeSource(t *testing.T) {
	for file, want := range map[string][]string{
		"line-scan.ts": {
			"export const CHUNK = 4 * 1024 * 1024;",
			"export const READ_AT_ONCE = 8 * 1024 * 1024;",
			"if (scan?.reading) return scan.ready ? scan : null;",
			"if (!scan || size < scan.offset) {",
			"if (size - scan.offset > READ_AT_ONCE) {",
			"if (line.length) onLine(scan.state, line, at);",
		},
		"transcript.ts": {
			"const index = scanLines(jobIndexes, this.path, freshJobIndex, indexJobLine);",
			"if (jobIndexes.size > 32) jobIndexes.delete(jobIndexes.keys().next().value as string);",
			"if ((at < 0 || e.at < at) && (!knownUse || e.use === knownUse)) job = e;",
			"const from = job ? job.at : at >= 0 && at <= size ? at : size;",
			"if (backgroundCalls.size > 5000) backgroundCalls.delete(backgroundCalls.keys().next().value as string);",
			"const JOB_LOOKBACK = 16 << 20;",
			"const JOB_NAMED = ['with ID: ', '(ID: ', '(task ', 'agentId: '].map(n => Buffer.from(n));",
			"const JOB_RESULT_MAX = 1 << 20;",
			"return end > i && end - i <= 256 ? line.toString('latin1', i, end) : '';",
			"const job = this.backgroundJob(raw, lineOffset);",
		},
	} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "herdr", file))
		if err != nil {
			t.Skip("no Node source here:", err)
		}
		for _, line := range want {
			if !strings.Contains(string(raw), line) {
				t.Errorf("%s no longer has %q", file, line)
			}
		}
	}
}
