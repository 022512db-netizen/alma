package openaicompat

import (
	"fmt"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

func compatMeta(po provider.ProviderOptions) *jsjson.Object {
	if o := po.Get("openaiCompatible"); o != nil {
		return o
	}
	return nil
}

func audioFormat(mt string) string {
	switch mt {
	case "audio/wav":
		return "wav"
	case "audio/mp3", "audio/mpeg":
		return "mp3"
	}
	return ""
}

// convertMessages is convertToOpenAICompatibleChatMessages.
func convertMessages(prompt provider.Prompt) ([]any, error) {
	msgs := []any{}
	for _, m := range prompt {
		meta := compatMeta(m.ProviderOptions)
		switch m.Role {
		case provider.RoleSystem:
			msgs = append(msgs, providerutils.Spread(providerutils.ObjU("role", "system", "content", m.System), meta))
		case provider.RoleUser:
			if len(m.Content) == 1 && m.Content[0].Type == provider.PartText {
				msgs = append(msgs, providerutils.Spread(providerutils.ObjU("role", "user", "content", m.Content[0].Text), compatMeta(m.Content[0].ProviderOptions)))
				continue
			}
			parts := make([]any, 0, len(m.Content))
			for _, p := range m.Content {
				v, err := convertUserPart(p)
				if err != nil {
					return nil, err
				}
				parts = append(parts, v)
			}
			msgs = append(msgs, providerutils.Spread(providerutils.ObjU("role", "user", "content", parts), meta))
		case provider.RoleAssistant:
			text, reasoning := "", ""
			var calls []any
			for _, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					text += p.Text
				case provider.PartReasoning:
					reasoning += p.Text
				case provider.PartToolCall:
					tc := providerutils.ObjU("id", p.ToolCallID, "type", "function",
						"function", providerutils.ObjU("name", p.ToolName, "arguments", stringify(p.Input)))
					providerutils.Spread(tc, compatMeta(p.ProviderOptions))
					if sig := thoughtSignature(p.ProviderOptions); sig != nil {
						tc.Set("extra_content", jsjson.Obj("google", jsjson.Obj("thought_signature", jsString(sig))))
					}
					calls = append(calls, tc)
				}
			}
			var content any = text
			var toolCalls any = jsjson.Undefined
			if len(calls) > 0 {
				toolCalls = calls
				if text == "" {
					content = nil
				}
			}
			o := providerutils.ObjU("role", "assistant", "content", content)
			if reasoning != "" {
				o.Set("reasoning_content", reasoning)
			}
			o.Set("tool_calls", toolCalls)
			msgs = append(msgs, providerutils.Spread(o, meta))
		case provider.RoleTool:
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse {
					continue
				}
				msgs = append(msgs, providerutils.Spread(providerutils.ObjU("role", "tool", "tool_call_id", p.ToolCallID, "content", ToolOutputContent(p.Output, "Tool call execution denied.")), compatMeta(p.ProviderOptions)))
			}
		default:
			return nil, fmt.Errorf("Unsupported role: %s", m.Role)
		}
	}
	return msgs, nil
}

// stringify is JSON.stringify(v) (Undefined for undefined).
func stringify(v any) any {
	if jsjson.IsUndefined(v) {
		return jsjson.Undefined
	}
	return jsjson.MarshalString(v)
}

// ToolOutputContent maps a tool result output to the message content string.
func ToolOutputContent(out *provider.ToolResultOutput, denied string) any {
	if out == nil {
		return jsjson.Undefined
	}
	switch out.Type {
	case "text", "error-text":
		return out.Value
	case "execution-denied":
		if out.Reason != nil {
			return *out.Reason
		}
		return denied
	case "content":
		items := out.Content
		if items == nil {
			items = []provider.ToolResultContent{}
		}
		return jsjson.MarshalString(items)
	case "json", "error-json":
		return jsjson.MarshalString(out.Value)
	}
	return jsjson.Undefined
}

func thoughtSignature(po provider.ProviderOptions) any {
	g := po.Get("google")
	if g == nil {
		return nil
	}
	v, ok := g.Get("thoughtSignature")
	if !ok || !truthy(v) {
		return nil
	}
	return v
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	}
	return !jsjson.IsUndefined(v)
}

func jsString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return jsjson.MarshalString(v)
}

func convertUserPart(p provider.Part) (any, error) {
	meta := compatMeta(p.ProviderOptions)
	switch p.Type {
	case provider.PartText:
		return providerutils.Spread(providerutils.ObjU("type", "text", "text", p.Text), meta), nil
	case provider.PartFile:
	default:
		return nil, nil
	}
	switch p.Data.Type {
	case "reference":
		return nil, provider.NewUnsupportedFunctionalityError("file parts with provider references", "")
	case "text":
		return nil, provider.NewUnsupportedFunctionalityError("text file parts", "")
	}
	isURL := p.Data.Type == "url"
	switch providerutils.TopLevelMediaType(p.MediaType) {
	case "image":
		var u string
		if isURL {
			u = p.Data.URL
		} else {
			mt, err := providerutils.ResolveFullMediaType(p)
			if err != nil {
				return nil, err
			}
			u = "data:" + mt + ";base64," + p.Data.Data
		}
		return providerutils.Spread(providerutils.ObjU("type", "image_url", "image_url", providerutils.ObjU("url", u)), meta), nil
	case "audio":
		if isURL {
			return nil, provider.NewUnsupportedFunctionalityError("audio file parts with URLs", "")
		}
		mt, err := providerutils.ResolveFullMediaType(p)
		if err != nil {
			return nil, err
		}
		f := audioFormat(mt)
		if f == "" {
			return nil, provider.NewUnsupportedFunctionalityError("audio media type "+mt, "")
		}
		return providerutils.Spread(providerutils.ObjU("type", "input_audio", "input_audio", providerutils.ObjU("data", p.Data.Data, "format", f)), meta), nil
	case "application":
		if isURL {
			return nil, provider.NewUnsupportedFunctionalityError("PDF file parts with URLs", "")
		}
		mt, err := providerutils.ResolveFullMediaType(p)
		if err != nil {
			return nil, err
		}
		if mt != "application/pdf" {
			return nil, provider.NewUnsupportedFunctionalityError("file part media type "+mt, "")
		}
		name := p.Filename
		if name == "" {
			name = "document.pdf"
		}
		return providerutils.Spread(providerutils.ObjU("type", "file", "file", providerutils.ObjU("filename", name, "file_data", "data:application/pdf;base64,"+p.Data.Data)), meta), nil
	case "text":
		var t string
		if isURL {
			t = p.Data.URL
		} else {
			t = string(providerutils.ConvertBase64ToBytes(p.Data.Data))
		}
		return providerutils.Spread(providerutils.ObjU("type", "text", "text", t), meta), nil
	}
	return nil, provider.NewUnsupportedFunctionalityError("file part media type "+p.MediaType, "")
}

// prepareTools is openai-compatible prepareTools.
func prepareTools(tools []provider.Tool, choice *provider.ToolChoice) (any, any, []provider.Warning, error) {
	warnings := []provider.Warning{}
	if len(tools) == 0 {
		return jsjson.Undefined, jsjson.Undefined, warnings, nil
	}
	out := []any{}
	for _, t := range tools {
		if t.Type == "provider" {
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "provider-defined tool " + t.ID})
			continue
		}
		fn := providerutils.ObjU("name", t.Name, "description", providerutils.OrUndef(t.Description), "parameters", undefIfNil(t.InputSchema))
		if t.Strict != nil {
			fn.Set("strict", *t.Strict)
		}
		out = append(out, providerutils.ObjU("type", "function", "function", fn))
	}
	if choice == nil {
		return out, jsjson.Undefined, warnings, nil
	}
	switch choice.Type {
	case "auto", "none", "required":
		return out, choice.Type, warnings, nil
	case "tool":
		return out, jsjson.Obj("type", "function", "function", jsjson.Obj("name", choice.ToolName)), warnings, nil
	}
	return nil, nil, nil, provider.NewUnsupportedFunctionalityError("tool choice type: "+choice.Type, "")
}

func undefIfNil(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}
