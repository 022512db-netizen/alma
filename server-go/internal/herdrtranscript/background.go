package herdrtranscript

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// bgCall is the tool call that started a background job.
type bgCall struct {
	name  any // `use.name ?? ''`, as written
	input any // `use.input ?? {}`
	// time is the call line's timestamp when it is a string.
	time    string
	hasTime bool
}

type bgInflight struct {
	done chan struct{}
	val  *bgCall
}

// backgroundCalls: the jobs' starting calls by session file and job ID,
// nil for none (looking one up reads the file backward). In-flight scans run
// outside the mutex with per-key singleflight deduplication so one multi-GB
// transcript never stalls unrelated panes. This process's own, as Node's is.
var backgroundCalls = struct {
	sync.Mutex
	m        map[string]*bgCall
	order    []string
	inflight map[string]*bgInflight
}{
	m:        map[string]*bgCall{},
	inflight: map[string]*bgInflight{},
}

// backgroundJob is what a finished background job ran and printed: the
// call that started it and the tail of its output file, as a tool the
// phone can show.
func (t *Transcript) backgroundJob(raw string) *Tool {
	group := func(m []string) (string, bool) {
		if m == nil {
			return "", false
		}
		return m[1], true
	}
	taskID, hasTask := group(reTaskID.FindStringSubmatch(raw))
	outputFile, _ := group(reOutputFile.FindStringSubmatch(raw))
	inline, _ := group(reInlineResult.FindStringSubmatch(raw))
	knownUse, _ := group(reToolUseID.FindStringSubmatch(raw))
	var call *bgCall
	if hasTask {
		call = t.backgroundCall(taskID, knownUse)
	}
	result := ""
	if inline != "" {
		result = trim(unescapeXML(inline))
	}
	if result == "" && outputFile != "" {
		result = readOutputTail(unescapeXML(outputFile))
	}
	if call == nil && result == "" {
		return nil
	}
	input := obj()
	var command any
	if call != nil {
		command = get(call.input, "command")
	}
	cmd, isCmd := command.(string)
	if isCmd {
		input.Set("command", truncate(cmd, 4000))
	}
	for _, k := range []string{"description", "prompt"} {
		if call == nil {
			break
		}
		if v, ok := get(call.input, k).(string); !isCmd && ok {
			input.Set(k, truncate(v, 4000))
		}
	}
	var name any = "Bash"
	if !isCmd && call != nil {
		name = call.name
	}
	var inputV any = undef
	if input.Len() > 0 {
		inputV = input
	}
	var started any = undef
	if call != nil && call.hasTime {
		started = call.time
	}
	return newTool("id", taskID, "name", name, "input", inputV, "result", orUndef(truncate(result, 6000)), "done", true, "started_at", started)
}

// backgroundCall is the tool call whose result said it started job taskID.
func (t *Transcript) backgroundCall(taskID, knownUse string) *bgCall {
	key := t.Path + "\x00" + taskID
	backgroundCalls.Lock()
	if c, ok := backgroundCalls.m[key]; ok {
		backgroundCalls.Unlock()
		return c
	}
	if call, ok := backgroundCalls.inflight[key]; ok {
		backgroundCalls.Unlock()
		<-call.done
		return call.val
	}
	call := &bgInflight{done: make(chan struct{})}
	backgroundCalls.inflight[key] = call
	backgroundCalls.Unlock()

	found := t.findBackgroundCall(taskID, knownUse)
	call.val = found

	backgroundCalls.Lock()
	delete(backgroundCalls.inflight, key)
	if _, exists := backgroundCalls.m[key]; !exists {
		backgroundCalls.order = append(backgroundCalls.order, key)
	}
	backgroundCalls.m[key] = found
	for len(backgroundCalls.order) > 500 {
		delete(backgroundCalls.m, backgroundCalls.order[0])
		backgroundCalls.order = backgroundCalls.order[1:]
	}
	backgroundCalls.Unlock()
	close(call.done)
	return found
}

// lineAround is the line holding byte at.
func lineAround(buf []byte, at int) []byte {
	start := bytes.LastIndexByte(buf[:at], '\n') + 1
	end := bytes.IndexByte(buf[at:], '\n')
	if end < 0 {
		return buf[start:]
	}
	return buf[start : at+end]
}

func (t *Transcript) findBackgroundCall(taskID, knownUse string) *bgCall {
	// A long session's file runs to gigabytes: search back from its end, a
	// chunk at a time, never reading the whole of it (a 3.5 GB file took
	// 13 s per job, and a phone gave up on the page).
	f, err := os.Open(t.Path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sz, err := size(f)
	if err != nil {
		return nil
	}
	// Newer notifications name the call that started the job; older ones
	// only its id, found in that call's result.
	useID := knownUse
	start := sz
	if useID == "" {
		for _, n := range []string{"with ID: " + taskID, "(task " + taskID} {
			id, at, ok := resultNaming(f, []byte(n), sz)
			if !ok {
				return nil // the TypeScript's catch
			}
			if at >= 0 {
				useID, start = id, at
				break
			}
		}
	}
	if useID == "" {
		return nil
	}
	needle := []byte(`"id":"` + useID + `"`)
	// An occurrence that begins at or before start.
	callAt, err := lastIndexBefore(f, needle, min(sz, start+int64(len(needle))))
	if err != nil || callAt < 0 {
		return nil
	}
	_, raw, err := lineAt(f, callAt, sz)
	if err != nil {
		return nil
	}
	callLine, ok := parseJSON(raw)
	if !ok {
		return nil
	}
	content, _ := get(get(callLine, "message"), "content").([]any)
	for _, b := range content {
		if !is(b, "type", "tool_use") || !is(b, "id", useID) {
			continue
		}
		c := &bgCall{name: orDefault(getU(b, "name"), ""), input: get(b, "input")}
		c.time, c.hasTime = get(callLine, "timestamp").(string)
		return c
	}
	return nil
}

// resultNaming finds, from the end back, the line holding needle whose
// tool_result names a call: that call's id and the line's start. at is -1
// when no line does; ok is false when a line holding needle is not JSON.
func resultNaming(f *os.File, needle []byte, end int64) (useID string, at int64, ok bool) {
	for end > 0 {
		hit, err := lastIndexBefore(f, needle, end)
		if err != nil {
			return "", -1, false
		}
		if hit < 0 {
			return "", -1, true
		}
		start, raw, err := lineAt(f, hit, end)
		if err != nil {
			return "", -1, false
		}
		line, isJSON := parseJSON(raw)
		if !isJSON {
			return "", -1, false
		}
		blocks, _ := get(get(line, "message"), "content").([]any)
		if b := firstOf(blocks, "tool_result"); b != nil {
			switch id := get(b, "tool_use_id").(type) {
			case string:
				if id != "" {
					return id, start, true
				}
			default:
				if truthy(id) {
					unsure() // a template literal would print it
				}
			}
		}
		end = start
	}
	return "", -1, true
}

// scanChunk is how much of a transcript a backward search reads at a time.
const scanChunk = 4 << 20

// lastIndexBefore is the offset of the last needle lying wholly before
// limit, or -1.
func lastIndexBefore(f *os.File, needle []byte, limit int64) (int64, error) {
	n := int64(len(needle))
	hi := limit
	for hi >= n {
		lo := max(0, hi-scanChunk)
		buf, err := readAt(f, lo, hi-lo)
		if err != nil {
			return -1, err
		}
		if i := bytes.LastIndex(buf, needle); i >= 0 {
			return lo + int64(i), nil
		}
		if lo == 0 {
			break
		}
		hi = lo + n - 1 // a needle across lo is found by the next chunk
	}
	return -1, nil
}

// lineAt is the line around offset at, without its newline, and where it
// starts; the line ends at limit at the latest.
func lineAt(f *os.File, at, limit int64) (start int64, line []byte, err error) {
	nl, err := lastIndexBefore(f, []byte{'\n'}, at)
	if err != nil {
		return 0, nil, err
	}
	start = nl + 1
	end := limit
	for pos := at; pos < limit; pos += scanChunk {
		buf, err := readAt(f, pos, min(scanChunk, limit-pos))
		if err != nil {
			return 0, nil, err
		}
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			end = pos + int64(i)
			break
		}
		if len(buf) == 0 {
			break
		}
	}
	line, err = readAt(f, start, end-start)
	return start, line, err
}

// firstOf is `blocks.find(b => b?.type === typ)`.
func firstOf(blocks []any, typ string) any {
	for _, b := range blocks {
		if is(b, "type", typ) {
			return b
		}
	}
	return nil
}

func decode(b []byte) string { return jsonx.DecodeUTF8(b) }

// readOutputTail is the last part of a background job's output file.
func readOutputTail(file string) string {
	if !nodeIsAbs(file) || !strings.HasSuffix(file, ".output") {
		return ""
	}
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	size, err := size(f)
	if err != nil {
		return ""
	}
	head, err := readAt(f, 0, min(size, 2))
	if err != nil {
		return ""
	}
	if string(head) == `{"` {
		return lastAssistantText(f, size)
	}
	n := min(size, 8000)
	buf, err := readAt(f, size-n, n)
	if err != nil {
		return ""
	}
	text := stripANSI(decode(buf))
	if n < size {
		text = "…" + text[strings.IndexByte(text, '\n')+1:]
	}
	return trim(text)
}

// lastAssistantText: a subagent's output file is its JSONL transcript; its
// last words.
func lastAssistantText(f *os.File, size int64) string {
	n := min(size, 512*1024)
	buf, err := readAt(f, size-n, n)
	if err != nil {
		return ""
	}
	lines := strings.Split(decode(buf), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := trim(lines[i])
		if !strings.HasPrefix(line, "{") || !strings.Contains(line, `"assistant"`) {
			continue
		}
		if text := assistantText(line); text != "" {
			return text
		}
	}
	return ""
}

func assistantText(line string) string {
	rec, ok := parseJSONString(line)
	if !ok || !is(rec, "type", "assistant") {
		return ""
	}
	content, ok := get(get(rec, "message"), "content").([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, b := range content {
		if b == nil {
			return "" // `b.type` of null throws; the catch skips the line
		}
		if s, ok := get(b, "text").(string); ok && is(b, "type", "text") {
			parts = append(parts, s)
		}
	}
	return trim(join(parts, "\n"))
}

// nodeIsAbs is Node's path.isAbsolute on this OS.
func nodeIsAbs(p string) bool {
	if runtime.GOOS != "windows" {
		return strings.HasPrefix(p, "/")
	}
	if p == "" {
		return false
	}
	if p[0] == '/' || p[0] == '\\' {
		return true
	}
	c := p[0] | 0x20
	return len(p) > 2 && c >= 'a' && c <= 'z' && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}
