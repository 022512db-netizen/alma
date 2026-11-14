package openai

import (
	"fmt"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// chatBreakpoint returns providerOptions.openai.promptCacheBreakpoint (nil
// when absent or null).
func chatBreakpoint(po provider.ProviderOptions) any {
	v, _ := po.Get("openai").Get("promptCacheBreakpoint")
	return v
}

// chatWithBreakpoint appends prompt_cache_breakpoint when bp is set.
func chatWithBreakpoint(o *jsjson.Object, bp any) *jsjson.Object {
	if bp != nil {
		o.Set("prompt_cache_breakpoint", bp)
	}
	return o
}

// convertToChatMessages is convertToOpenAIChatMessages.
func convertToChatMessages(prompt provider.Prompt, systemMessageMode string) ([]any, []provider.Warning, error) {
	messages := []any{}
	var warnings []provider.Warning
	for _, m := range prompt {
		switch m.Role {
		case provider.RoleSystem:
			switch systemMessageMode {
			case "system", "developer":
				var content any = m.System
				if bp := chatBreakpoint(m.ProviderOptions); bp != nil {
					content = []any{jsjson.Obj("type", "text", "text", m.System, "prompt_cache_breakpoint", bp)}
				}
				messages = append(messages, jsjson.Obj("role", systemMessageMode, "content", content))
			case "remove":
				warnings = append(warnings, provider.Warning{Type: "other", Message: "system messages are removed for this model"})
			default:
				return nil, nil, fmt.Errorf("Unsupported system message mode: %s", systemMessageMode)
			}
		case provider.RoleUser:
			if len(m.Content) == 1 && m.Content[0].Type == provider.PartText && chatBreakpoint(m.Content[0].ProviderOptions) == nil {
				messages = append(messages, jsjson.Obj("role", "user", "content", m.Content[0].Text))
				continue
			}
			parts := make([]any, 0, len(m.Content))
			for i, p := range m.Content {
				part, err := convertChatUserPart(p, i)
				if err != nil {
					return nil, nil, err
				}
				parts = append(parts, part)
			}
			messages = append(messages, jsjson.Obj("role", "user", "content", parts))
		case provider.RoleAssistant:
			text := ""
			textParts := []any{}
			hasBreakpoint := false
			toolCalls := []any{}
			for _, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					bp := chatBreakpoint(p.ProviderOptions)
					text += p.Text
					textParts = append(textParts, chatWithBreakpoint(jsjson.Obj("type", "text", "text", p.Text), bp))
					hasBreakpoint = hasBreakpoint || bp != nil
				case provider.PartToolCall:
					var input any = jsjson.NewObject()
					if p.Input != nil {
						input = p.Input
					}
					toolCalls = append(toolCalls, jsjson.Obj(
						"id", p.ToolCallID, "type", "function",
						"function", jsjson.Obj("name", p.ToolName, "arguments", jsjson.MarshalString(input)),
					))
				}
			}
			var content any = text
			switch {
			case hasBreakpoint:
				content = textParts
			case len(toolCalls) > 0 && text == "":
				content = nil
			}
			var tc any = jsjson.Undefined
			if len(toolCalls) > 0 {
				tc = toolCalls
			}
			messages = append(messages, jsjson.Obj("role", "assistant", "content", content, "tool_calls", tc))
		case provider.RoleTool:
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse || p.Output == nil {
					continue
				}
				out := p.Output
				var bp any
				if out.Type == "content" {
					for _, c := range out.Content {
						if b := chatBreakpoint(c.ProviderOptions); b != nil {
							bp = b
							break
						}
					}
				} else {
					bp = chatBreakpoint(out.ProviderOptions)
				}
				if bp == nil {
					bp = chatBreakpoint(p.ProviderOptions)
				}
				var value string
				switch out.Type {
				case "text", "error-text":
					value, _ = out.Value.(string)
				case "execution-denied":
					value = "Tool call execution denied."
					if out.Reason != nil {
						value = *out.Reason
					}
				case "content":
					items := out.Content
					if items == nil {
						items = []provider.ToolResultContent{}
					}
					value = jsjson.MarshalString(items)
				default: // json, error-json
					value = jsjson.MarshalString(out.Value)
				}
				var content any = value
				if bp != nil {
					content = []any{jsjson.Obj("type", "text", "text", value, "prompt_cache_breakpoint", bp)}
				}
				messages = append(messages, jsjson.Obj("role", "tool", "tool_call_id", p.ToolCallID, "content", content))
			}
		default:
			return nil, nil, fmt.Errorf("Unsupported role: %s", m.Role)
		}
	}
	return messages, warnings, nil
}

func convertChatUserPart(p provider.Part, index int) (any, error) {
	bp := chatBreakpoint(p.ProviderOptions)
	switch p.Type {
	case provider.PartText:
		return chatWithBreakpoint(jsjson.Obj("type", "text", "text", p.Text), bp), nil
	case provider.PartFile:
	default:
		return nil, nil // TS maps unknown parts to undefined (null in JSON)
	}
	switch p.Data.Type {
	case "reference":
		id, err := providerutils.ResolveProviderReference(p.Data.Reference, "openai")
		if err != nil {
			return nil, err
		}
		return chatWithBreakpoint(jsjson.Obj("type", "file", "file", jsjson.Obj("file_id", id)), bp), nil
	case "text":
		return nil, provider.NewUnsupportedFunctionalityError("text file parts", "")
	}
	switch providerutils.TopLevelMediaType(p.MediaType) {
	case "image":
		var u string
		if p.Data.Type == "url" {
			u = chatURLString(p.Data.URL)
		} else {
			mt, err := providerutils.ResolveFullMediaType(p)
			if err != nil {
				return nil, err
			}
			u = "data:" + mt + ";base64," + p.Data.Data
		}
		detail, _ := p.ProviderOptions.Get("openai").Get("imageDetail")
		var d any = jsjson.Undefined
		if detail != nil {
			d = detail
		}
		return chatWithBreakpoint(jsjson.Obj("type", "image_url", "image_url", jsjson.Obj("url", u, "detail", d)), bp), nil
	case "audio":
		if p.Data.Type == "url" {
			return nil, provider.NewUnsupportedFunctionalityError("audio file parts with URLs", "")
		}
		mt, err := providerutils.ResolveFullMediaType(p)
		if err != nil {
			return nil, err
		}
		var format string
		switch mt {
		case "audio/wav":
			format = "wav"
		case "audio/mp3", "audio/mpeg":
			format = "mp3"
		default:
			return nil, provider.NewUnsupportedFunctionalityError("audio content parts with media type "+mt, "")
		}
		return chatWithBreakpoint(jsjson.Obj("type", "input_audio", "input_audio", jsjson.Obj("data", p.Data.Data, "format", format)), bp), nil
	}
	mt, err := providerutils.ResolveFullMediaType(p)
	if err != nil {
		return nil, err
	}
	if mt != "application/pdf" {
		return nil, provider.NewUnsupportedFunctionalityError("file part media type "+mt, "")
	}
	if p.Data.Type == "url" {
		return nil, provider.NewUnsupportedFunctionalityError("PDF file parts with URLs", "")
	}
	filename := p.Filename
	if filename == "" {
		filename = fmt.Sprintf("part-%d.pdf", index)
	}
	return chatWithBreakpoint(jsjson.Obj("type", "file", "file", jsjson.Obj(
		"filename", filename, "file_data", "data:application/pdf;base64,"+p.Data.Data,
	)), bp), nil
}

// prepareChatTools is prepareChatTools. Tools/choice are Undefined when
// absent.
func prepareChatTools(tools []provider.Tool, choice *provider.ToolChoice) (any, any, []provider.Warning, error) {
	var warnings []provider.Warning
	if len(tools) == 0 {
		return jsjson.Undefined, jsjson.Undefined, warnings, nil
	}
	out := []any{}
	for _, t := range tools {
		if t.Type != "function" {
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "tool type: " + t.Type})
			continue
		}
		var desc, params, strict any = jsjson.Undefined, jsjson.Undefined, jsjson.Undefined
		if t.Description != nil {
			desc = *t.Description
		}
		if t.InputSchema != nil {
			params = t.InputSchema
		}
		if t.Strict != nil {
			strict = *t.Strict
		}
		out = append(out, jsjson.Obj("type", "function", "function", jsjson.Obj(
			"name", t.Name, "description", desc, "parameters", params, "strict", strict,
		)))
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
