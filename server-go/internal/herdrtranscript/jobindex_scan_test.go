package herdrtranscript

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// claudeLike is a made-up Claude Code session of about size bytes, shaped
// like a long-used one: tool results carrying source files (escaped, with
// Read's line numbers, and again in toolUseResult), edits, Bash runs,
// thinking with its signature, prose, and now and then a job sent to the
// background or an agent launched. Same seed, same bytes. snake: the code
// is mostly snake_case (Python, Rust), with about nine times the '_'.
func claudeLike(seed uint64, size int, snake bool) []byte {
	r := rand.New(rand.NewPCG(seed, 7))
	words := strings.Fields(`the a of to in and is it that for on with as this be by not are from or at if we an
		file line func return error value server test path read write call result tool use job index scan
		bytes string json parse map slice cache mutex lock goroutine channel context deadline http request
		response handler config session transcript agent pane herdr claude codex thread message model`)
	idents := strings.Fields(`err ctx buf line at s t r f n i j k ok id key val out res req resp cfg opts
		toolUseID parentID readAtOnce jobIndex scanLines lineChunk maxJobs filePath userType
		snake_case camelCaseName HTTPServer jsonx.Parse bytes.Index strings.Split os.Open time.Now`)
	if snake {
		idents = append(idents, strings.Fields(`tool_use_id parent_id read_at_once job_index scan_lines
			line_chunk max_jobs file_path user_type snake_case_name __init__ self.read_all`)...)
	}
	punct := []string{"(", ")", "{", "}", "[", "]", ", ", ": ", ":= ", " = ", " == ", " != ", ".", "; ", " && ", " || ", "\"", "'", "->", "<", ">", "/", "*", "+", "-", "_"}
	pick := func(a []string) string { return a[r.IntN(len(a))] }
	prose := func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			b.WriteString(pick(words))
			switch r.IntN(14) {
			case 0:
				b.WriteString(". ")
			case 1:
				b.WriteString(", ")
			case 2:
				b.WriteString(": `" + pick(idents) + "` ")
			case 3:
				b.WriteString(" (" + pick(words) + ") ")
			default:
				b.WriteByte(' ')
			}
		}
		return b.String()
	}
	code := func(lines int, numbered bool) string {
		var b strings.Builder
		for l := 1; l <= lines; l++ {
			if numbered {
				fmt.Fprintf(&b, "%6d→", l)
			}
			b.WriteString(strings.Repeat("\t", r.IntN(4)))
			for n := 2 + r.IntN(9); n > 0; n-- {
				if r.IntN(3) == 0 {
					b.WriteString(pick(punct))
				} else {
					b.WriteString(pick(idents))
				}
				if r.IntN(3) == 0 {
					b.WriteByte(' ')
				}
			}
			if r.IntN(6) == 0 {
				b.WriteString(" // " + prose(20+r.IntN(60)))
			}
			b.WriteByte('\n')
		}
		return b.String()
	}
	esc := func(s string) string {
		q := strconv.Quote(s)
		return q[1 : len(q)-1]
	}
	sig := func() string {
		raw := make([]byte, 300+r.IntN(1500))
		for i := range raw {
			raw[i] = byte(r.Uint32())
		}
		return base64.StdEncoding.EncodeToString(raw)
	}
	n := 0
	use := func() string { n++; return fmt.Sprintf("toolu_01%022d", n) }
	uuid := func() string {
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", r.Uint32(), r.IntN(1<<16), r.IntN(1<<16), r.IntN(1<<16), r.Uint64()&(1<<48-1))
	}
	head := func(typ string) string {
		return `{"parentUuid":"` + uuid() + `","isSidechain":false,"userType":"external","cwd":"/Users/someone/work/proj","sessionId":"0b6e3f9c-1d2e-4f5a-8b7c-9d0e1f2a3b4c","version":"2.0.31","gitBranch":"main","type":"` + typ + `",`
	}
	tail := func() string {
		return `,"uuid":"` + uuid() + `","timestamp":"2026-12-0` + strconv.Itoa(1+r.IntN(9)) + `T1` + strconv.Itoa(r.IntN(10)) + `:00:00.000Z"}` + "\n"
	}
	assistant := func(blocks string) string {
		return head("assistant") + `"message":{"model":"claude-opus-4-5","id":"msg_01` + strconv.Itoa(n) + `","type":"message","role":"assistant","content":[` + blocks + `],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":3,"cache_creation_input_tokens":1520,"cache_read_input_tokens":90211,"output_tokens":412,"service_tier":"standard"}},"requestId":"req_011` + strconv.Itoa(n) + `"` + tail()
	}
	result := func(id, content, extra string) string {
		return head("user") + `"message":{"role":"user","content":[{"tool_use_id":"` + id + `","type":"tool_result","content":"` + esc(content) + `"}]}` + extra + tail()
	}
	var out bytes.Buffer
	for out.Len() < size {
		switch k := r.IntN(100); {
		case k < 10: // thinking
			out.WriteString(assistant(`{"type":"thinking","thinking":"` + esc(prose(200+r.IntN(3000))) + `","signature":"` + sig() + `"}`))
		case k < 18: // prose
			out.WriteString(assistant(`{"type":"text","text":"` + esc(prose(100+r.IntN(2000))) + `"}`))
		case k < 45: // Read and its result
			id, file := use(), "/Users/someone/work/proj/internal/"+pick(idents)+".go"
			out.WriteString(assistant(`{"type":"tool_use","id":"` + id + `","name":"Read","input":{"file_path":"` + file + `"}}`))
			body := code(20+r.IntN(600), false)
			numbered := code(0, false)
			for i, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
				numbered += fmt.Sprintf("%6d→%s\n", i+1, l)
			}
			out.WriteString(result(id, numbered, `,"toolUseResult":{"type":"text","file":{"filePath":"`+file+`","content":"`+esc(body)+`","numLines":40,"startLine":1,"totalLines":40}}`))
		case k < 60: // Edit
			id := use()
			old, nw := code(3+r.IntN(40), false), code(3+r.IntN(40), false)
			out.WriteString(assistant(`{"type":"tool_use","id":"` + id + `","name":"Edit","input":{"file_path":"/Users/someone/work/proj/x.go","old_string":"` + esc(old) + `","new_string":"` + esc(nw) + `"}}`))
			out.WriteString(result(id, "The file /Users/someone/work/proj/x.go has been updated. Here's the result of running `cat -n` on a snippet:\n"+code(10, true), `,"toolUseResult":{"filePath":"/Users/someone/work/proj/x.go","oldString":"`+esc(old)+`","newString":"`+esc(nw)+`","structuredPatch":[]}`))
		case k < 88: // Bash
			id := use()
			out.WriteString(assistant(`{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"go test ./internal/` + pick(idents) + ` 2>&1 | tail -40","description":"Run the tests"}}`))
			o := code(5+r.IntN(200), false)
			out.WriteString(result(id, o, `,"toolUseResult":{"stdout":"`+esc(o)+`","stderr":"","interrupted":false,"isImage":false}`))
		case k < 91: // a job in the background, and its notice
			id, job := use(), fmt.Sprintf("b%07x", r.Uint32())
			out.WriteString(assistant(`{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"make all","run_in_background":true}}`))
			out.WriteString(result(id, "Command running in background with ID: "+job+". Output is being written to: /tmp/"+job+".output", `,"toolUseResult":{"backgroundTaskId":"`+job+`"}`))
			out.WriteString(head("user") + `"message":{"role":"user","content":"<task-notification>\n<task-id>` + job + `</task-id>\n<status>completed</status>\n<summary>done</summary>\n</task-notification>"}` + tail())
		case k < 93: // an agent launched
			id, ag := use(), fmt.Sprintf("a%016x", r.Uint64())
			out.WriteString(assistant(`{"type":"tool_use","id":"` + id + `","name":"Task","input":{"description":"Look around","prompt":"` + esc(prose(300)) + `","run_in_background":true}}`))
			out.WriteString(result(id, "Async agent launched successfully.\nagentId: "+ag+" (task "+ag[:8]+")", `,"toolUseResult":{"isAsync":true,"status":"async_launched","agentId":"`+ag+`"}`))
		case k < 96: // several calls at once
			a, b := use(), use()
			out.WriteString(assistant(`{"type":"tool_use","id":"` + a + `","name":"Grep","input":{"pattern":"tool_use"}},{"type":"tool_use","id":"` + b + `","name":"Glob","input":{"pattern":"**/*.go"}}`))
			out.WriteString(head("user") + `"message":{"role":"user","content":[{"tool_use_id":"` + a + `","type":"tool_result","content":"` + esc(code(30, false)) + `"},{"tool_use_id":"` + b + `","type":"tool_result","content":"x.go\ny.go"}]}` + tail())
		default:
			out.WriteString(`{"type":"system","subtype":"stop_hook_summary","hookCount":1,"content":"` + esc(prose(80)) + `","level":"info"` + tail())
			out.WriteString(`{"type":"file-history-snapshot","messageId":"` + uuid() + `","snapshot":{"trackedFileBackups":{},"timestamp":"2026-12-01T10:00:00.000Z"},"isSnapshotUpdate":false}` + "\n")
		}
	}
	return out.Bytes()
}

// jobIndexOf is what the job index makes of text, fed a chunk at a time as
// the background read feeds it.
func jobIndexOf(text []byte, chunk int, onLine func(*jobIndex, []byte, int64)) *jobIndex {
	s := &lineScan[*jobIndex]{state: freshJobIndex()}
	for at := 0; at < len(text); at += chunk {
		s.fold(text[at:min(at+chunk, len(text))], onLine)
	}
	return s.state
}

// The marks indexJobLineRef searches for.
var (
	toolUseIDMark = []byte(`"type":"tool_use","id":"`)
	resultForMark = []byte(`"tool_use_id":"`)
	jobNamed      = [][]byte{[]byte("with ID: "), []byte("(ID: "), []byte("(task "), []byte("agentId: ")}
)

// indexJobLineRef is indexJobLine as it was before it read each line once:
// a search through the line for each mark.
func indexJobLineRef(s *jobIndex, line []byte, at int64) {
	for i := indexOfFrom(line, toolUseIDMark, 0); i >= 0; i = indexOfFrom(line, toolUseIDMark, i+1) {
		if id := idAfter(line, i+len(toolUseIDMark)); id != "" {
			s.calls[id] = at
		}
	}
	first := indexOfFrom(line, resultForMark, 0)
	if first < 0 {
		return
	}
	named := false
	for _, n := range jobNamed {
		named = named || bytes.Contains(line, n)
	}
	if len(line) <= jobResultMax && named {
		indexJobResult(s, line, at)
	}
	for ; first >= 0; first = indexOfFrom(line, resultForMark, first+1) {
		delete(s.calls, idAfter(line, first+len(resultForMark)))
	}
}

// TestJobIndexOnePassSame: reading each line once indexes what searching
// it for each mark did, on made-up sessions, the fixtures, and lines that
// put the marks where a shortcut could miss them.
func TestJobIndexOnePassSame(t *testing.T) {
	texts := map[string][]byte{}
	for seed := range uint64(6) {
		texts[fmt.Sprint("claude-like-", seed)] = claudeLike(seed, 3<<20, seed%2 == 1)
	}
	fixtures, _ := filepath.Glob(filepath.Join("testdata", "fixtures", "*.jsonl"))
	more, _ := filepath.Glob(filepath.Join("testdata", "fixtures", "*", "*.jsonl"))
	for _, f := range append(fixtures, more...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = b
	}
	A, B := `"type":"tool_use","id":"`, `"tool_use_id":"`
	tricky := []string{
		A + `x1"` + A + `x2"`,
		A + `y1","tool_use_id":"y1","content":"with ID: j1"`,
		`"type":"tool_use","id":"type":"tool_use","id":"z1"`,
		`tool_use` + A + `q1"`,
		A,
		B,
		`x` + B + `r1"` + B + `r2","content":"(ID: j2) (task j3) agentId: j4 with ID: j5 with ID: j5"`,
		B + `"`,
		B + strings.Repeat("a", 300) + `"`,
		`{"message":{"content":[{"type":"tool_result","tool_use_id":"u9","content":"with ID: big"}]}}` + strings.Repeat(" ", jobResultMax),
		`{"message":{"content":[{"type":"tool_result","tool_use_id":"u8","content":"started (task t8)"}]}}`,
		`{"message":{"content":[{"type":"tool_result","tool_use_id":"u7","content":"agentId:  nope; with ID:x; (ID:y"}]}}`,
		`{"message":{"content":[{"type":"tool_result","tool_use_id":"u6","content":"with ID: ké; (ID: ÿ)"}]}}`,
		`tool_us tool_use_ "tool_use_i "type":"tool_use","id": _ __ ___tool_use_id`,
		"é" + A + "é1\"" + B + "é1\"",
		A + "\xff\xfe\"",
		strings.Repeat("_", 100) + A + `w1"`,
		`"tool_use_id":"tool_use_id":"v1"`,
		`"type":"tool_use","id":"tool_use_id":"v2"`,
	}
	var tb bytes.Buffer
	for i, l := range tricky {
		// Each launched first, so the result has a call to find.
		fmt.Fprintf(&tb, `{"message":{"content":[{"type":"tool_use","id":"u%d"}]}}`+"\n", i)
		tb.WriteString(l + "\n")
	}
	texts["tricky"] = tb.Bytes()
	for name, text := range texts {
		for _, chunk := range []int{lineChunk, 4096, 777} {
			want := jobIndexOf(text, chunk, indexJobLineRef)
			got := jobIndexOf(text, chunk, indexJobLine)
			if !reflect.DeepEqual(want, got) {
				t.Errorf("%s (chunk %d): one pass indexed %d calls, %d jobs; the searches %d, %d", name, chunk, len(got.calls), len(got.jobs), len(want.calls), len(want.jobs))
			}
			if strings.HasPrefix(name, "claude-like") && chunk == lineChunk && len(want.jobs) == 0 {
				t.Errorf("%s: no jobs to compare", name)
			}
		}
	}
}

// BenchmarkJobIndexRead is the job index's first read of a long Claude
// session (what each large transcript costs once per server start), 64 MB
// of it, fed a chunk at a time as the background read feeds it.
func BenchmarkJobIndexRead(b *testing.B) {
	for _, snake := range []bool{false, true} {
		b.Run(fmt.Sprint("snake=", snake), func(b *testing.B) {
			text := claudeLike(1, 64<<20, snake)
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			cpu := func() time.Duration {
				var ru syscall.Rusage
				syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
				return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
			}
			b.ResetTimer()
			c0 := cpu()
			for range b.N {
				jobIndexOf(text, lineChunk, indexJobLine)
			}
			d := cpu() - c0
			b.ReportMetric(float64(d)/float64(b.N), "cpu-ns/op")
			b.ReportMetric(float64(d)/float64(b.N)/(float64(len(text))/(1<<30))/1e6, "cpu-ms/GB")
		})
	}
}

// TestLatin1 reads bytes one rune each, ASCII or not.
func TestLatin1(t *testing.T) {
	for _, s := range []string{"", "toolu_01ABC", "é", "\xff\x00a", "abc\x80"} {
		r := make([]rune, len(s))
		for i := range len(s) {
			r[i] = rune(s[i])
		}
		if got := latin1([]byte(s)); got != string(r) {
			t.Errorf("latin1(%q) = %q, want %q", s, got, string(r))
		}
	}
}
