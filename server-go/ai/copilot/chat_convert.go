package copilot

import (
	"fmt"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

const toolDenied = "Tool execution denied."

// withMeta is `{...o, ...providerOptions.copilot}`.
func withMeta(o *jsjson.Object, po provider.ProviderOptions) *jsjson.Object {
	return providerutils.Spread(o, metaObj(po))
}

// convertChatMessages is chat/convert-to-openai-compatible-chat-messages.ts.
func convertChatMessages(prompt provider.Prompt) ([]any, error) {
	msgs := []any{}
	for _, m := range prompt {
		switch m.Role {
		case provider.RoleSystem:
			msgs = append(msgs, withMeta(providerutils.ObjU("role", "system", "content", m.System), m.ProviderOptions))
		case provider.RoleUser:
			if len(m.Content) == 1 && m.Content[0].Type == provider.PartText {
				msgs = append(msgs, withMeta(providerutils.ObjU("role", "user", "content", m.Content[0].Text), m.Content[0].ProviderOptions))
				continue
			}
			parts := make([]any, 0, len(m.Content))
			for _, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					parts = append(parts, withMeta(providerutils.ObjU("type", "text", "text", p.Text), p.ProviderOptions))
				case provider.PartFile:
					if !strings.HasPrefix(p.MediaType, "image/") {
						return nil, provider.NewUnsupportedFunctionalityError("file part media type "+p.MediaType, "")
					}
					mt := p.MediaType
					if mt == "image/*" {
						mt = "image/jpeg"
					}
					data, isURL, err := unwrapFilePartData(p.Data)
					if err != nil {
						return nil, err
					}
					u := data
					if !isURL {
						u = "data:" + mt + ";base64," + toBareBase64(data)
					}
					parts = append(parts, withMeta(providerutils.ObjU("type", "image_url", "image_url", jsjson.Obj("url", u)), p.ProviderOptions))
				default:
					parts = append(parts, nil)
				}
			}
			msgs = append(msgs, withMeta(providerutils.ObjU("role", "user", "content", parts), m.ProviderOptions))
		case provider.RoleAssistant:
			text, reasoningText := "", ""
			var opaque any
			var calls []any
			for _, p := range m.Content {
				if o := metaObj(p.ProviderOptions); o != nil && !truthy(opaque) {
					if v, ok := o.Get("reasoningOpaque"); ok && truthy(v) {
						opaque = v
					}
				}
				switch p.Type {
				case provider.PartText:
					text += p.Text
				case provider.PartReasoning:
					if p.Text != "" {
						reasoningText = p.Text
					}
				case provider.PartToolCall:
					calls = append(calls, withMeta(providerutils.ObjU("id", p.ToolCallID, "type", "function",
						"function", providerutils.ObjU("name", p.ToolName, "arguments", stringifyInput(p.Input))), p.ProviderOptions))
				}
			}
			var content any = text
			if text == "" {
				content = nil
			}
			var toolCalls, rt, ro any = jsjson.Undefined, jsjson.Undefined, jsjson.Undefined
			if len(calls) > 0 {
				toolCalls = calls
			}
			if truthy(opaque) {
				ro = opaque
				// reasoning_text: reasoningOpaque ? reasoningText : undefined
				if reasoningText != "" {
					rt = reasoningText
				}
			}
			msgs = append(msgs, withMeta(providerutils.ObjU("role", "assistant", "content", content, "tool_calls", toolCalls,
				"reasoning_text", rt, "reasoning_opaque", ro), m.ProviderOptions))
		case provider.RoleTool:
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse {
					continue
				}
				msgs = append(msgs, withMeta(providerutils.ObjU("role", "tool", "tool_call_id", p.ToolCallID,
					"content", openaicompat.ToolOutputContent(p.Output, toolDenied)), p.ProviderOptions))
			}
		default:
			return nil, fmt.Errorf("Unsupported role: %s", m.Role)
		}
	}
	return msgs, nil
}

// stringifyInput is JSON.stringify(part.input) (undefined input drops the
// key).
func stringifyInput(v any) any {
	if jsjson.IsUndefined(v) {
		return jsjson.Undefined
	}
	return jsStringify(v)
}
