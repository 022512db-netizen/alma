package turns

// The tracker as it was before inputID (69f20967b, verbatim but renamed):
// TestTrackerMatchesOld holds the new one to its deltas.

import (
	"encoding/json"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

type oldTracker struct {
	epoch   string
	seq     int
	parts   []oldPartSnap
	nextOut int
}

type oldPartSnap struct {
	typ       string
	text      string // the text textLen was counted over
	textLen   int
	state     string
	inputLens map[string]int
	outputID  uint64
	// output keeps the snapshot's output alive while its outputID stands:
	// the ID holds string addresses, which must not be reused meanwhile.
	output             any
	toolCallID         string
	parentToolCallID   string
	asyncAgentLaunched bool
}

func (t *oldTracker) outputID(v any) uint64 {
	if v == nil || ai.IsJSNull(v) {
		return 0
	}
	h, ok := valueIdentity(v, fnvOffset)
	if !ok {
		// A value whose identity cannot be read: changed every time, as before.
		t.nextOut++
		return mixID(fnvOffset^0x9e3779b97f4a7c15, uint64(t.nextOut))
	}
	if h == 0 {
		h = 1
	}
	return h
}

func oldCaptureInputLens(input any) map[string]int {
	lens := map[string]int{}
	if o := inputObject(input); o != nil {
		for _, k := range o.Keys() {
			v, _ := o.Get(k)
			lens[k] = inputFingerprint(v)
		}
	}
	return lens
}

func (t *oldTracker) snap(p *ai.UIMessagePart) oldPartSnap {
	parent, asyncLaunched := partACPFlags(p)
	return oldPartSnap{typ: p.Type, text: p.Text, textLen: utf16Len(p.Text), state: p.State, inputLens: oldCaptureInputLens(p.Input),
		outputID: t.outputID(p.Output), output: p.Output, toolCallID: p.ToolCallID,
		parentToolCallID: parent, asyncAgentLaunched: asyncLaunched}
}

func (t *oldTracker) init(parts []ai.UIMessagePart) {
	t.seq = 0
	t.parts = nil
	_ = t.deltas("", "", parts)
}

func (t *oldTracker) deltas(messageID, threadID string, parts []ai.UIMessagePart) []json.RawMessage {
	var out []json.RawMessage
	emit := func(o *jsjson.Object) {
		b, err := jsjson.Marshal(o)
		if err == nil {
			out = append(out, b)
		}
	}
	base := func(typ string) *jsjson.Object {
		t.seq++
		o := jsjson.Obj("type", typ, "messageId", messageID, "threadId", threadID, "seq", t.seq)
		if t.epoch != "" {
			o.Set("streamEpoch", t.epoch)
		}
		return o
	}
	prev := t.parts
	for i := len(prev); i < len(parts); i++ {
		o := base("part_add")
		o.Set("partIndex", i)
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
			parentID, asyncLaunched := partACPFlags(c)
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
				if parentID != "" {
					o.Set("parentToolCallId", parentID)
				}
				if asyncLaunched {
					o.Set("asyncAgentLaunched", true)
				}
				emit(o)
			} else if (parentID != "" && parentID != p.parentToolCallID) || (asyncLaunched && !p.asyncAgentLaunched) {
				updates := jsjson.NewObject()
				if parentID != "" && parentID != p.parentToolCallID {
					updates.Set("parentToolCallId", parentID)
				}
				if asyncLaunched && !p.asyncAgentLaunched {
					updates.Set("asyncAgentLaunched", true)
				}
				o := base("part_update")
				o.Set("partIndex", i)
				o.Set("toolCallId", c.ToolCallID)
				o.Set("updates", updates)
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
			outputID uint64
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
				parentID, asyncLaunched := partACPFlags(c)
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
				if parentID != "" {
					o.Set("parentToolCallId", parentID)
				}
				if asyncLaunched {
					o.Set("asyncAgentLaunched", true)
				}
				emit(o)
			}
		}
	}
	t.update(parts)
	return out
}

func (t *oldTracker) update(parts []ai.UIMessagePart) {
	n := len(parts)
	for i := 0; i < min(len(t.parts), n); i++ {
		s := &t.parts[i]
		c := &parts[i]
		parent, asyncLaunched := partACPFlags(c)
		s.textLen, _ = s.grownText(c.Text)
		s.typ, s.text, s.state, s.toolCallID = c.Type, c.Text, c.State, c.ToolCallID
		s.outputID = t.outputID(c.Output)
		s.output = c.Output
		s.inputLens = oldCaptureInputLens(c.Input)
		s.parentToolCallID, s.asyncAgentLaunched = parent, asyncLaunched
	}
	for i := len(t.parts); i < n; i++ {
		t.parts = append(t.parts, t.snap(&parts[i]))
	}
	if n < len(t.parts) {
		t.parts = t.parts[:n]
	}
}

func (s *oldPartSnap) grownText(text string) (int, string) {
	return grownUTF16(s.text, s.textLen, text)
}
