package google

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// SkipThoughtSignatureValidator is the documented sentinel injected for
// Gemini 3 function calls replayed without a thought signature.
const SkipThoughtSignatureValidator = "skip_thought_signature_validator"

var dataURLRe = regexp.MustCompile(`(?s)^data:([^;,]+);base64,(.+)$`)

type convertOptions struct {
	isGemmaModel                  bool
	isGemini3Model                bool
	onWarning                     func(provider.Warning)
	providerOptionsNames          []string
	supportsFunctionResponseParts bool
}

func base64Text(s string) string { return providerutils.ConvertBytesToBase64([]byte(s)) }

func fullMediaType(mediaType string, data provider.FileData) (string, error) {
	return providerutils.ResolveFullMediaType(provider.Part{Type: provider.PartFile, MediaType: mediaType, Data: data})
}

func appendToolResultParts(parts *[]any, toolName string, value []provider.ToolResultContent, toolCallID string) error {
	var responseParts []any
	var texts []string
	for _, c := range value {
		switch c.Type {
		case "text":
			texts = append(texts, c.Text)
		case "file":
			switch c.Data.Type {
			case "data":
				mt, err := fullMediaType(c.MediaType, c.Data)
				if err != nil {
					return err
				}
				responseParts = append(responseParts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", mt, "data", c.Data.Data)))
			case "url":
				if m := dataURLRe.FindStringSubmatch(c.Data.URL); m != nil {
					responseParts = append(responseParts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", m[1], "data", m[2])))
				} else {
					texts = append(texts, jsjson.MarshalString(c))
				}
			default:
				texts = append(texts, jsjson.MarshalString(c))
			}
		default:
			texts = append(texts, jsjson.MarshalString(c))
		}
	}
	content := "Tool executed successfully."
	if len(texts) > 0 {
		content = strings.Join(texts, "\n")
	}
	fr := jsjson.Obj("id", toolCallID, "name", toolName, "response", jsjson.Obj("name", toolName, "content", content))
	if len(responseParts) > 0 {
		fr.Set("parts", responseParts)
	}
	*parts = append(*parts, jsjson.Obj("functionResponse", fr))
	return nil
}

func appendLegacyToolResultParts(parts *[]any, toolName string, value []provider.ToolResultContent, toolCallID string) error {
	for _, c := range value {
		switch c.Type {
		case "text":
			*parts = append(*parts, jsjson.Obj("functionResponse", jsjson.Obj(
				"id", toolCallID, "name", toolName,
				"response", jsjson.Obj("name", toolName, "content", c.Text))))
		case "file":
			if c.Data.Type == "data" {
				mt, err := fullMediaType(c.MediaType, c.Data)
				if err != nil {
					return err
				}
				kind := "file"
				if providerutils.TopLevelMediaType(c.MediaType) == "image" {
					kind = "image"
				}
				*parts = append(*parts,
					jsjson.Obj("inlineData", jsjson.Obj("mimeType", mt, "data", c.Data.Data)),
					jsjson.Obj("text", "Tool executed successfully and returned this "+kind+" as a response"))
			} else {
				*parts = append(*parts, jsjson.Obj("text", jsjson.MarshalString(c)))
			}
		default:
			*parts = append(*parts, jsjson.Obj("text", jsjson.MarshalString(c)))
		}
	}
	return nil
}

// jsString mirrors String(v) for decoded JSON values.
func jsString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return jsjson.FormatNumber(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case *jsjson.Object:
		return "[object Object]"
	}
	return fmt.Sprint(v)
}

func optString(o *jsjson.Object, k string) any {
	if o == nil {
		return jsjson.Undefined
	}
	v, ok := o.Get(k)
	if !ok || v == nil {
		return jsjson.Undefined
	}
	return jsString(v)
}

func unsupported(f string) error { return provider.NewUnsupportedFunctionalityError(f, "") }

func toolOutputResponse(out *provider.ToolResultOutput) any {
	if out != nil && out.Type == "json" {
		if out.Value == nil {
			return nil
		}
		return out.Value
	}
	return jsjson.NewObject()
}

// convertToGoogleMessages mirrors convert-to-google-messages.ts. The
// systemInstruction is jsjson.Undefined when absent.
func convertToGoogleMessages(prompt provider.Prompt, o convertOptions) (any, []any, error) {
	var systemParts []any
	var systemTexts []string
	type content struct {
		role  string
		parts []any
	}
	var contents []*content
	systemAllowed := true
	names := o.providerOptionsNames
	if len(names) == 0 {
		names = []string{"google"}
	}
	isVertexLike := true
	for _, n := range names {
		if n == "google" {
			isVertexLike = false
		}
	}
	var missingSig []string
	readOpts := func(po provider.ProviderOptions) *jsjson.Object {
		for _, n := range names {
			if v := po.Get(n); v != nil {
				return v
			}
		}
		if isVertexLike {
			return po.Get("google")
		}
		if v := po.Get("googleVertex"); v != nil {
			return v
		}
		return po.Get("vertex")
	}

	for _, m := range prompt {
		switch m.Role {
		case provider.RoleSystem:
			if !systemAllowed {
				return nil, nil, unsupported("system messages are only supported at the beginning of the conversation")
			}
			systemParts = append(systemParts, jsjson.Obj("text", m.System))
			systemTexts = append(systemTexts, m.System)
		case provider.RoleUser:
			systemAllowed = false
			parts := []any{}
			for _, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					parts = append(parts, jsjson.Obj("text", p.Text))
				case provider.PartFile:
					switch p.Data.Type {
					case "url":
						mt, err := providerutils.ResolveFullMediaType(p)
						if err != nil {
							return nil, nil, err
						}
						parts = append(parts, jsjson.Obj("fileData", jsjson.Obj("mimeType", mt, "fileUri", p.Data.URL)))
					case "reference":
						if isVertexLike {
							return nil, nil, unsupported("file parts with provider references")
						}
						mt, err := providerutils.ResolveFullMediaType(p)
						if err != nil {
							return nil, nil, err
						}
						uri, err := providerutils.ResolveProviderReference(p.Data.Reference, "google")
						if err != nil {
							return nil, nil, err
						}
						parts = append(parts, jsjson.Obj("fileData", jsjson.Obj("mimeType", mt, "fileUri", uri)))
					case "text":
						mt := "text/plain"
						if providerutils.IsFullMediaType(p.MediaType) {
							mt = p.MediaType
						}
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", mt, "data", base64Text(p.Data.Text))))
					case "data":
						mt, err := providerutils.ResolveFullMediaType(p)
						if err != nil {
							return nil, nil, err
						}
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", mt, "data", p.Data.Data)))
					}
				}
			}
			contents = append(contents, &content{"user", parts})
		case provider.RoleAssistant:
			systemAllowed = false
			parts := []any{}
			for _, p := range m.Content {
				po := readOpts(p.ProviderOptions)
				sig := optString(po, "thoughtSignature")
				thoughtTrue := func() any {
					if po != nil && isTrue(po, "thought") {
						return true
					}
					return jsjson.Undefined
				}
				switch p.Type {
				case provider.PartText:
					if p.Text != "" {
						parts = append(parts, jsjson.Obj("text", p.Text, "thoughtSignature", sig))
					}
				case provider.PartReasoning:
					if p.Text != "" {
						parts = append(parts, jsjson.Obj("text", p.Text, "thought", true, "thoughtSignature", sig))
					}
				case provider.PartReasoningFile:
					switch p.Data.Type {
					case "url":
						m := dataURLRe.FindStringSubmatch(p.Data.URL)
						if m == nil {
							return nil, nil, unsupported("File data URLs in assistant messages are not supported")
						}
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", m[1], "data", m[2]), "thought", true, "thoughtSignature", sig))
					case "data":
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", p.MediaType, "data", p.Data.Data), "thought", true, "thoughtSignature", sig))
					}
				case provider.PartFile:
					switch p.Data.Type {
					case "url":
						// A base64 data: URL (an image the assistant made, kept
						// in the thread) goes as inline bytes; only a remote URL,
						// which Gemini cannot take in a model turn, is refused.
						m := dataURLRe.FindStringSubmatch(p.Data.URL)
						if m == nil {
							return nil, nil, unsupported("File data URLs in assistant messages are not supported")
						}
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", m[1], "data", m[2]), "thought", thoughtTrue(), "thoughtSignature", sig))
					case "reference":
						if isVertexLike {
							return nil, nil, unsupported("file parts with provider references")
						}
						uri, err := providerutils.ResolveProviderReference(p.Data.Reference, "google")
						if err != nil {
							return nil, nil, err
						}
						parts = append(parts, jsjson.Obj("fileData", jsjson.Obj("mimeType", p.MediaType, "fileUri", uri), "thought", thoughtTrue(), "thoughtSignature", sig))
					case "text":
						mt := "text/plain"
						if providerutils.IsFullMediaType(p.MediaType) {
							mt = p.MediaType
						}
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", mt, "data", base64Text(p.Data.Text)), "thought", thoughtTrue(), "thoughtSignature", sig))
					case "data":
						parts = append(parts, jsjson.Obj("inlineData", jsjson.Obj("mimeType", p.MediaType, "data", p.Data.Data), "thought", thoughtTrue(), "thoughtSignature", sig))
					}
				case provider.PartToolCall:
					serverID := optString(po, "serverToolCallId")
					serverType := optString(po, "serverToolType")
					effSig := sig
					if jsjson.IsUndefined(effSig) && o.isGemini3Model {
						missingSig = append(missingSig, p.ToolName)
						effSig = SkipThoughtSignatureValidator
					}
					if s1, ok := serverID.(string); ok && s1 != "" {
						if s2, ok := serverType.(string); ok && s2 != "" {
							args := p.Input
							if s, ok := args.(string); ok {
								v, err := jsjson.DecodeString(s)
								if err != nil {
									return nil, nil, &provider.JSONParseError{Text: s, Cause: err}
								}
								args = v
							}
							parts = append(parts, jsjson.Obj("toolCall", jsjson.Obj("toolType", s2, "args", jsInput(args), "id", s1), "thoughtSignature", effSig))
							continue
						}
					}
					parts = append(parts, jsjson.Obj("functionCall", jsjson.Obj("id", p.ToolCallID, "name", p.ToolName, "args", jsInput(p.Input)), "thoughtSignature", effSig))
				case provider.PartToolResult:
					serverID := optString(po, "serverToolCallId")
					serverType := optString(po, "serverToolType")
					if s1, ok := serverID.(string); ok && s1 != "" {
						if s2, ok := serverType.(string); ok && s2 != "" {
							parts = append(parts, jsjson.Obj("toolResponse", jsjson.Obj("toolType", s2, "response", toolOutputResponse(p.Output), "id", s1), "thoughtSignature", sig))
						}
					}
				}
			}
			contents = append(contents, &content{"model", parts})
		case provider.RoleTool:
			systemAllowed = false
			parts := []any{}
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse {
					continue
				}
				po := readOpts(p.ProviderOptions)
				serverID := optString(po, "serverToolCallId")
				serverType := optString(po, "serverToolType")
				if s1, ok := serverID.(string); ok && s1 != "" {
					if s2, ok := serverType.(string); ok && s2 != "" && len(contents) > 0 {
						last := contents[len(contents)-1]
						if last.role == "model" {
							last.parts = append(last.parts, jsjson.Obj("toolResponse", jsjson.Obj("toolType", s2, "response", toolOutputResponse(p.Output), "id", s1), "thoughtSignature", optString(po, "thoughtSignature")))
							continue
						}
					}
				}
				out := p.Output
				if out == nil {
					out = &provider.ToolResultOutput{Type: "json"}
				}
				if out.Type == "content" {
					var err error
					if o.supportsFunctionResponseParts {
						err = appendToolResultParts(&parts, p.ToolName, out.Content, p.ToolCallID)
					} else {
						err = appendLegacyToolResultParts(&parts, p.ToolName, out.Content, p.ToolCallID)
					}
					if err != nil {
						return nil, nil, err
					}
					continue
				}
				var c any
				if out.Type == "execution-denied" {
					c = "Tool call execution denied."
					if out.Reason != nil {
						c = *out.Reason
					}
				} else {
					c = out.Value
				}
				parts = append(parts, jsjson.Obj("functionResponse", jsjson.Obj(
					"id", p.ToolCallID, "name", p.ToolName,
					"response", jsjson.Obj("name", p.ToolName, "content", c))))
			}
			contents = append(contents, &content{"user", parts})
		}
	}
	if o.isGemmaModel && len(systemParts) > 0 && len(contents) > 0 && contents[0].role == "user" {
		contents[0].parts = append([]any{jsjson.Obj("text", strings.Join(systemTexts, "\n\n")+"\n\n")}, contents[0].parts...)
	}
	if len(missingSig) > 0 && o.onWarning != nil {
		seen := map[string]bool{}
		var uniq []string
		for _, n := range missingSig {
			if !seen[n] {
				seen[n] = true
				uniq = append(uniq, "`"+n+"`")
			}
		}
		o.onWarning(provider.Warning{Type: "other", Message: fmt.Sprintf("Replayed %d `functionCall` part(s) "+
			"for a Gemini 3 model without a `thoughtSignature` "+
			"(tools: %s). "+
			"Injected the documented `skip_thought_signature_validator` sentinel "+
			"to keep the request from failing with HTTP 400. "+
			"The likely cause is application code that drops "+
			"`providerOptions.google.thoughtSignature` when persisting or "+
			"serializing assistant tool-call messages. "+
			"See https://ai.google.dev/gemini-api/docs/thought-signatures.", len(missingSig), strings.Join(uniq, ", "))})
	}
	out := make([]any, len(contents))
	for i, c := range contents {
		out[i] = jsjson.Obj("role", c.role, "parts", c.parts)
	}
	var sys any = jsjson.Undefined
	if len(systemParts) > 0 && !o.isGemmaModel {
		sys = jsjson.Obj("parts", systemParts)
	}
	return sys, out, nil
}

// jsInput renders a decoded value; nil stays null.
func jsInput(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}
