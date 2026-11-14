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

// backgroundCalls: the jobs' starting calls by session file and job ID,
// nil for none (looking one up reads the whole file). This process's own,
// as Node's is its own.
var backgroundCalls = struct {
	sync.Mutex
	m     map[string]*bgCall
	order []string
}{m: map[string]*bgCall{}}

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
	defer backgroundCalls.Unlock()
	if c, ok := backgroundCalls.m[key]; ok {
		return c
	}
	found := t.findBackgroundCall(taskID, knownUse)
	backgroundCalls.m[key] = found
	backgroundCalls.order = append(backgroundCalls.order, key)
	if len(backgroundCalls.order) > 500 {
		delete(backgroundCalls.m, backgroundCalls.order[0])
		backgroundCalls.order = backgroundCalls.order[1:]
	}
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
	buf, err := os.ReadFile(t.Path)
	if err != nil {
		return nil
	}
	// Newer notifications name the call that started the job; older ones
	// only its id, found in that call's result.
	useID := knownUse
	start := len(buf)
	if useID == "" {
		at := bytes.Index(buf, []byte("with ID: "+taskID))
		if at < 0 {
			at = bytes.Index(buf, []byte("(task "+taskID))
		}
		if at >= 0 {
			start = bytes.LastIndexByte(buf[:at], '\n') + 1
			line, ok := parseJSON(lineAround(buf, at))
			if !ok {
				return nil // the TypeScript's catch
			}
			blocks, _ := get(get(line, "message"), "content").([]any)
			if b := firstOf(blocks, "tool_result"); b != nil {
				switch id := get(b, "tool_use_id").(type) {
				case string:
					useID = id
				default:
					if truthy(id) {
						unsure() // a template literal would print it
					}
				}
			}
		}
	}
	if useID == "" {
		return nil
	}
	needle := []byte(`"id":"` + useID + `"`)
	// Buffer.lastIndexOf(s, start): an occurrence that begins at or before start.
	callAt := bytes.LastIndex(buf[:min(len(buf), start+len(needle))], needle)
	if callAt < 0 {
		return nil
	}
	callLine, ok := parseJSON(lineAround(buf, callAt))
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
