package api

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// Delta is one streaming delta (electron/streaming-delta-types.ts).
type Delta struct {
	Type       string `json:"type"`
	MessageID  string `json:"messageId"`
	ThreadID   string `json:"threadId"`
	Seq        int64  `json:"seq"`
	PartIndex  int    `json:"partIndex"`
	PartType   string `json:"partType,omitempty"`
	Text       string `json:"text,omitempty"`
	Part       *Part  `json:"part,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`

	Updates  map[string]json.RawMessage `json:"updates,omitempty"`
	InputKey string                     `json:"inputKey,omitempty"`

	Output             json.RawMessage `json:"output,omitempty"`
	State              string          `json:"state,omitempty"`
	ErrorText          string          `json:"errorText,omitempty"`
	Input              json.RawMessage `json:"input,omitempty"`
	ParentToolCallID   string          `json:"parentToolCallId,omitempty"`
	AsyncAgentLaunched bool            `json:"asyncAgentLaunched,omitempty"`

	Stream   *StreamOutput              `json:"stream,omitempty"`
	Metadata map[string]json.RawMessage `json:"metadata,omitempty"`
}

// MaxStreamTail bounds streamingOutput stdout/stderr (characters).
const MaxStreamTail = 100_000

func appendTail(s, add string) string {
	s += add
	if n := utf8.RuneCountInString(s); n > MaxStreamTail {
		r := []rune(s)
		s = string(r[n-MaxStreamTail:])
	}
	return s
}

// Accumulator rebuilds one streaming message from deltas, honouring the
// server's seq ordering (src/lib/deltaAccumulator.ts).
type Accumulator struct {
	Msg     Message
	LastSeq int64
	pending map[int64]Delta
	// streaming output for tool parts that have not been added yet
	pendingStream map[string]*StreamOutput
}

// NewAccumulator starts from a (cloned) message.
func NewAccumulator(m Message) *Accumulator {
	return &Accumulator{Msg: m.Clone(), pending: map[int64]Delta{}, pendingStream: map[string]*StreamOutput{}}
}

// Apply folds in a batch and reports whether the message changed.
func (a *Accumulator) Apply(batch []Delta) bool {
	ds := append([]Delta(nil), batch...)
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].Seq < ds[j].Seq })
	changed := false
	for _, d := range ds {
		if d.Type == "tool_output_streaming" {
			a.apply(d)
			changed = true
			continue
		}
		if d.Seq <= a.LastSeq {
			continue
		}
		if a.LastSeq > 0 && d.Seq > a.LastSeq+1 {
			a.pending[d.Seq] = d
			continue
		}
		a.apply(d)
		a.LastSeq = d.Seq
		changed = true
		for {
			n, ok := a.pending[a.LastSeq+1]
			if !ok {
				break
			}
			delete(a.pending, n.Seq)
			a.apply(n)
			a.LastSeq = n.Seq
		}
	}
	return changed
}

func (a *Accumulator) findTool(id string) int {
	for i := range a.Msg.Message.Parts {
		if a.Msg.Message.Parts[i].ToolCallID == id && id != "" {
			return i
		}
	}
	return -1
}

func (a *Accumulator) part(i int) *Part {
	if i < 0 || i >= len(a.Msg.Message.Parts) {
		return nil
	}
	return &a.Msg.Message.Parts[i]
}

func (a *Accumulator) apply(d Delta) {
	switch d.Type {
	case "text_append":
		if p := a.part(d.PartIndex); p != nil && (p.Type == "text" || p.Type == "reasoning") {
			p.Text += d.Text
			p.State = "streaming"
		}
	case "text_done":
		if p := a.part(d.PartIndex); p != nil {
			p.State = "done"
		}
	case "part_add":
		if d.Part == nil {
			return
		}
		np := *d.Part
		if s, ok := a.pendingStream[np.ToolCallID]; ok && np.ToolCallID != "" {
			c := *s
			np.Stream = &c
			delete(a.pendingStream, np.ToolCallID)
		}
		a.Msg.Message.Parts = append(a.Msg.Message.Parts, np)
	case "part_update":
		i := d.PartIndex
		if i == -1 && d.ToolCallID != "" {
			i = a.findTool(d.ToolCallID)
		}
		if p := a.part(i); p != nil {
			_ = p.Merge(d.Updates)
		}
	case "tool_input_append":
		p := a.part(d.PartIndex)
		if p == nil || !p.IsToolPrefixed() {
			return
		}
		in := map[string]any{}
		if len(p.Input) > 0 {
			_ = json.Unmarshal(p.Input, &in)
		}
		cur, _ := in[d.InputKey].(string)
		in[d.InputKey] = cur + d.Text
		p.Input, _ = json.Marshal(in)
	case "tool_output_set":
		p := a.part(d.PartIndex)
		if p == nil || !p.IsToolPrefixed() {
			return
		}
		up := map[string]json.RawMessage{}
		if len(d.Output) > 0 {
			up["output"] = d.Output
		} else {
			up["output"] = json.RawMessage("null")
		}
		st, _ := json.Marshal(d.State)
		up["state"] = st
		var newIn map[string]any
		if len(d.Input) > 0 && json.Unmarshal(d.Input, &newIn) == nil && newIn != nil {
			old := map[string]any{}
			if len(p.Input) > 0 {
				_ = json.Unmarshal(p.Input, &old)
			}
			for k, v := range newIn {
				old[k] = v
			}
			up["input"], _ = json.Marshal(old)
		}
		if d.ErrorText != "" {
			up["errorText"], _ = json.Marshal(d.ErrorText)
		}
		if d.ParentToolCallID != "" {
			var existing struct {
				ParentToolCallID string `json:"parentToolCallId"`
			}
			_ = json.Unmarshal(p.Raw, &existing)
			if existing.ParentToolCallID == "" {
				up["parentToolCallId"], _ = json.Marshal(d.ParentToolCallID)
			}
		}
		if d.AsyncAgentLaunched {
			up["asyncAgentLaunched"] = json.RawMessage("true")
		}
		_ = p.Merge(up)
	case "tool_output_streaming":
		if d.Stream == nil {
			return
		}
		i := d.PartIndex
		if i == -1 && d.ToolCallID != "" {
			i = a.findTool(d.ToolCallID)
		}
		p := a.part(i)
		if p == nil {
			if d.ToolCallID == "" {
				return
			}
			s := a.pendingStream[d.ToolCallID]
			if s == nil {
				s = &StreamOutput{}
				a.pendingStream[d.ToolCallID] = s
			}
			s.Stdout = appendTail(s.Stdout, d.Stream.Stdout)
			s.Stderr = appendTail(s.Stderr, d.Stream.Stderr)
			return
		}
		if !p.IsToolPrefixed() {
			return
		}
		if p.Stream == nil {
			p.Stream = &StreamOutput{}
		}
		if d.Stream.Stdout != "" {
			p.Stream.Stdout = appendTail(p.Stream.Stdout, d.Stream.Stdout)
		}
		if d.Stream.Stderr != "" {
			p.Stream.Stderr = appendTail(p.Stream.Stderr, d.Stream.Stderr)
		}
	case "metadata_update":
		_ = a.Msg.Metadata.Merge(d.Metadata)
	}
}

func textLen(m *Message) int {
	n := 0
	for _, p := range m.Message.Parts {
		if p.Type == "text" || p.Type == "reasoning" {
			n += len(p.Text)
		}
	}
	return n
}

// MergeSnapshot folds an authoritative message (message_updated or a
// refetch) into the accumulator. A snapshot that is behind the deltas
// (DB saves are throttled) only contributes what the stream lacks.
func (a *Accumulator) MergeSnapshot(s Message) {
	snap := s.Clone()
	acc := &a.Msg
	if a.LastSeq > 0 && textLen(acc) >= textLen(&snap) && len(acc.Message.Parts) >= len(snap.Message.Parts) {
		if b, err := json.Marshal(snap.Metadata); err == nil {
			up := map[string]json.RawMessage{}
			if json.Unmarshal(b, &up) == nil {
				_ = acc.Metadata.Merge(up)
			}
		}
		for _, sp := range snap.Message.Parts {
			if sp.ToolCallID == "" {
				continue
			}
			for i := range acc.Message.Parts {
				ap := &acc.Message.Parts[i]
				if ap.ToolCallID != sp.ToolCallID {
					continue
				}
				up := map[string]json.RawMessage{}
				if ap.State != sp.State && !stateRegresses(ap.State, sp.State) {
					up["state"], _ = json.Marshal(sp.State)
					if len(sp.Output) > 0 {
						up["output"] = sp.Output
					}
					if sp.ErrorText != "" {
						up["errorText"], _ = json.Marshal(sp.ErrorText)
					}
				}
				var si map[string]any
				if len(sp.Input) > 0 && json.Unmarshal(sp.Input, &si) == nil && si != nil {
					old := map[string]any{}
					if len(ap.Input) > 0 {
						_ = json.Unmarshal(ap.Input, &old)
					}
					for k, v := range si {
						old[k] = v
					}
					up["input"], _ = json.Marshal(old)
				}
				if len(up) > 0 {
					_ = ap.Merge(up)
				}
				break
			}
		}
	} else {
		// Replace, but keep live stdout/stderr tails the DB row may lack,
		// and a finished tool finished: an older copy never runs it again.
		live := map[string]*Part{}
		for i := range acc.Message.Parts {
			if p := &acc.Message.Parts[i]; p.ToolCallID != "" {
				live[p.ToolCallID] = p
			}
		}
		for i := range snap.Message.Parts {
			p := &snap.Message.Parts[i]
			old, ok := live[p.ToolCallID]
			if !ok || p.ToolCallID == "" {
				continue
			}
			if old.Stream != nil && p.Stream == nil {
				p.Stream = old.Stream
			}
			if stateRegresses(old.State, p.State) {
				up := map[string]json.RawMessage{}
				up["state"], _ = json.Marshal(old.State)
				if len(old.Output) > 0 {
					up["output"] = old.Output
				}
				if old.ErrorText != "" {
					up["errorText"], _ = json.Marshal(old.ErrorText)
				}
				_ = p.Merge(up)
			}
		}
		a.Msg = snap
	}
	a.pending = map[int64]Delta{}
}

// Finalize marks every still-streaming text/reasoning part done (turn end).
func (a *Accumulator) Finalize() {
	for i := range a.Msg.Message.Parts {
		if a.Msg.Message.Parts[i].State == "streaming" {
			a.Msg.Message.Parts[i].State = "done"
		}
	}
}

// stateRegresses: a snapshot older than the stream would put a finished tool
// back to running (Discord: tangcuyu, rows stuck on "Reading").
func stateRegresses(from, to string) bool {
	return terminalToolState(from) && !terminalToolState(to)
}

func terminalToolState(s string) bool {
	return s == "output-available" || s == "output-error" || s == "output-denied"
}
