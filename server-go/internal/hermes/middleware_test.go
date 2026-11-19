package hermes

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// TestMiddlewareCorpus checks transformParams and the stream pipeline
// against the real hermesToolMiddleware (testdata/gen-middleware.mjs).
func TestMiddlewareCorpus(t *testing.T) {
	raw, err := os.ReadFile("testdata/middleware-corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsjson.DecodeString(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.([]any) {
		c := c.(*jsjson.Object)
		name := c.GetString("name")
		t.Run(name, func(t *testing.T) {
			params := provider.CallOptions{Tools: corpusTools(t, get(c, "tools"))}
			if tc, ok := get(c, "toolChoice").(*jsjson.Object); ok {
				ty := tc.GetString("type")
				params.ToolChoice = &provider.ToolChoice{Type: ty}
			}
			for _, m := range get(c, "prompt").([]any) {
				params.Prompt = append(params.Prompt, corpusMessage(t, m.(*jsjson.Object)))
			}
			transformed := transformParams(params)
			if len(transformed.Tools) != 0 || transformed.ToolChoice != nil {
				t.Errorf("tools %d, toolChoice %v left on the call", len(transformed.Tools), transformed.ToolChoice)
			}
			var gotPrompt []any
			for _, m := range transformed.Prompt {
				gotPrompt = append(gotPrompt, promptMessageJSON(m))
			}
			assertSameJSON(t, "prompt", gotPrompt, get(c, "outPrompt"))

			var in []provider.StreamPart
			for _, p := range get(c, "parts").([]any) {
				in = append(in, corpusStreamPart(p.(*jsjson.Object)))
			}
			var got []provider.StreamPart
			if params.ToolChoice != nil && params.ToolChoice.Type == "none" {
				got = in
			} else {
				src := func(yield func(provider.StreamPart) bool) {
					for _, p := range in {
						if !yield(p) {
							return
						}
					}
				}
				for p := range transformStream(src, decodeTools(params.Tools), droppedProviderToolWarnings(params.Tools)) {
					got = append(got, p)
				}
			}
			assertSameJSON(t, "parts", maskedPartsJSON(got), get(c, "outParts"))
		})
	}
}

func get(o *jsjson.Object, k string) any {
	v, _ := o.Get(k)
	return v
}

func str(o *jsjson.Object, k string) string { return o.GetString(k) }

func optStr(o *jsjson.Object, k string) (string, bool) {
	s, ok := get(o, k).(string)
	return s, ok
}

func corpusTools(t *testing.T, v any) []provider.Tool {
	var out []provider.Tool
	for _, x := range v.([]any) {
		o := x.(*jsjson.Object)
		tool := provider.Tool{Type: str(o, "type"), Name: str(o, "name"), ID: str(o, "id")}
		if d, ok := optStr(o, "description"); ok {
			tool.Description = &d
		}
		if s, ok := o.Get("inputSchema"); ok {
			tool.InputSchema = s
		}
		if exs, ok := get(o, "inputExamples").([]any); ok {
			for _, e := range exs {
				in, ok := e.(*jsjson.Object).Get("input")
				if !ok {
					in = jsjson.Undefined
				}
				tool.InputExamples = append(tool.InputExamples, provider.ToolExample{Input: in})
			}
		}
		out = append(out, tool)
	}
	return out
}

func corpusFileData(o *jsjson.Object) provider.FileData {
	fd := provider.FileData{Type: str(o, "type"), Data: str(o, "data"), URL: str(o, "url"), Text: str(o, "text")}
	if ref, ok := get(o, "reference").(*jsjson.Object); ok {
		fd.Reference = map[string]string{}
		for _, k := range ref.Keys() {
			fd.Reference[k] = str(ref, k)
		}
	}
	return fd
}

func corpusMessage(t *testing.T, o *jsjson.Object) provider.Message {
	m := provider.Message{Role: str(o, "role")}
	if m.Role == provider.RoleSystem {
		m.System = str(o, "content")
		return m
	}
	for _, x := range get(o, "content").([]any) {
		p := x.(*jsjson.Object)
		part := provider.Part{Type: str(p, "type"), Text: str(p, "text"), MediaType: str(p, "mediaType"), Filename: str(p, "filename"),
			ToolCallID: str(p, "toolCallId"), ToolName: str(p, "toolName"), ApprovalID: str(p, "approvalId")}
		if d, ok := get(p, "data").(*jsjson.Object); ok {
			part.Data = corpusFileData(d)
		}
		if in, ok := p.Get("input"); ok {
			part.Input = in
		}
		if a, ok := get(p, "approved").(bool); ok {
			part.Approved = a
		}
		if r, ok := optStr(p, "reason"); ok {
			part.Reason = &r
		}
		if out, ok := get(p, "output").(*jsjson.Object); ok {
			o := &provider.ToolResultOutput{Type: str(out, "type")}
			if r, ok := optStr(out, "reason"); ok {
				o.Reason = &r
			}
			if o.Type == "content" {
				for _, y := range get(out, "value").([]any) {
					cp := y.(*jsjson.Object)
					rc := provider.ToolResultContent{Type: str(cp, "type"), Text: str(cp, "text"), MediaType: str(cp, "mediaType"), Filename: str(cp, "filename"), Kind: str(cp, "kind")}
					if d, ok := get(cp, "data").(*jsjson.Object); ok {
						rc.Data = corpusFileData(d)
					}
					o.Content = append(o.Content, rc)
				}
			} else if v, ok := out.Get("value"); ok {
				o.Value = v
			}
			part.Output = o
		}
		m.Content = append(m.Content, part)
	}
	return m
}

func corpusStreamPart(o *jsjson.Object) provider.StreamPart {
	p := provider.StreamPart{Type: str(o, "type"), ID: str(o, "id"), Delta: str(o, "delta"), ToolCallID: str(o, "toolCallId"),
		ToolName: str(o, "toolName"), Input: str(o, "input")}
	if fr, ok := get(o, "finishReason").(*jsjson.Object); ok {
		p.FinishReason = &provider.FinishReason{Unified: str(fr, "unified"), Raw: str(fr, "raw")}
	}
	if p.Type == provider.StreamStreamStart {
		p.Warnings = []provider.Warning{}
	}
	return p
}

func fileDataJSON(fd provider.FileData) map[string]any {
	m := map[string]any{"type": fd.Type}
	switch fd.Type {
	case "data":
		m["data"] = fd.Data
	case "url":
		m["url"] = fd.URL
	case "reference":
		m["reference"] = fd.Reference
	case "text":
		m["text"] = fd.Text
	}
	return m
}

func promptMessageJSON(m provider.Message) any {
	if m.Role == provider.RoleSystem {
		return map[string]any{"role": m.Role, "content": m.System}
	}
	content := []any{}
	for _, p := range m.Content {
		pm := map[string]any{"type": p.Type}
		switch p.Type {
		case provider.PartText, provider.PartReasoning:
			pm["text"] = p.Text
		case provider.PartFile:
			pm["data"] = fileDataJSON(p.Data)
			pm["mediaType"] = p.MediaType
			if p.Filename != "" {
				pm["filename"] = p.Filename
			}
		default:
			pm["unexpected"] = fmt.Sprintf("%+v", p)
		}
		content = append(content, pm)
	}
	return map[string]any{"role": m.Role, "content": content}
}

func maskedPartsJSON(parts []provider.StreamPart) []any {
	ids := map[string]string{}
	mask := func(s string) string {
		if _, ok := ids[s]; !ok {
			ids[s] = fmt.Sprintf("id%d", len(ids)+1)
		}
		return ids[s]
	}
	out := []any{}
	for _, p := range parts {
		m := map[string]any{"type": p.Type}
		if p.ID != "" {
			m["id"] = mask(p.ID)
		}
		switch p.Type {
		case provider.StreamTextDelta, provider.StreamToolInputDelta, "reasoning-delta":
			m["delta"] = p.Delta
		case provider.StreamToolInputStart:
			m["toolName"] = p.ToolName
		case provider.StreamToolCall:
			m["toolCallId"] = mask(p.ToolCallID)
			m["toolName"] = p.ToolName
			m["input"] = p.Input
		case provider.StreamStreamStart:
			ws := []any{}
			for _, w := range p.Warnings {
				ws = append(ws, map[string]any{"type": w.Type, "feature": w.Feature, "details": w.Details})
			}
			m["warnings"] = ws
		case provider.StreamFinish:
			fr := map[string]any{"unified": p.FinishReason.Unified}
			if p.FinishReason.Raw != "" {
				fr["raw"] = p.FinishReason.Raw
			}
			m["finishReason"] = fr
		}
		out = append(out, m)
	}
	return out
}

func assertSameJSON(t *testing.T, what string, got, want any) {
	t.Helper()
	gb, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	wb, err := jsjson.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	if err := json.Unmarshal(gb, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wb, &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s differ:\n got  %s\n want %s", what, gb, wb)
	}
}
