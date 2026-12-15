package turns

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/ptchost"
)

// ptcInvokeKinds: the inner calls Go answers itself (G3c step 4b). Only
// read-only tools: a call Go cannot finish (a runtime fallback, a result that
// may hold a secret) is forwarded to Node after Go ran it, and running it
// twice must change nothing.
var ptcInvokeKinds = map[string]bool{"Read": true, "Glob": true, "Grep": true}

// ptcNative is the session's ptchost.Context.Native: invokePtcTool for a
// call whose tool this turn runs natively. ok false leaves the call to Node.
//
// Known difference: Node broadcasts the `running` ptc_inner_call before the
// tool runs; Go sends it after (with the same startedAt), right before
// `completed`, since only then does it know the call is Go's.
func (t *turn) ptcNative(c ptchost.Context) func(ctx context.Context, body []byte) (answer, record []byte, ok bool) {
	return func(ctx context.Context, body []byte) ([]byte, []byte, bool) {
		return t.ptcInvoke(ctx, c, body)
	}
}

func (t *turn) ptcInvoke(ctx context.Context, c ptchost.Context, body []byte) ([]byte, []byte, bool) {
	nt := t.p.NativeTools
	if nt == nil || t.bashCtx != nil || t.r.Threads == nil || !filepath.IsAbs(nt.Root) {
		return nil, nil, false
	}
	v, err := jsjson.Decode(body)
	if err != nil {
		return nil, nil, false
	}
	o, _ := v.(*jsjson.Object)
	if o == nil {
		return nil, nil, false
	}
	name, _ := mustGet(o, "name").(string)
	if name == "" {
		return nil, nil, false
	}
	var kind string
	var schemaRaw []byte
	for _, d := range t.p.Tools {
		if d.Name == name {
			kind, schemaRaw = nativeKindOf(d), d.InputSchema
			break
		}
	}
	if !ptcInvokeKinds[kind] || nativeRemoteFor(nt, t.r.Remote, kind) != nil {
		return nil, nil, false
	}
	// args ?? {}
	var args any = jsjson.NewObject()
	if a := mustGet(o, "args"); a != nil && !jsjson.IsUndefined(a) {
		args = a
	}
	in, _ := args.(*jsjson.Object)
	if in == nil {
		return nil, nil, false // parseRawInput's other shapes stay Node's
	}
	// healToolInput against the tool's JSON Schema; best effort.
	if schema, err := jsjson.Decode(schemaRaw); err == nil {
		if healed, changed, notes, err := healToolInput(schema, jsjson.MarshalString(in), name); err == nil && changed && healed != nil {
			log.Printf("[ToolCallRepair] healed /api/tools/invoke '%s' args: %s", name, strings.Join(notes, "; "))
			in = healed
		}
	}
	if _, ok := nativeInputFor(name, in); !ok || kind == "Read" && (readNeedsNode(in) || imageFileRe.MatchString(in.GetString("file_path"))) { // G257: tokens as written; an image: Node's (G414)
		return nil, nil, false
	}
	argsPreview, ok := uiPreview(in, 600)
	if !ok {
		return nil, nil, false
	}

	nw := &nativeWorkspace{root: nt.Root, hashline: nt.Hashline != nil}
	var run func(context.Context) (any, error)
	switch kind {
	case "Read":
		run = func(context.Context) (any, error) { return nw.read(in, nil) }
	case "Glob":
		run = func(c context.Context) (any, error) { return nw.glob(c, in) }
	case "Grep":
		run = func(c context.Context) (any, error) { return nw.grep(c, in) }
	}

	startedAt := time.Now()
	timeoutMs := resolveToolTimeoutMs(name, in, &nt.TurnMCPDirect)
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	type outcome struct {
		v   any
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		v, err := run(callCtx)
		done <- outcome{v, err}
	}()
	var result any
	var errMsg string
	failed, timedOut := false, false
	select {
	case r := <-done:
		if r.err != nil {
			var te *nativeToolError
			if !errors.As(r.err, &te) || te.Aborted || ctx.Err() != nil {
				return nil, nil, false // Node runs it
			}
			failed, errMsg = true, te.Msg
		} else {
			cl := &resultCleaner{tool: name}
			cl.clean(r.v, "exact") // rawToolResults: the secret check only
			if cl.fallback {
				return nil, nil, false
			}
			result = r.v
		}
	case <-callCtx.Done():
		if ctx.Err() != nil {
			return nil, nil, false // the sandbox went away
		}
		result = "Error: tool '" + name + "' timed out after " + formatToolDuration(timeoutMs) + " and was terminated. The tool may have hung or the operation is taking too long. Consider a narrower request, a shorter input, or splitting the work — then try again."
		timedOut = true
	}
	durationMs := jsRound(float64(time.Since(startedAt).Nanoseconds()) / 1e6)

	var resultTokens int
	var resultPreview string
	if !failed {
		text, isStr := result.(string)
		if !isStr {
			text = jsjson.MarshalString(result)
		}
		resultTokens = estimateTextTokens(text)
		if resultPreview, ok = uiPreview(result, 1200); !ok {
			return nil, nil, false
		}
	}
	if failed || timedOut {
		t.visit(name, rearviewFail)
	} else {
		t.visit(name, rearviewOK)
	}

	innerID := "ptc-" + name + "-" + strconv.FormatInt(startedAt.UnixMilli(), 10) + "-" + randBase36(6)
	emit := func(call *jsjson.Object) {
		if c.ParentToolCallID == "" || c.ThreadID == "" || c.ThreadID == "cli" {
			return
		}
		d := jsjson.NewObject()
		d.Set("threadId", c.ThreadID)
		d.Set("parentToolCallId", c.ParentToolCallID)
		d.Set("call", call)
		if err := t.r.Threads.Broadcast(ctx, "ptc_inner_call", d, nil); err != nil {
			log.Printf("[PTC] ptc_inner_call broadcast: %v", err)
		}
	}
	running := jsjson.NewObject()
	running.Set("id", innerID)
	running.Set("name", name)
	running.Set("args", argsPreview)
	running.Set("status", "running")
	running.Set("startedAt", startedAt.UTC().Format("2006-01-02T15:04:05.000Z"))
	emit(running)

	// ptcCallDetail's key order: name, ok, durationMs, error, args,
	// resultPreview, resultTokens (undefined ones left out).
	rec := jsjson.NewObject()
	rec.Set("name", name)
	rec.Set("ok", !failed)
	rec.Set("durationMs", durationMs)
	fin := jsjson.NewObject()
	fin.Set("id", innerID)
	fin.Set("name", name)
	ans := jsjson.NewObject()
	if failed {
		rec.Set("error", errMsg)
		rec.Set("args", argsPreview)
		fin.Set("status", "error")
		fin.Set("durationMs", durationMs)
		fin.Set("error", errMsg)
		ans.Set("error", errMsg)
		ans.Set("isError", true)
	} else {
		rec.Set("args", argsPreview)
		rec.Set("resultPreview", resultPreview)
		rec.Set("resultTokens", resultTokens)
		fin.Set("status", "completed")
		fin.Set("durationMs", durationMs)
		fin.Set("resultTokens", resultTokens)
		fin.Set("resultPreview", resultPreview)
		ans.Set("result", result)
	}
	emit(fin)
	answer, err := jsjson.Marshal(ans)
	if err != nil {
		return nil, nil, false
	}
	record, err := jsjson.Marshal(rec)
	if err != nil {
		return nil, nil, false
	}
	return answer, record, true
}

// uiPreview is serializeForUiPreview (String#slice on UTF-16 units); false
// when the cut would split a surrogate pair (a lone surrogate Go cannot
// hold).
func uiPreview(v any, max int) (string, bool) {
	s, ok := v.(string)
	if !ok {
		s = jsjson.MarshalString(v)
	}
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s, true
	}
	if utf16.IsSurrogate(rune(u[max-1])) && u[max-1] < 0xdc00 {
		return "", false
	}
	return string(utf16.Decode(u[:max])) + "…", true
}

func randBase36(n int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, n)
	for i := range b {
		b[i] = digits[rand.IntN(36)]
	}
	return string(b)
}
