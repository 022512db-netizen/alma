package turns

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
)

// DeepSeek V4's tool calls are DSML ("DeepSeek Markup Language"):
//
//	<｜DSML｜ calls>
//	<｜DSML｜ invoke name="Bash">
//	<｜DSML｜ parameter name="command" string="true">ls</｜DSML｜ parameter>
//	</｜DSML｜ invoke>
//	</｜DSML｜ calls>
//
// The upstream (DeepSeek's API, or a router in front of it) is supposed to
// turn that into structured tool_calls. Some of them don't, every time or
// now and then — routed groups, older gateway builds, a channel whose parser
// expects one bar where the model wrote two (`<｜｜DSML｜｜ calls>`) or ASCII
// bars with spaces (`< | DSML | calls>`). The markup then arrives as plain
// assistant text: the user sees it, no tool runs, the turn ends, and the
// leaked text in history teaches the model to do it again.
//
// withDSMLToolCalls recovers those calls at the provider boundary: DSML in
// the text is held back as it streams, parsed when its block closes, and
// emitted as real tool calls, so the turn runs the tool and continues.
// Text that only starts like DSML is released unchanged, and so is a block
// whose invokes name no tool of the call: a model quoting DSML in prose (a
// bug report it was asked to write, `invoke name="..."`) is not calling "...".
//
// The angle brackets may be full-width too (＜｜DSML｜ calls＞): models that
// write the bars full-width sometimes do the same to the brackets.

const dsmlBars = `[|｜]`

// dsmlTag builds a tag pattern: < [/] bars DSML bars <name>.
func dsmlTag(closing bool, name string) string {
	slash := ``
	if closing {
		slash = `/\s*`
	}
	return `[<＜]\s*` + slash + dsmlBars + `[|｜\s]*DSML[|｜\s]*` + dsmlBars + `\s*` + name
}

var (
	dsmlCallsCloseRE = regexp.MustCompile(dsmlTag(true, `(?:function_)?calls`) + `\s*[>＞]`)
	dsmlInvokeRE     = regexp.MustCompile(`(?s)` + dsmlTag(false, `invoke`) + `\s+name\s*=\s*"([^"]*)"\s*[>＞](.*?)` + dsmlTag(true, `invoke`) + `\s*[>＞]`)
	dsmlParamRE      = regexp.MustCompile(`(?s)` + dsmlTag(false, `parameter`) + `\s+name\s*=\s*"([^"]*)"([^>＞]*)[>＞](.*?)` + dsmlTag(true, `parameter`) + `\s*[>＞]`)
	dsmlStringAttrRE = regexp.MustCompile(`string\s*=\s*"(true|false)"`)
)

// dsmlOpenerMax bounds how long a partial opener is held back.
const dsmlOpenerMax = 64

var dsmlKeywords = []string{"calls", "function_calls", "invoke"}

// dsmlOpener reads s (which starts with '<' or '＜') as a DSML block opener:
// full=true with n = the opener's length when it is one, partial=true when s
// is too short to tell yet, both false when it is not DSML.
func dsmlOpener(s string) (n int, full, partial bool) {
	rs := []rune(s)
	i := 1 // past '<'
	isBar := func(r rune) bool { return r == '|' || r == '｜' }
	isSpace := func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }
	// spaces, then bars (at least one), spaces between allowed
	for i < len(rs) && isSpace(rs[i]) {
		i++
	}
	bars := 0
	for i < len(rs) && (isBar(rs[i]) || isSpace(rs[i])) {
		if isBar(rs[i]) {
			bars++
		}
		i++
	}
	if i == len(rs) {
		return 0, false, len(rs) < dsmlOpenerMax
	}
	if bars == 0 {
		return 0, false, false
	}
	for _, c := range "DSML" {
		if i == len(rs) {
			return 0, false, true
		}
		if rs[i] != c {
			return 0, false, false
		}
		i++
	}
	bars = 0
	for i < len(rs) && (isBar(rs[i]) || isSpace(rs[i])) {
		if isBar(rs[i]) {
			bars++
		}
		i++
	}
	if i == len(rs) {
		return 0, false, true
	}
	if bars == 0 {
		return 0, false, false
	}
	rest := string(rs[i:])
	for _, kw := range dsmlKeywords {
		if strings.HasPrefix(rest, kw) {
			return len(string(rs[:i])) + len(kw), true, false
		}
	}
	for _, kw := range dsmlKeywords {
		if strings.HasPrefix(kw, rest) {
			return 0, false, true
		}
	}
	return 0, false, false
}

// dsmlScan finds the first DSML opener in s. start is its byte offset and
// full says it is a whole opener; with full=false, start is where a possible
// (still partial) opener begins, or -1 when s holds none.
func dsmlScan(s string) (start int, full bool) {
	for off := 0; off < len(s); {
		j := strings.IndexAny(s[off:], "<＜")
		if j < 0 {
			return -1, false
		}
		at := off + j
		_, f, p := dsmlOpener(s[at:])
		if f {
			return at, true
		}
		if p {
			return at, false
		}
		_, size := utf8.DecodeRuneInString(s[at:])
		off = at + size
	}
	return -1, false
}

// dsmlCall is one parsed invoke.
type dsmlCall struct {
	Name  string
	Input string // JSON object text
}

// dsmlKnown says whether a tool name is one the call declared; nil takes any.
type dsmlKnown func(name string) bool

// parseDSMLCalls reads every complete invoke in block that names a known tool.
func parseDSMLCalls(block string, known dsmlKnown) []dsmlCall {
	var calls []dsmlCall
	for _, m := range dsmlInvokeRE.FindAllStringSubmatch(block, -1) {
		name := strings.TrimSpace(m[1])
		if name == "" || (known != nil && !known(name)) {
			continue
		}
		args := map[string]any{}
		var order []string
		for _, pm := range dsmlParamRE.FindAllStringSubmatch(m[2], -1) {
			pname := strings.TrimSpace(pm[1])
			if pname == "" {
				continue
			}
			raw := pm[3]
			isString := true
			if sm := dsmlStringAttrRE.FindStringSubmatch(pm[2]); sm != nil {
				isString = sm[1] == "true"
			}
			var v any = raw
			if !isString {
				var parsed any
				if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &parsed); err == nil {
					v = parsed
				}
			}
			if _, seen := args[pname]; !seen {
				order = append(order, pname)
			}
			args[pname] = v
		}
		// A model that leaked the OpenAI shape writes the whole argument
		// object as one parameter called "arguments".
		if len(order) == 1 && order[0] == "arguments" {
			if obj, ok := args["arguments"].(map[string]any); ok {
				args = obj
				order = nil
			}
		}
		input, err := marshalOrdered(args, order)
		if err != nil {
			continue
		}
		calls = append(calls, dsmlCall{Name: name, Input: input})
	}
	return calls
}

// marshalOrdered keeps the parameters in the order the model wrote them.
func marshalOrdered(args map[string]any, order []string) (string, error) {
	if order == nil {
		return dsmlJSON(args)
	}
	var sb strings.Builder
	sb.WriteByte('{')
	for i, k := range order {
		if i > 0 {
			sb.WriteByte(',')
		}
		kb, _ := dsmlJSON(k)
		vb, err := dsmlJSON(args[k])
		if err != nil {
			return "", err
		}
		sb.WriteString(kb)
		sb.WriteByte(':')
		sb.WriteString(vb)
	}
	sb.WriteByte('}')
	return sb.String(), nil
}

// dsmlJSON is JSON.stringify: no HTML escaping of <, > and &.
func dsmlJSON(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

var dsmlCallSeq atomic.Uint64

func dsmlToolCallID() string {
	return fmt.Sprintf("call_dsml_%x_%d", time.Now().UnixNano(), dsmlCallSeq.Add(1))
}

func dsmlToolCallParts(c dsmlCall) []provider.StreamPart {
	id := dsmlToolCallID()
	return []provider.StreamPart{
		{Type: provider.StreamToolInputStart, ID: id, ToolName: c.Name},
		{Type: provider.StreamToolInputDelta, ID: id, Delta: c.Input},
		{Type: provider.StreamToolInputEnd, ID: id},
		{Type: provider.StreamToolCall, ToolCallID: id, ToolName: c.Name, Input: c.Input},
	}
}

// splitDSMLText splits a finished text into the text around its DSML blocks
// and the calls in them. ok=false when it holds no parsable call.
func splitDSMLText(text string, known dsmlKnown) (before, after string, calls []dsmlCall, ok bool) {
	start, full := dsmlScan(text)
	if start < 0 || !full {
		return text, "", nil, false
	}
	rest := text[start:]
	end := len(rest)
	if loc := dsmlCallsCloseRE.FindStringIndex(rest); loc != nil {
		end = loc[1]
	}
	calls = parseDSMLCalls(rest[:end], known)
	if len(calls) == 0 {
		return text, "", nil, false
	}
	return text[:start], rest[end:], calls, true
}

// dsmlTextState is one open text part's state in the stream.
type dsmlTextState struct {
	pending string // released text held back: a possible opener's start
	block   string // a DSML block being captured
	inBlock bool
	calls   []dsmlCall
}

// dsmlStream converts DSML in text parts to tool calls.
func dsmlStream(src iter.Seq[provider.StreamPart], known dsmlKnown) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		states := map[string]*dsmlTextState{}
		converted := 0
		stopped := false
		emit := func(p provider.StreamPart) bool {
			if stopped {
				return false
			}
			if !yield(p) {
				stopped = true
			}
			return !stopped
		}
		text := func(id, s string) bool {
			if s == "" {
				return true
			}
			return emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: id, Delta: s})
		}
		// feed processes released text for id.
		var feed func(id string, st *dsmlTextState, s string, final bool) bool
		feed = func(id string, st *dsmlTextState, s string, final bool) bool {
			if st.inBlock {
				st.block += s
				if loc := dsmlCallsCloseRE.FindStringIndex(st.block); loc != nil {
					block, rest := st.block[:loc[1]], st.block[loc[1]:]
					st.block, st.inBlock = "", false
					if calls := parseDSMLCalls(block, known); len(calls) > 0 {
						st.calls = append(st.calls, calls...)
					} else if !text(id, block) {
						return false
					}
					return feed(id, st, rest, final)
				}
				if final {
					block := st.block
					st.block, st.inBlock = "", false
					if calls := parseDSMLCalls(block, known); len(calls) > 0 {
						st.calls = append(st.calls, calls...)
						return true
					}
					return text(id, block)
				}
				return true
			}
			buf := st.pending + s
			st.pending = ""
			start, full := dsmlScan(buf)
			switch {
			case start < 0:
				// Text after a recovered block is usually just the newline
				// the model put before its next turn; hold whitespace-only
				// tails back until there is more.
				if len(st.calls) > 0 && strings.TrimSpace(buf) == "" {
					st.pending = buf
					return true
				}
				return text(id, buf)
			case full:
				if !text(id, buf[:start]) {
					return false
				}
				st.inBlock = true
				return feed(id, st, buf[start:], final)
			default:
				if final {
					return text(id, buf)
				}
				if !text(id, buf[:start]) {
					return false
				}
				st.pending = buf[start:]
				return true
			}
		}
		finishText := func(id string, st *dsmlTextState) bool {
			if !feed(id, st, "", true) {
				return false
			}
			if len(st.calls) == 0 && strings.TrimSpace(st.pending) != "" {
				if !text(id, st.pending) {
					return false
				}
			}
			st.pending = ""
			return true
		}
		emitCalls := func(st *dsmlTextState) bool {
			for _, c := range st.calls {
				for _, p := range dsmlToolCallParts(c) {
					if !emit(p) {
						return false
					}
				}
				converted++
			}
			st.calls = nil
			return true
		}
		for p := range src {
			switch p.Type {
			case provider.StreamTextStart:
				states[p.ID] = &dsmlTextState{}
				if !emit(p) {
					return
				}
			case provider.StreamTextDelta:
				st := states[p.ID]
				if st == nil {
					st = &dsmlTextState{}
					states[p.ID] = st
				}
				if !feed(p.ID, st, p.Delta, false) {
					return
				}
			case provider.StreamTextEnd:
				st := states[p.ID]
				delete(states, p.ID)
				if st != nil {
					if !finishText(p.ID, st) || !emit(p) || !emitCalls(st) {
						return
					}
					continue
				}
				if !emit(p) {
					return
				}
			case provider.StreamFinish:
				for id, st := range states {
					if !finishText(id, st) || !emitCalls(st) {
						return
					}
					delete(states, id)
				}
				if converted > 0 && p.FinishReason != nil && p.FinishReason.Unified != provider.FinishToolCalls {
					fr := *p.FinishReason
					fr.Unified = provider.FinishToolCalls
					p.FinishReason = &fr
				}
				if !emit(p) {
					return
				}
			default:
				if !emit(p) {
					return
				}
			}
		}
		// A stream cut off without finish still releases what it held.
		for id, st := range states {
			if !finishText(id, st) || !emitCalls(st) {
				return
			}
		}
	}
}

// dsmlGenerate is wrapGenerate's half.
func dsmlGenerate(res *provider.GenerateResult, known dsmlKnown) *provider.GenerateResult {
	var content []provider.Content
	converted := 0
	for _, part := range res.Content {
		if part.Type != provider.ContentText {
			content = append(content, part)
			continue
		}
		before, after, calls, ok := splitDSMLText(part.Text, known)
		if !ok {
			content = append(content, part)
			continue
		}
		rest := strings.TrimSpace(before + after)
		if rest != "" {
			t := part
			t.Text = strings.TrimSpace(before) + after
			content = append(content, t)
		}
		for _, c := range calls {
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: dsmlToolCallID(), ToolName: c.Name, Input: c.Input})
			converted++
		}
	}
	if converted == 0 {
		return res
	}
	out := *res
	out.Content = content
	if out.FinishReason.Unified != provider.FinishToolCalls {
		out.FinishReason.Unified = provider.FinishToolCalls
	}
	return &out
}

// withDSMLToolCalls wraps m so DSML tool calls leaked as text run as tools.
// Only calls that declare tools are touched: a tool-less call has nothing
// to run, and its text stays exactly as the model wrote it.
func withDSMLToolCalls(m provider.LanguageModel) provider.LanguageModel {
	return ai.WrapLanguageModel(ai.WrapLanguageModelOptions{Model: m, Middleware: []ai.LanguageModelMiddleware{{
		WrapGenerate: func(_ context.Context, w ai.WrapCall) (*provider.GenerateResult, error) {
			res, err := w.DoGenerate()
			if err != nil || res == nil || len(w.Params.Tools) == 0 {
				return res, err
			}
			return dsmlGenerate(res, dsmlToolNames(w.Params.Tools)), nil
		},
		WrapStream: func(_ context.Context, w ai.WrapCall) (*provider.StreamResult, error) {
			res, err := w.DoStream()
			if err != nil || res == nil || len(w.Params.Tools) == 0 {
				return res, err
			}
			out := *res
			out.Stream = dsmlStream(res.Stream, dsmlToolNames(w.Params.Tools))
			return &out, nil
		},
	}}})
}

// dsmlToolNames is the call's declared tools as a dsmlKnown.
func dsmlToolNames(tools []provider.Tool) dsmlKnown {
	names := make(map[string]bool, len(tools))
	for _, t := range tools {
		names[t.Name] = true
	}
	return func(name string) bool { return names[name] }
}
