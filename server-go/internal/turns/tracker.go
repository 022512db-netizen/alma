package turns

import (
	"encoding/json"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// tracker is StreamingDeltaTracker (electron/server.ts) for one assistant
// bubble: it diffs consecutive snapshots into message_delta deltas. Lengths
// are byte lengths (Node counts UTF-16 units); both sides only ever compare
// a length with one they computed themselves, and the stream only appends
// whole strings, so the slices stay on character boundaries.
type tracker struct {
	seq     int
	parts   []partSnap
	nextOut int
}

type partSnap struct {
	typ        string
	text       string // the text textLen was counted over
	textLen    int
	state      string
	inputLens  map[string]int
	outputID   int
	toolCallID string
}

const maxNonStringInputBroadcast = 64 * 1024

// outputID mirrors getOutputId: 0 for no output; every snapshot is a deep
// copy, so any other output is a fresh identity (Node's WeakMap sees a new
// object each time too).
func (t *tracker) outputID(v any) int {
	if v == nil || ai.IsJSNull(v) {
		return 0
	}
	t.nextOut++
	return t.nextOut
}

func djb2(s []byte) int {
	var h int32 = 5381
	// Over UTF-16 code units, as charCodeAt walks it.
	for _, c := range utf16.Encode([]rune(string(s))) {
		h = int32(uint32(h)*33) ^ int32(c)
	}
	return int(uint32(h))
}

func serializeInput(v any) ([]byte, bool) {
	b, err := jsjson.Marshal(v)
	if err != nil {
		return nil, false
	}
	return b, true
}

// inputFingerprint is a key's slot: string length, or a hash of the value.
func inputFingerprint(v any) int {
	if s, ok := v.(string); ok {
		return utf16Len(s)
	}
	if v == nil || jsjson.IsUndefined(v) {
		return 0
	}
	b, ok := serializeInput(v)
	if !ok {
		return 0
	}
	return djb2(b)
}

func inputObject(v any) *jsjson.Object {
	o, ok := v.(*jsjson.Object)
	if !ok {
		return nil
	}
	return o
}

func captureInputLens(input any) map[string]int {
	lens := map[string]int{}
	if o := inputObject(input); o != nil {
		for _, k := range o.Keys() {
			v, _ := o.Get(k)
			lens[k] = inputFingerprint(v)
		}
	}
	return lens
}

func (t *tracker) snap(p *ai.UIMessagePart) partSnap {
	return partSnap{typ: p.Type, text: p.Text, textLen: utf16Len(p.Text), state: p.State, inputLens: captureInputLens(p.Input),
		outputID: t.outputID(p.Output), toolCallID: p.ToolCallID}
}

// init sets the baseline (the stored row's parts after the first insert):
// initMessage + a discarded computeDeltas from no parts, so seq already
// counts one part_add per stored part, as in Node.
func (t *tracker) init(parts []ai.UIMessagePart) {
	t.seq = 0
	t.parts = nil
	_ = t.deltas("", "", parts)
}

// terminalNonStringInput is the non-string half of a tool's input for the
// completion delta (nil = none).
func terminalNonStringInput(input any) *jsjson.Object {
	o := inputObject(input)
	if o == nil {
		return nil
	}
	out := jsjson.NewObject()
	for _, k := range o.Keys() {
		v, _ := o.Get(k)
		if _, isStr := v.(string); isStr || jsjson.IsUndefined(v) {
			continue
		}
		b, ok := serializeInput(v)
		if !ok || utf16Len(string(b)) > maxNonStringInputBroadcast {
			continue
		}
		out.Set(k, v)
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}

func partJSON(p ai.UIMessagePart) json.RawMessage {
	b, err := jsjson.Marshal(p)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

// setUIValue sets a UI-layer value (nil = undefined, key omitted).
func setUIValue(o *jsjson.Object, k string, v any) {
	if v == nil {
		return
	}
	if ai.IsJSNull(v) {
		o.Set(k, nil)
		return
	}
	o.Set(k, v)
}

// deltas is computeDeltas: the deltas from the last snapshot to parts, each
// already serialized (parts are mutated by the annotations that follow).
func (t *tracker) deltas(messageID, threadID string, parts []ai.UIMessagePart) []json.RawMessage {
	var out []json.RawMessage
	emit := func(o *jsjson.Object) {
		b, err := jsjson.Marshal(o)
		if err == nil {
			out = append(out, b)
		}
	}
	base := func(typ string) *jsjson.Object {
		t.seq++
		return jsjson.Obj("type", typ, "messageId", messageID, "threadId", threadID, "seq", t.seq)
	}
	prev := t.parts
	for i := len(prev); i < len(parts); i++ {
		o := base("part_add")
		o.Set("part", partJSON(parts[i]))
		emit(o)
	}
	minLen := min(len(prev), len(parts))
	hasToolMismatch := false
	for i := 0; i < minLen; i++ {
		p := prev[i]
		c := &parts[i]
		if (c.Type == "text" || c.Type == "reasoning") && p.typ == c.Type {
			if n, tail := p.grownText(c.Text); n > p.textLen {
				o := base("text_append")
				o.Set("partIndex", i)
				o.Set("partType", c.Type)
				o.Set("text", tail)
				emit(o)
			}
			if p.state == "streaming" && c.State != "streaming" {
				o := base("text_done")
				o.Set("partIndex", i)
				o.Set("partType", c.Type)
				emit(o)
			}
			continue
		}
		if strings.HasPrefix(c.Type, "tool-") && p.typ == c.Type {
			changedNonString := false
			if in := inputObject(c.Input); in != nil {
				for _, k := range in.Keys() {
					v, _ := in.Get(k)
					if s, ok := v.(string); ok {
						prevLen := p.inputLens[k]
						if utf16Len(s) > prevLen {
							o := base("tool_input_append")
							o.Set("partIndex", i)
							o.Set("inputKey", k)
							o.Set("text", utf16From(s, prevLen))
							emit(o)
						}
						continue
					}
					if jsjson.IsUndefined(v) {
						continue
					}
					b, ok := serializeInput(v)
					if !ok || utf16Len(string(b)) > maxNonStringInputBroadcast {
						continue
					}
					if p.inputLens[k] != djb2(b) {
						changedNonString = true
					}
				}
			}
			if changedNonString {
				o := base("part_update")
				o.Set("partIndex", i)
				o.Set("toolCallId", c.ToolCallID)
				input := jsjson.NewObject()
				if in := inputObject(c.Input); in != nil {
					input = in.Clone()
				}
				o.Set("updates", jsjson.Obj("input", input))
				emit(o)
			}
			if outID := t.outputID(c.Output); p.state != c.State || p.outputID != outID {
				o := base("tool_output_set")
				o.Set("partIndex", i)
				setUIValue(o, "output", c.Output)
				if c.State != "" {
					o.Set("state", c.State)
				}
				if c.ErrorText != nil {
					o.Set("errorText", *c.ErrorText)
				}
				if fi := terminalNonStringInput(c.Input); fi != nil {
					o.Set("input", fi)
				}
				emit(o)
			}
			continue
		}
		if c.ToolCallID != "" && p.toolCallID != c.ToolCallID {
			hasToolMismatch = true
		}
	}
	if hasToolMismatch {
		type prevTool struct {
			state    string
			outputID int
		}
		prevTools := map[string]prevTool{}
		for _, p := range prev {
			if p.toolCallID != "" {
				prevTools[p.toolCallID] = prevTool{p.state, p.outputID}
			}
		}
		handled := map[string]bool{}
		for i := 0; i < minLen; i++ {
			if c := parts[i]; c.ToolCallID != "" && prev[i].toolCallID == c.ToolCallID {
				handled[c.ToolCallID] = true
			}
		}
		for i := range parts {
			c := &parts[i]
			if c.ToolCallID == "" || handled[c.ToolCallID] {
				continue
			}
			pt, ok := prevTools[c.ToolCallID]
			if !ok {
				continue
			}
			if outID := t.outputID(c.Output); pt.state != c.State || pt.outputID != outID {
				o := base("tool_output_set")
				o.Set("partIndex", i)
				setUIValue(o, "output", c.Output)
				if c.State != "" {
					o.Set("state", c.State)
				}
				if c.ErrorText != nil {
					o.Set("errorText", *c.ErrorText)
				}
				emit(o)
			}
		}
	}
	t.update(parts)
	return out
}

func (t *tracker) update(parts []ai.UIMessagePart) {
	n := len(parts)
	for i := 0; i < min(len(t.parts), n); i++ {
		s := &t.parts[i]
		c := &parts[i]
		s.textLen, _ = s.grownText(c.Text)
		s.typ, s.text, s.state, s.toolCallID = c.Type, c.Text, c.State, c.ToolCallID
		s.outputID = t.outputID(c.Output)
		s.inputLens = captureInputLens(c.Input)
	}
	for i := len(t.parts); i < n; i++ {
		t.parts = append(t.parts, t.snap(&parts[i]))
	}
	if n < len(t.parts) {
		t.parts = t.parts[:n]
	}
}

// grownText is text's UTF-16 length and text.slice(s.textLen). A streamed
// text only grows, so when it still starts with the counted text only the
// new tail is walked: counting the whole reply every chunk made a long
// one-word-per-chunk reply quadratic.
func (s *partSnap) grownText(text string) (int, string) {
	return grownUTF16(s.text, s.textLen, text)
}

// grownUTF16 is text's UTF-16 length and text.slice(prevLen), where prevLen
// is prev's UTF-16 length: when text still starts with prev only the new
// tail is walked.
func grownUTF16(prev string, prevLen int, text string) (int, string) {
	if len(text) >= len(prev) && text[:len(prev)] == prev {
		tail := text[len(prev):]
		return prevLen + utf16Len(tail), tail
	}
	return utf16Len(text), utf16From(text, prevLen)
}

// utf16Len is a JS string's length (UTF-16 code units); the tracker's
// offsets are the renderer's, so they must count what JS counts.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// utf16From is s.slice(n) with n in UTF-16 code units. A cut inside a
// surrogate pair (JS would emit a lone low surrogate) keeps the whole
// character.
func utf16From(s string, n int) string {
	if n <= 0 {
		return s
	}
	u := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if u+w > n {
			return s[i:]
		}
		u += w
	}
	return ""
}
