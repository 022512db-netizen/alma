package copilot

import (
	"fmt"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// optGet is `obj?.key` for a provider-options object (Undefined when absent).
func optGet(o *jsjson.Object, key string) any {
	if o == nil {
		return jsjson.Undefined
	}
	v, ok := o.Get(key)
	if !ok {
		return jsjson.Undefined
	}
	return v
}

// nullish is `v ?? undefined` over a provider-options value.
func nullish(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}

// reasoningOptions is parseProviderOptions({provider:'copilot', schema:
// {itemId, reasoningEncryptedContent}}) for a reasoning part: nil when the
// part has no copilot options.
type reasoningOptions struct {
	itemID           *string
	encryptedContent any // Undefined, nil or string
}

func parseReasoningOptions(po provider.ProviderOptions) (*reasoningOptions, error) {
	o := po.Get("copilot")
	if o == nil {
		return nil, nil
	}
	ro := &reasoningOptions{encryptedContent: jsjson.Undefined}
	for _, k := range []string{"itemId", "reasoningEncryptedContent"} {
		v, ok := o.Get(k)
		if !ok || jsjson.IsUndefined(v) {
			continue
		}
		if v != nil {
			if _, isStr := v.(string); !isStr {
				return nil, provider.InvalidArgumentError("providerOptions", "invalid copilot provider options")
			}
		}
		if k == "itemId" {
			ro.itemID = rstr(v)
		} else {
			ro.encryptedContent = v
		}
	}
	return ro, nil
}

// convertResponsesInput is responses/convert-to-openai-responses-input.ts.
// The copilot fork reads a reasoning part's itemId / encrypted content from
// providerOptions.copilot. No file-id prefixes are configured, so file data
// is never taken for a file id.
func convertResponsesInput(prompt provider.Prompt, systemMode string, store, hasLocalShell bool) ([]any, []provider.Warning, error) {
	input := []any{}
	warnings := []provider.Warning{}
	processedApprovals := map[string]bool{}
	for _, m := range prompt {
		switch m.Role {
		case provider.RoleSystem:
			switch systemMode {
			case "system", "developer":
				input = append(input, jsjson.Obj("role", systemMode, "content", m.System))
			case "remove":
				warnings = append(warnings, provider.Warning{Type: "other", Message: "system messages are removed for this model"})
			}
		case provider.RoleUser:
			parts := make([]any, 0, len(m.Content))
			for i, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					parts = append(parts, jsjson.Obj("type", "input_text", "text", p.Text))
				case provider.PartFile:
					data, isURL, err := unwrapFilePartData(p.Data)
					if err != nil {
						return nil, nil, err
					}
					switch {
					case strings.HasPrefix(p.MediaType, "image/"):
						mt := p.MediaType
						if mt == "image/*" {
							mt = "image/jpeg"
						}
						u := data
						if !isURL {
							u = "data:" + mt + ";base64," + toBareBase64(data)
						}
						parts = append(parts, providerutils.ObjU("type", "input_image", "image_url", u,
							"detail", optGet(p.ProviderOptions.Get("openai"), "imageDetail")))
					case p.MediaType == "application/pdf":
						if isURL {
							parts = append(parts, jsjson.Obj("type", "input_file", "file_url", data))
							continue
						}
						fn := p.Filename
						if fn == "" {
							fn = fmt.Sprintf("part-%d.pdf", i)
						}
						parts = append(parts, jsjson.Obj("type", "input_file", "filename", fn,
							"file_data", "data:application/pdf;base64,"+toBareBase64(data)))
					default:
						return nil, nil, provider.NewUnsupportedFunctionalityError("file part media type "+p.MediaType, "")
					}
				default:
					parts = append(parts, nil)
				}
			}
			input = append(input, jsjson.Obj("role", "user", "content", parts))
		case provider.RoleAssistant:
			reasoning := map[string]*jsjson.Object{}
			for _, p := range m.Content {
				itemID := nullish(optGet(p.ProviderOptions.Get("openai"), "itemId"))
				switch p.Type {
				case provider.PartText:
					// "type" as in ai/openai's (the SDK leaves it out).
					input = append(input, providerutils.ObjU("type", "message", "role", "assistant",
						"content", []any{jsjson.Obj("type", "output_text", "text", p.Text)}, "id", itemID))
				case provider.PartToolCall:
					if p.ProviderExecuted != nil && *p.ProviderExecuted {
						break
					}
					if hasLocalShell && p.ToolName == "local_shell" {
						action := rget(p.Input, "action")
						if robj(action) == nil || rarr(rget(action, "command")) == nil {
							return nil, nil, &provider.TypeValidationError{Value: p.Input}
						}
						input = append(input, providerutils.ObjU("type", "local_shell_call", "call_id", p.ToolCallID, "id", itemID,
							"action", providerutils.ObjU("type", "exec", "command", rget(action, "command"),
								"timeout_ms", undef(rget(action, "timeoutMs")), "user", undef(rget(action, "user")),
								"working_directory", undef(rget(action, "workingDirectory")), "env", undef(rget(action, "env")))))
						break
					}
					input = append(input, providerutils.ObjU("type", "function_call", "call_id", p.ToolCallID,
						"name", p.ToolName, "arguments", jsStringify(p.Input), "id", itemID))
				case provider.PartToolResult:
					if store {
						input = append(input, jsjson.Obj("type", "item_reference", "id", p.ToolCallID))
					} else {
						warnings = append(warnings, provider.Warning{Type: "other",
							Message: "Results for OpenAI tool " + p.ToolName + " are not sent to the API when store is false"})
					}
				case provider.PartReasoning:
					ro, err := parseReasoningOptions(p.ProviderOptions)
					if err != nil {
						return nil, nil, err
					}
					if ro == nil || ro.itemID == nil {
						warnings = append(warnings, provider.Warning{Type: "other",
							Message: "Non-OpenAI reasoning parts are not supported. Skipping reasoning part: " + jsStringify(p) + "."})
						break
					}
					id := *ro.itemID
					existing := reasoning[id]
					if store {
						if existing == nil {
							input = append(input, jsjson.Obj("type", "item_reference", "id", id))
							reasoning[id] = jsjson.Obj("type", "reasoning", "id", id, "summary", []any{})
						}
						break
					}
					summary := []any{}
					if p.Text != "" {
						summary = append(summary, jsjson.Obj("type", "summary_text", "text", p.Text))
					} else if existing != nil {
						warnings = append(warnings, provider.Warning{Type: "other",
							Message: "Cannot append empty reasoning part to existing reasoning sequence. Skipping reasoning part: " + jsStringify(p) + "."})
					}
					if existing == nil {
						msg := providerutils.ObjU("type", "reasoning", "id", id, "encrypted_content", ro.encryptedContent, "summary", summary)
						reasoning[id] = msg
						input = append(input, msg)
					} else {
						s, _ := existing.Get("summary")
						existing.Set("summary", append(rarr(s), summary...))
					}
				}
			}
		case provider.RoleTool:
		parts:
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse {
					if processedApprovals[p.ApprovalID] {
						continue
					}
					processedApprovals[p.ApprovalID] = true
					if store {
						input = append(input, jsjson.Obj("type", "item_reference", "id", p.ApprovalID))
					}
					input = append(input, jsjson.Obj("type", "mcp_approval_response", "approval_request_id", p.ApprovalID, "approve", p.Approved))
					continue
				}
				out := p.Output
				if out != nil && out.Type == "execution-denied" {
					if a := rstr(optGet(out.ProviderOptions.Get("openai"), "approvalId")); a != nil && *a != "" {
						continue
					}
				}
				if hasLocalShell && p.ToolName == "local_shell" && out != nil && out.Type == "json" {
					o := rstr(rget(out.Value, "output"))
					if o == nil {
						return nil, nil, &provider.TypeValidationError{Value: out.Value}
					}
					input = append(input, jsjson.Obj("type", "local_shell_call_output", "call_id", p.ToolCallID, "output", *o))
					break parts
				}
				input = append(input, providerutils.ObjU("type", "function_call_output", "call_id", p.ToolCallID,
					"output", openaicompat.ToolOutputContent(out, toolDenied)))
			}
		default:
			return nil, nil, provider.NewError("Error", "Unsupported role: "+m.Role, nil)
		}
	}
	return input, warnings, nil
}
