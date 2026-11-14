package ai

import (
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/ai/provider"
)

// ConvertToModelMessagesOptions configures ConvertToModelMessages.
type ConvertToModelMessagesOptions struct {
	Tools *ToolSet
	// IgnoreIncompleteToolCalls drops tool parts in input-streaming or
	// input-available state.
	IgnoreIncompleteToolCalls bool
	// ConvertDataPart turns a data part into a text or file model part;
	// nil (or a nil result) drops it.
	ConvertDataPart func(part UIMessagePart) *ModelPart
}

// plainJS maps a UI-layer value to a plain Go value (undefined and null
// both become nil), for callbacks that take `unknown`.
func plainJS(v any) any {
	if IsJSNull(v) {
		return nil
	}
	return v
}

// newURLString is `new URL(s)` serialized (href). It covers the WHATWG
// normalizations that matter for file parts: lower-case scheme and host,
// and "/" for an empty http(s) path.
func newURLString(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme == "" {
		return "", &TypeError{Message: "Invalid URL"}
	}
	u.Scheme = strings.ToLower(u.Scheme)
	switch u.Scheme {
	case "http", "https", "ws", "wss", "ftp", "file":
		if u.Host == "" && u.Scheme != "file" {
			return "", &TypeError{Message: "Invalid URL"}
		}
		u.Host = strings.ToLower(u.Host)
		if u.Path == "" && u.RawPath == "" && u.Opaque == "" {
			u.Path = "/"
		}
		return u.String(), nil
	}
	// opaque schemes (data:, blob:, ...) keep their text.
	return u.Scheme + s[len(u.Scheme):], nil
}

func uiFilePart(p *UIMessagePart) (ModelPart, error) {
	mp := ModelPart{Type: "file", MediaType: p.MediaType, ProviderOptions: p.ProviderMetadata}
	if p.Filename != nil {
		mp.Filename = *p.Filename
	}
	if p.ProviderReference != nil {
		mp.Data = provider.FileData{Type: "reference", Reference: p.ProviderReference}
	} else {
		u, err := newURLString(p.URL)
		if err != nil {
			return ModelPart{}, err
		}
		mp.Data = provider.FileData{Type: "url", URL: u}
	}
	return mp, nil
}

// ConvertToModelMessages mirrors convertToModelMessages (UI messages ->
// model messages). Message ids are ignored.
func ConvertToModelMessages(messages []UIMessage, opts *ConvertToModelMessagesOptions) ([]ModelMessage, error) {
	if opts == nil {
		opts = &ConvertToModelMessagesOptions{}
	}
	out := []ModelMessage{}
	for _, msg := range messages {
		parts := msg.Parts
		if opts.IgnoreIncompleteToolCalls {
			parts = nil
			for _, p := range msg.Parts {
				if p.IsToolUIPart() && (p.State == ToolStateInputStreaming || p.State == ToolStateInputAvailable) {
					continue
				}
				parts = append(parts, p)
			}
		}
		switch msg.Role {
		case "system":
			var sb strings.Builder
			var po provider.ProviderOptions
			for _, p := range parts {
				if p.Type != "text" {
					continue
				}
				sb.WriteString(p.Text)
				if p.ProviderMetadata != nil {
					if po == nil {
						po = provider.ProviderOptions{}
					}
					for k, v := range p.ProviderMetadata {
						po[k] = v
					}
				}
			}
			out = append(out, ModelMessage{Role: "system", Content: sb.String(), ProviderOptions: po})
		case "user":
			content := []ModelPart{}
			for i := range parts {
				p := &parts[i]
				switch {
				case p.Type == "text":
					content = append(content, ModelPart{Type: "text", Text: p.Text, ProviderOptions: p.ProviderMetadata})
				case p.Type == "file":
					mp, err := uiFilePart(p)
					if err != nil {
						return nil, err
					}
					content = append(content, mp)
				case p.IsDataUIPart():
					if opts.ConvertDataPart != nil {
						if mp := opts.ConvertDataPart(*p); mp != nil {
							content = append(content, *mp)
						}
					}
				}
			}
			out = append(out, ModelMessage{Role: "user", Parts: content})
		case "assistant":
			var block []*UIMessagePart
			processBlock := func() error {
				if len(block) == 0 {
					return nil
				}
				msgs, err := convertAssistantBlock(block, opts)
				if err != nil {
					return err
				}
				out = append(out, msgs...)
				block = nil
				return nil
			}
			for i := range parts {
				p := &parts[i]
				switch {
				case p.Type == "custom" || p.Type == "text" || p.Type == "reasoning" || p.Type == "reasoning-file" ||
					p.Type == "file" || p.IsToolUIPart() || p.IsDataUIPart():
					block = append(block, p)
				case p.Type == "step-start":
					if err := processBlock(); err != nil {
						return nil, err
					}
				}
			}
			if err := processBlock(); err != nil {
				return nil, err
			}
		default:
			return nil, MessageConversionError("Unsupported role: " + msg.Role)
		}
	}
	return out, nil
}

func convertAssistantBlock(block []*UIMessagePart, opts *ConvertToModelMessagesOptions) ([]ModelMessage, error) {
	var out []ModelMessage
	content := []ModelPart{}
	for _, p := range block {
		switch {
		case p.Type == "text":
			content = append(content, ModelPart{Type: "text", Text: p.Text, ProviderOptions: p.ProviderMetadata})
		case p.Type == "custom":
			content = append(content, ModelPart{Type: "custom", Kind: p.Kind, ProviderOptions: p.ProviderMetadata})
		case p.Type == "file":
			mp, err := uiFilePart(p)
			if err != nil {
				return nil, err
			}
			content = append(content, mp)
		case p.Type == "reasoning-file":
			u, err := newURLString(p.URL)
			if err != nil {
				return nil, err
			}
			content = append(content, ModelPart{Type: "reasoning-file", Data: provider.FileData{Type: "url", URL: u},
				MediaType: p.MediaType, ProviderOptions: p.ProviderMetadata})
		case p.Type == "reasoning":
			content = append(content, ModelPart{Type: "reasoning", Text: p.Text, ProviderOptions: p.ProviderMetadata})
		case p.IsToolUIPart():
			if p.State == ToolStateInputStreaming {
				continue
			}
			toolName := p.GetToolName()
			input := p.Input
			if p.State == ToolStateOutputError && isNullish(input) {
				input = p.RawInput
			}
			content = append(content, ModelPart{Type: "tool-call", ToolCallID: p.ToolCallID, ToolName: toolName,
				Input: toJSValue(input), ProviderExecuted: p.ProviderExecuted, ProviderOptions: p.CallProviderMetadata})
			if p.Approval != nil {
				sig := ""
				if p.Approval.Signature != nil {
					sig = *p.Approval.Signature
				}
				content = append(content, ModelPart{Type: "tool-approval-request", ApprovalID: p.Approval.ID,
					ToolCallID: p.ToolCallID, IsAutomatic: p.Approval.IsAutomatic, Signature: sig})
			}
			if provider.IsTrue(p.ProviderExecuted) && (p.State == ToolStateOutputAvailable || p.State == ToolStateOutputError) {
				rpm := p.ResultProviderMetadata
				if rpm == nil {
					rpm = p.CallProviderMetadata
				}
				output, mode := plainJS(p.Output), "none"
				if p.State == ToolStateOutputError {
					output, mode = errorTextValue(p.ErrorText), "json"
				}
				o, err := createToolModelOutput(p.ToolCallID, plainJS(p.Input), output, opts.Tools.Get(toolName), mode)
				if err != nil {
					return nil, err
				}
				content = append(content, ModelPart{Type: "tool-result", ToolCallID: p.ToolCallID, ToolName: toolName,
					Output: &o, ProviderOptions: rpm})
			}
		case p.IsDataUIPart():
			if opts.ConvertDataPart != nil {
				if mp := opts.ConvertDataPart(*p); mp != nil {
					content = append(content, *mp)
				}
			}
		}
	}
	if len(content) > 0 {
		out = append(out, ModelMessage{Role: "assistant", Parts: content})
	}

	tc := []ModelPart{}
	for _, p := range block {
		if !p.IsToolUIPart() {
			continue
		}
		approved := p.Approval != nil && p.Approval.Approved != nil
		if provider.IsTrue(p.ProviderExecuted) && !approved {
			continue
		}
		toolName := p.GetToolName()
		if approved {
			tc = append(tc, ModelPart{Type: "tool-approval-response", ApprovalID: p.Approval.ID,
				Approved: *p.Approval.Approved, Reason: p.Approval.Reason, ProviderExecuted: p.ProviderExecuted})
		}
		if p.State == ToolStateApprovalResponded && approved && !*p.Approval.Approved {
			tc = append(tc, ModelPart{Type: "tool-result", ToolCallID: p.ToolCallID, ToolName: toolName,
				Output: &provider.ToolResultOutput{Type: "execution-denied", Reason: p.Approval.Reason},
				ProviderOptions: p.CallProviderMetadata})
		}
		if provider.IsTrue(p.ProviderExecuted) {
			continue
		}
		switch p.State {
		case ToolStateOutputDenied:
			reason := "Tool call execution denied."
			if p.Approval != nil && p.Approval.Reason != nil {
				reason = *p.Approval.Reason
			}
			tc = append(tc, ModelPart{Type: "tool-result", ToolCallID: p.ToolCallID, ToolName: toolName,
				Output: &provider.ToolResultOutput{Type: "error-text", Value: reason}, ProviderOptions: p.CallProviderMetadata})
		case ToolStateOutputError, ToolStateOutputAvailable:
			output, mode := plainJS(p.Output), "none"
			if p.State == ToolStateOutputError {
				output, mode = errorTextValue(p.ErrorText), "text"
			}
			o, err := createToolModelOutput(p.ToolCallID, plainJS(p.Input), output, opts.Tools.Get(toolName), mode)
			if err != nil {
				return nil, err
			}
			tc = append(tc, ModelPart{Type: "tool-result", ToolCallID: p.ToolCallID, ToolName: toolName,
				Output: &o, ProviderOptions: p.CallProviderMetadata})
		}
	}
	if len(tc) > 0 {
		out = append(out, ModelMessage{Role: "tool", Parts: tc})
	}
	return out, nil
}

func errorTextValue(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
