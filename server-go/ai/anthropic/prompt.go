package anthropic

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

const maxCacheBreakpoints = 4

// cacheValidator is CacheControlValidator.
type cacheValidator struct {
	count    int
	warnings []provider.Warning
}

func jsTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return t != ""
	case *jsjson.Object:
		return t != nil
	}
	return !jsjson.IsUndefined(v)
}

// get returns the cache_control value (or Undefined).
func (c *cacheValidator) get(po provider.ProviderOptions, typ string, canCache bool) any {
	a := po.Get("anthropic")
	var v any
	if a != nil {
		v, _ = a.Get("cacheControl")
		if v == nil {
			v, _ = a.Get("cache_control")
		}
	}
	if !jsTruthy(v) {
		return jsjson.Undefined
	}
	if !canCache {
		c.warnings = append(c.warnings, provider.Warning{Type: "unsupported", Feature: "cache_control on non-cacheable context",
			Details: "cache_control cannot be set on " + typ + ". It will be ignored."})
		return jsjson.Undefined
	}
	c.count++
	if c.count > maxCacheBreakpoints {
		c.warnings = append(c.warnings, provider.Warning{Type: "unsupported", Feature: "cacheControl breakpoint limit",
			Details: "Maximum 4 cache breakpoints exceeded (found " + strconv.Itoa(c.count) + "). This breakpoint will be ignored."})
		return jsjson.Undefined
	}
	return v
}

// or is `a ?? b()` for cache-control lookups.
func or(a any, b func() any) any {
	if !jsjson.IsUndefined(a) {
		return a
	}
	return b()
}

func undef() any { return jsjson.Undefined }

// toolNameMapping is createToolNameMapping (custom <-> provider names).
type toolNameMapping struct {
	toProvider map[string]string
	toCustom   map[string]string
}

var providerToolNames = map[string]string{
	"anthropic.code_execution_20250522":  "code_execution",
	"anthropic.code_execution_20250825":  "code_execution",
	"anthropic.code_execution_20260120":  "code_execution",
	"anthropic.computer_20241022":        "computer",
	"anthropic.computer_20250124":        "computer",
	"anthropic.text_editor_20241022":     "str_replace_editor",
	"anthropic.text_editor_20250124":     "str_replace_editor",
	"anthropic.text_editor_20250429":     "str_replace_based_edit_tool",
	"anthropic.text_editor_20250728":     "str_replace_based_edit_tool",
	"anthropic.bash_20241022":            "bash",
	"anthropic.bash_20250124":            "bash",
	"anthropic.memory_20250818":          "memory",
	"anthropic.web_search_20250305":      "web_search",
	"anthropic.web_search_20260209":      "web_search",
	"anthropic.web_fetch_20250910":       "web_fetch",
	"anthropic.web_fetch_20260209":       "web_fetch",
	"anthropic.tool_search_regex_20251119": "tool_search_tool_regex",
	"anthropic.tool_search_bm25_20251119":  "tool_search_tool_bm25",
	"anthropic.advisor_20260301":         "advisor",
}

func newToolNameMapping(tools []provider.Tool) toolNameMapping {
	m := toolNameMapping{toProvider: map[string]string{}, toCustom: map[string]string{}}
	for _, t := range tools {
		if t.Type != "provider" {
			continue
		}
		if pn, ok := providerToolNames[t.ID]; ok {
			m.toProvider[t.Name] = pn
			m.toCustom[pn] = t.Name
		}
	}
	return m
}

func (m toolNameMapping) providerName(custom string) string {
	if p, ok := m.toProvider[custom]; ok {
		return p
	}
	return custom
}

func (m toolNameMapping) customName(p string) string {
	if c, ok := m.toCustom[p]; ok {
		return c
	}
	return p
}

// orderedSet is a JS Set<string>.
type orderedSet struct {
	items []string
	seen  map[string]bool
}

func (s *orderedSet) add(v string) {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if !s.seen[v] {
		s.seen[v] = true
		s.items = append(s.items, v)
	}
}

type anthropicPrompt struct {
	system   any // []any of blocks or Undefined
	messages []any
}

func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

func decodeBase64Text(data string) string {
	b := providerutils.ConvertBase64ToBytes(data)
	b = []byte(strings.TrimPrefix(string(b), "\xEF\xBB\xBF"))
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "�")
}

type block struct {
	typ      string
	messages []provider.Message
}

func groupIntoBlocks(prompt provider.Prompt) []*block {
	var blocks []*block
	var cur *block
	for _, m := range prompt {
		typ := m.Role
		if typ == provider.RoleTool {
			typ = provider.RoleUser
		}
		if cur == nil || cur.typ != typ {
			cur = &block{typ: typ}
			blocks = append(blocks, cur)
		}
		cur.messages = append(cur.messages, m)
	}
	return blocks
}

func docMeta(o *filePartOptions, filename string) (title any, context any, citations any) {
	title, context, citations = jsjson.Undefined, jsjson.Undefined, jsjson.Undefined
	if o.Title != nil {
		title = *o.Title
	} else if filename != "" {
		title = filename
	}
	if o.Context != nil && *o.Context != "" {
		context = *o.Context
	}
	if o.Citations != nil && o.Citations.Enabled {
		citations = jsjson.Obj("enabled", true)
	}
	return
}

func toAnthropicToolInput(input any) any {
	if o, ok := input.(*jsjson.Object); ok && o != nil {
		return o
	}
	return jsjson.Obj("rawInvalidInput", input)
}

// convertPrompt mirrors convertToAnthropicPrompt.
func convertPrompt(prompt provider.Prompt, sendReasoning bool, warnings *[]provider.Warning, v *cacheValidator, names toolNameMapping) (*anthropicPrompt, *orderedSet, error) {
	betas := &orderedSet{}
	blocks := groupIntoBlocks(prompt)
	out := &anthropicPrompt{system: jsjson.Undefined, messages: []any{}}
	warn := func(msg string) { *warnings = append(*warnings, provider.Warning{Type: "other", Message: msg}) }

	for bi, b := range blocks {
		isLastBlock := bi == len(blocks)-1
		switch b.typ {
		case provider.RoleSystem:
			content := []any{}
			for _, m := range b.messages {
				content = append(content, jsjson.Obj("type", "text", "text", m.System,
					"cache_control", v.get(m.ProviderOptions, "system message", true)))
			}
			if jsjson.IsUndefined(out.system) {
				out.system = content
			} else {
				out.messages = append(out.messages, jsjson.Obj("role", "system", "content", content))
				betas.add("mid-conversation-system-2026-04-07")
			}

		case provider.RoleUser:
			content := []any{}
			for _, m := range b.messages {
				if m.Role == provider.RoleUser {
					for j, part := range m.Content {
						isLast := j == len(m.Content)-1
						mo := m.ProviderOptions
						cc := or(v.get(part.ProviderOptions, "user message part", true), func() any {
							if isLast {
								return v.get(mo, "user message", true)
							}
							return jsjson.Undefined
						})
						switch part.Type {
						case provider.PartText:
							content = append(content, jsjson.Obj("type", "text", "text", part.Text, "cache_control", cc))
						case provider.PartFile:
							item, err := convertUserFile(part, cc, betas)
							if err != nil {
								return nil, nil, err
							}
							content = append(content, item)
						}
					}
				} else {
					for i, part := range m.Content {
						if part.Type == provider.PartToolApprovalResponse {
							continue
						}
						isLast := i == len(m.Content)-1
						output := part.Output
						if output == nil {
							output = &provider.ToolResultOutput{Type: "json"}
						}
						var outPO provider.ProviderOptions
						if output.ProviderOptions != nil {
							outPO = output.ProviderOptions
						} else if output.Type == "content" {
							for _, c := range output.Content {
								if c.ProviderOptions != nil {
									outPO = c.ProviderOptions
									break
								}
							}
						}
						mo := m.ProviderOptions
						cc := or(v.get(part.ProviderOptions, "tool result part", true), func() any {
							return or(v.get(outPO, "tool result output", true), func() any {
								if isLast {
									return v.get(mo, "tool result message", true)
								}
								return jsjson.Undefined
							})
						})
						var value any
						switch output.Type {
						case "content":
							arr := []any{}
							for _, c := range output.Content {
								if item := convertToolContent(c, betas, warn); item != nil {
									arr = append(arr, item)
								}
							}
							value = arr
						case "text", "error-text":
							value = output.Value
						case "execution-denied":
							if output.Reason != nil {
								value = *output.Reason
							} else {
								value = "Tool call execution denied."
							}
						default:
							value = jsjson.MarshalString(output.Value)
						}
						isErr := jsjson.Undefined
						if output.Type == "error-text" || output.Type == "error-json" {
							isErr = true
						}
						content = append(content, jsjson.Obj("type", "tool_result", "tool_use_id", part.ToolCallID,
							"content", value, "is_error", isErr, "cache_control", cc))
					}
				}
			}
			out.messages = append(out.messages, jsjson.Obj("role", "user", "content", content))

		case provider.RoleAssistant:
			content := []any{}
			mcpIDs := map[string]bool{}
			for j, m := range b.messages {
				isLastMessage := j == len(b.messages)-1
				for k, part := range m.Content {
					isLastPart := k == len(m.Content)-1
					mo := m.ProviderOptions
					cc := or(v.get(part.ProviderOptions, "assistant message part", true), func() any {
						if isLastPart {
							return v.get(mo, "assistant message", true)
						}
						return jsjson.Undefined
					})
					anth := part.ProviderOptions.Get("anthropic")
					switch part.Type {
					case provider.PartText:
						if anth != nil && anth.GetString("type") == "compaction" {
							content = append(content, jsjson.Obj("type", "compaction", "content", part.Text, "cache_control", cc))
						} else {
							text := part.Text
							if isLastBlock && isLastMessage && isLastPart {
								text = jsTrim(text)
							}
							content = append(content, jsjson.Obj("type", "text", "text", text, "cache_control", cc))
						}
					case provider.PartReasoning:
						if !sendReasoning {
							warn("sending reasoning content is disabled for this model")
							break
						}
						meta, err := parseReasoningMetadata(part.ProviderOptions)
						if err != nil {
							return nil, nil, err
						}
						switch {
						case meta != nil && meta.Signature != nil:
							v.get(part.ProviderOptions, "thinking block", false)
							content = append(content, jsjson.Obj("type", "thinking", "thinking", part.Text, "signature", *meta.Signature))
						case meta != nil && meta.RedactedData != nil:
							v.get(part.ProviderOptions, "redacted thinking block", false)
							content = append(content, jsjson.Obj("type", "redacted_thinking", "data", *meta.RedactedData))
						default:
							warn("unsupported reasoning metadata")
						}
					case provider.PartToolCall:
						if provider.IsTrue(part.ProviderExecuted) {
							if item := convertProviderToolCall(part, anth, cc, names, mcpIDs, warn); item != nil {
								content = append(content, item)
							}
							break
						}
						caller := jsjson.Undefined
						if anth != nil {
							if co, ok := anth.Get("caller"); ok && jsTruthy(co) {
								if c, ok := co.(*jsjson.Object); ok {
									ct := c.GetString("type")
									tid, _ := c.Get("toolId")
									if (ct == "code_execution_20250825" || ct == "code_execution_20260120") && jsTruthy(tid) {
										caller = jsjson.Obj("type", ct, "tool_id", tid)
									} else if ct == "direct" {
										caller = jsjson.Obj("type", "direct")
									}
								}
							}
						}
						content = append(content, jsjson.Obj("type", "tool_use", "id", part.ToolCallID, "name", part.ToolName,
							"input", toAnthropicToolInput(part.Input), "caller", caller, "cache_control", cc))
					case provider.PartToolResult:
						if mcpIDs[part.ToolCallID] && part.Output != nil {
							out := part.Output
							if out.Type != "json" && out.Type != "error-json" {
								warn("provider executed tool result output type " + out.Type + " for tool " + part.ToolName + " is not supported")
								break
							}
							content = append(content, jsjson.Obj("type", "mcp_tool_result", "tool_use_id", part.ToolCallID,
								"is_error", out.Type == "error-json", "content", out.Value, "cache_control", cc))
							break
						}
						// Server tool results (code execution, web fetch/search, tool
						// search, advisor) are not ported.
						warn("provider executed tool result for tool " + part.ToolName + " is not supported")
					}
				}
			}
			out.messages = append(out.messages, jsjson.Obj("role", "assistant", "content", moveToolUseBlocksToEnd(content)))
		}
	}
	return out, betas, nil
}

func convertUserFile(part provider.Part, cc any, betas *orderedSet) (any, error) {
	opts, err := parseFilePartOptions(part.ProviderOptions)
	if err != nil {
		return nil, err
	}
	top := providerutils.TopLevelMediaType(part.MediaType)
	switch part.Data.Type {
	case "reference":
		id, err := providerutils.ResolveProviderReference(part.Data.Reference, "anthropic")
		if err != nil {
			return nil, err
		}
		betas.add("files-api-2025-04-14")
		if provider.IsTrue(opts.ContainerUpload) {
			return jsjson.Obj("type", "container_upload", "file_id", id), nil
		}
		typ := "document"
		if top == "image" {
			typ = "image"
		}
		return jsjson.Obj("type", typ, "source", jsjson.Obj("type", "file", "file_id", id), "cache_control", cc), nil
	case "text":
		title, ctx, cit := docMeta(opts, part.Filename)
		return jsjson.Obj("type", "document",
			"source", jsjson.Obj("type", "text", "media_type", "text/plain", "data", part.Data.Text),
			"title", title, "context", ctx, "citations", cit, "cache_control", cc), nil
	}
	isURL := part.Data.Type == "url"
	urlSource := func() any { return jsjson.Obj("type", "url", "url", part.Data.URL) }
	if top == "image" {
		var src any
		if isURL {
			src = urlSource()
		} else {
			mt, err := providerutils.ResolveFullMediaType(part)
			if err != nil {
				return nil, err
			}
			src = jsjson.Obj("type", "base64", "media_type", mt, "data", part.Data.Data)
		}
		return jsjson.Obj("type", "image", "source", src, "cache_control", cc), nil
	}
	isPDF := false
	if top == "application" {
		if isURL {
			isPDF = part.MediaType == "application/pdf"
		} else {
			mt, err := providerutils.ResolveFullMediaType(part)
			if err != nil {
				return nil, err
			}
			isPDF = mt == "application/pdf"
		}
	}
	if isPDF {
		betas.add("pdfs-2024-09-25")
		title, ctx, cit := docMeta(opts, part.Filename)
		var src any
		if isURL {
			src = urlSource()
		} else {
			src = jsjson.Obj("type", "base64", "media_type", "application/pdf", "data", part.Data.Data)
		}
		return jsjson.Obj("type", "document", "source", src, "title", title, "context", ctx, "citations", cit, "cache_control", cc), nil
	}
	if part.MediaType == "text/plain" {
		title, ctx, cit := docMeta(opts, part.Filename)
		var src any
		if isURL {
			src = urlSource()
		} else {
			src = jsjson.Obj("type", "text", "media_type", "text/plain", "data", decodeBase64Text(part.Data.Data))
		}
		return jsjson.Obj("type", "document", "source", src, "title", title, "context", ctx, "citations", cit, "cache_control", cc), nil
	}
	return nil, provider.NewUnsupportedFunctionalityError("media type: "+part.MediaType, "")
}

func convertToolContent(c provider.ToolResultContent, betas *orderedSet, warn func(string)) any {
	switch c.Type {
	case "text":
		return jsjson.Obj("type", "text", "text", c.Text)
	case "file":
		top := providerutils.TopLevelMediaType(c.MediaType)
		switch c.Data.Type {
		case "url":
			typ := "document"
			if top == "image" {
				typ = "image"
			}
			return jsjson.Obj("type", typ, "source", jsjson.Obj("type", "url", "url", c.Data.URL))
		case "data":
			p := provider.Part{Type: provider.PartFile, MediaType: c.MediaType, Data: c.Data}
			mt, err := providerutils.ResolveFullMediaType(p)
			if top == "image" {
				if err != nil {
					warn("unsupported tool content part type: file with media type: " + c.MediaType)
					return nil
				}
				return jsjson.Obj("type", "image", "source", jsjson.Obj("type", "base64", "media_type", mt, "data", c.Data.Data))
			}
			if err == nil && mt == "application/pdf" {
				betas.add("pdfs-2024-09-25")
				return jsjson.Obj("type", "document", "source", jsjson.Obj("type", "base64", "media_type", "application/pdf", "data", c.Data.Data))
			}
			warn("unsupported tool content part type: file with media type: " + c.MediaType)
			return nil
		}
		warn("unsupported tool content part type: file with data type: " + c.Data.Type)
		return nil
	case "custom":
		if a := c.ProviderOptions.Get("anthropic"); a != nil && a.GetString("type") == "tool-reference" {
			name, _ := a.Get("toolName")
			if name == nil {
				name = jsjson.Undefined
			}
			return jsjson.Obj("type", "tool_reference", "tool_name", name)
		}
		warn("unsupported custom tool content part")
		return nil
	}
	warn("unsupported tool content part type: " + c.Type)
	return nil
}

func convertProviderToolCall(part provider.Part, anth *jsjson.Object, cc any, names toolNameMapping, mcpIDs map[string]bool, warn func(string)) any {
	pn := names.providerName(part.ToolName)
	if anth != nil && anth.GetString("type") == "mcp-tool-use" {
		mcpIDs[part.ToolCallID] = true
		sn, ok := anth.Get("serverName")
		s, isStr := sn.(string)
		if !ok || !isStr {
			warn("mcp tool use server name is required and must be a string")
			return nil
		}
		return jsjson.Obj("type", "mcp_tool_use", "id", part.ToolCallID, "name", part.ToolName,
			"input", part.Input, "server_name", s, "cache_control", cc)
	}
	in, _ := part.Input.(*jsjson.Object)
	inType := ""
	if in != nil {
		if t, ok := in.Get("type"); ok {
			inType, _ = t.(string)
		}
	}
	server := func(name string, input any) any {
		return jsjson.Obj("type", "server_tool_use", "id", part.ToolCallID, "name", name, "input", input, "cache_control", cc)
	}
	switch {
	case pn == "code_execution" && (inType == "bash_code_execution" || inType == "text_editor_code_execution"):
		return server(inType, part.Input)
	case pn == "code_execution" && inType == "programmatic-tool-call":
		rest := in.Clone()
		rest.Delete("type")
		return server("code_execution", rest)
	case pn == "code_execution" || pn == "web_fetch" || pn == "web_search",
		pn == "tool_search_tool_regex" || pn == "tool_search_tool_bm25":
		return server(pn, part.Input)
	case pn == "advisor":
		return server("advisor", jsjson.NewObject())
	}
	warn("provider executed tool call for tool " + part.ToolName + " is not supported")
	return nil
}

func blockType(b any) string {
	if o, ok := b.(*jsjson.Object); ok {
		return o.GetString("type")
	}
	return ""
}

func moveToolUseBlocksToEnd(content []any) []any {
	result := []any{}
	var segment []any
	flush := func() {
		for _, p := range segment {
			if blockType(p) != "tool_use" {
				result = append(result, p)
			}
		}
		for _, p := range segment {
			if blockType(p) == "tool_use" {
				result = append(result, p)
			}
		}
		segment = nil
	}
	for _, p := range content {
		if t := blockType(p); t == "thinking" || t == "redacted_thinking" {
			flush()
			result = append(result, p)
		} else {
			segment = append(segment, p)
		}
	}
	flush()
	return result
}
