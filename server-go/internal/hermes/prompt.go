package hermes

// Port of the prompt side of hermesToolMiddleware (@ai-sdk-tool/parser
// 5.1.4): hermes-prompt.ts (hermesSystemPromptTemplate,
// formatToolResponseAsHermes), input-examples.ts, the tool-result
// normalizers with the default "model" media strategy,
// tool-role-to-user-message.ts, assistant-tool-calls-to-text.ts and
// transform-handler.ts's prompt conversion (placement "last").

import (
	"net/url"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// jsonValue normalizes a schema or example value into the jsjson
// representation (JSON.parse(JSON.stringify(v))); ok is false when it
// stringifies to undefined.
func jsonValue(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	if jsjson.IsUndefined(v) {
		return nil, false
	}
	b, err := jsjson.Marshal(v)
	if err != nil {
		return nil, false
	}
	out, err := jsjson.DecodeString(string(b))
	if err != nil {
		return nil, false
	}
	return out, true
}

// ---- hermes-prompt.ts ----

func jsonSchemaToPythonType(schema any) string {
	typ := polProp(schema, "type")
	switch t := typ.(type) {
	case string:
		switch t {
		case "string":
			return "str"
		case "number":
			return "float"
		case "integer":
			return "int"
		case "boolean":
			return "bool"
		case "array":
			if items := polProp(schema, "items"); jsTruthy(items) {
				return "list[" + jsonSchemaToPythonType(items) + "]"
			}
			return "list[Any]"
		case "object":
			if ap := polProp(schema, "additionalProperties"); jsTruthy(ap) {
				return "dict[str, " + jsonSchemaToPythonType(ap) + "]"
			}
			return "dict"
		}
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = jsonSchemaToPythonType(jsjson.Obj("type", x))
		}
		return "Union[" + strings.Join(parts, ",") + "]"
	}
	return "Any"
}

func jsTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t == t && t != 0
	case *jsjson.Object:
		return t != nil
	}
	return !jsjson.IsUndefined(v)
}

// jsString is String(v) for the description fields read here.
func jsString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil || jsjson.IsUndefined(v) {
		return ""
	}
	return jsStringify(v)
}

func renderToolDefinition(name, description string, schema any) string {
	properties, _ := polProp(schema, "properties").(*jsjson.Object)
	var sig []string
	if properties != nil {
		for _, k := range properties.Keys() {
			field, _ := properties.Get(k)
			sig = append(sig, k+": "+jsonSchemaToPythonType(field))
		}
	}
	desc := name + "(" + strings.Join(sig, ", ") + ") - " + description + "\n\n"
	if properties != nil && properties.Len() > 0 {
		desc += "    Args:\n"
		for _, k := range properties.Keys() {
			field, _ := properties.Get(k)
			paramDesc := polProp(field, "description")
			pd := ""
			if paramDesc != nil && !jsjson.IsUndefined(paramDesc) {
				pd = jsString(paramDesc)
			}
			desc += "        " + k + "(" + jsonSchemaToPythonType(field) + "): " + polJsTrim(pd) + "\n"
		}
	}
	parametersJson, ok := polJsStringify(schema)
	if !ok {
		parametersJson = "undefined"
	}
	return `{"type": "function", "function": {"name": ` + jsStringify(name) + `, "description": ` + jsStringify(desc) + `, "parameters": ` + parametersJson + `}}`
}

var inputExamplesSectionHeader = []string{
	"# Input Examples",
	"Treat these as canonical tool-call patterns.",
	"Reuse the closest structure and nesting, change only values, and do not invent parameters.",
	"Do not copy example values unless they match the user's request.",
}

func stringifyInputExampleAsJsonLiteral(input any) string {
	s, ok := polJsStringify(input)
	if !ok {
		return "null"
	}
	return s
}

func renderInputExamplesSection(tools []provider.Tool) string {
	var rendered []string
	for _, t := range tools {
		var examples []string
		for _, ex := range t.InputExamples {
			if jsjson.IsUndefined(ex.Input) {
				continue
			}
			input, ok := jsonValue(ex.Input)
			if !ok {
				continue
			}
			body := "<tool_call>\n{\"name\":" + jsStringify(t.Name) + ",\"arguments\":" + stringifyInputExampleAsJsonLiteral(input) + "}\n</tool_call>"
			examples = append(examples, "Example "+itoa(len(examples)+1)+":\n"+body)
		}
		if len(examples) == 0 {
			continue
		}
		rendered = append(rendered, "Tool: "+t.Name+"\n"+strings.Join(examples, "\n\n"))
	}
	if len(rendered) == 0 {
		return ""
	}
	return strings.Join(append(append([]string{}, inputExamplesSectionHeader...), strings.Join(rendered, "\n\n")), "\n\n")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// systemPrompt is hermesSystemPromptTemplate over the function tools.
func systemPrompt(tools []provider.Tool) string {
	defs := make([]string, len(tools))
	for i, t := range tools {
		schema, ok := jsonValue(t.InputSchema)
		if !ok {
			schema = jsjson.Undefined
		}
		desc := ""
		if t.Description != nil {
			desc = *t.Description
		}
		defs[i] = renderToolDefinition(t.Name, desc, schema)
	}
	base := `You are a function calling AI model. You are provided with function signatures within <tools></tools> XML tags. You may call one or more functions to assist with the user query. Don't make assumptions about what values to plug into functions. Here are the available tools: <tools> ` + strings.Join(defs, "\n") + ` </tools>
Use the following pydantic model json schema for each tool call you will make: {"properties": {"name": {"title": "Name", "type": "string"}, "arguments": {"title": "Arguments", "type": "object"}}, "required": ["name", "arguments"], "title": "FunctionCall", "type": "object"}
For each function call return a json object with function name and arguments within <tool_call></tool_call> XML tags as follows:
<tool_call>
{"name": "<function-name>", "arguments": <args-dict>}
</tool_call>`
	examples := renderInputExamplesSection(tools)
	if examples == "" {
		return base
	}
	return base + "\n\n" + examples
}

// formatToolCall is hermesProtocol's formatToolCall.
func formatToolCall(p provider.Part) string {
	var args any = jsjson.NewObject()
	if p.Input != nil && !jsjson.IsUndefined(p.Input) {
		switch in := p.Input.(type) {
		case string:
			if v, err := jsjson.DecodeString(in); err == nil {
				args = v
			} else {
				args = in
			}
		default:
			if v, ok := jsonValue(in); ok {
				args = v
			}
		}
	}
	return toolCallStart + jsStringify(jsjson.Obj("name", p.ToolName, "arguments", args)) + toolCallEnd
}

// ---- tool results (formatToolResponseAsHermes, media strategy "model") ----

func textPart(text string) provider.Part { return provider.Part{Type: provider.PartText, Text: text} }

func mediaKindIsImage(mediaType string) bool {
	return strings.HasPrefix(mediaType, "image/") || mediaType == "image"
}

func formatIdPlaceholder(label string, id any) string {
	if s, ok := id.(string); ok {
		return "[" + label + ": " + s + "]"
	}
	return "[" + label + ": " + jsjson.MarshalString(id) + "]"
}

func formatFilePlaceholder(c provider.ToolResultContent) string {
	mediaType := c.MediaType
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	isImage := mediaKindIsImage(mediaType)
	switch c.Data.Type {
	case "url":
		if isImage {
			return "[Image URL: " + c.Data.URL + "]"
		}
		return "[File URL: " + c.Data.URL + "]"
	case "reference":
		label := "File ID"
		if isImage {
			label = "Image ID"
		}
		return formatIdPlaceholder(label, c.Data.Reference)
	case "text":
		return c.Data.Text
	}
	if isImage {
		return "[Image: " + mediaType + "]"
	}
	if c.Filename != "" {
		return "[File: " + c.Filename + " (" + mediaType + ")]"
	}
	return "[File: " + mediaType + "]"
}

func formatContentPlaceholder(c provider.ToolResultContent) string {
	switch c.Type {
	case "text":
		return c.Text
	case "file":
		return formatFilePlaceholder(c)
	case "custom":
		return "[Custom content]"
	}
	return "[Unknown content]"
}

func safeFileURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return u.Hostname() != ""
}

// toModelContentPart: a valid file stays a file part; the rest are text.
func toModelContentPart(c provider.ToolResultContent) provider.Part {
	if c.Type == "text" {
		return provider.Part{Type: provider.PartText, Text: c.Text, ProviderOptions: c.ProviderOptions}
	}
	placeholder := provider.Part{Type: provider.PartText, Text: formatContentPlaceholder(c), ProviderOptions: c.ProviderOptions}
	if c.Type != "file" || c.MediaType == "" {
		return placeholder
	}
	switch c.Data.Type {
	case "data", "text":
	case "url":
		if !safeFileURL(c.Data.URL) {
			return placeholder
		}
	case "reference":
		if len(c.Data.Reference) == 0 {
			return placeholder
		}
	default:
		return placeholder
	}
	return provider.Part{Type: provider.PartFile, Data: c.Data, MediaType: c.MediaType, Filename: c.Filename, ProviderOptions: c.ProviderOptions}
}

// unwrapToolResult returns the content value wrapped into the response.
func unwrapToolResult(o *provider.ToolResultOutput) any {
	switch o.Type {
	case "text":
		if o.Value == nil || jsjson.IsUndefined(o.Value) {
			return ""
		}
		return o.Value
	case "json":
		if v, ok := jsonValue(o.Value); ok {
			return v
		}
		return jsjson.Undefined
	case "execution-denied":
		if o.Reason != nil && *o.Reason != "" {
			return "[Execution Denied: " + *o.Reason + "]"
		}
		return "[Execution Denied]"
	case "error-text":
		s := ""
		if o.Value != nil && !jsjson.IsUndefined(o.Value) {
			s = jsString(o.Value)
		}
		return "[Error: " + s + "]"
	case "error-json":
		v, ok := jsonValue(o.Value)
		s := "undefined"
		if ok {
			s = jsStringify(v)
		}
		return "[Error: " + s + "]"
	case "content":
		parts := make([]string, len(o.Content))
		for i, c := range o.Content {
			parts[i] = formatContentPlaceholder(c)
		}
		return strings.Join(parts, "\n")
	}
	return jsjson.Undefined
}

func wrapHermesResponse(toolName string, content any) string {
	obj := jsjson.Obj("name", toolName)
	if !jsjson.IsUndefined(content) {
		obj.Set("content", content)
	}
	return "<tool_response>" + jsStringify(obj) + "</tool_response>"
}

// formatToolResponse is formatToolResponseAsHermes for one tool-result part.
func formatToolResponse(p provider.Part) []provider.Part {
	o := p.Output
	if o == nil {
		o = &provider.ToolResultOutput{Type: "json", Value: jsjson.Undefined}
	}
	if o.Type == "content" {
		var texts []string
		var files []provider.Part
		for _, c := range o.Content {
			mp := toModelContentPart(c)
			if mp.Type == provider.PartFile {
				files = append(files, mp)
			} else if mp.Text != "" {
				texts = append(texts, mp.Text)
			}
		}
		wrapped := wrapHermesResponse(p.ToolName, strings.Join(texts, "\n"))
		if len(files) == 0 {
			return []provider.Part{textPart(wrapped)}
		}
		return append([]provider.Part{textPart(wrapped)}, files...)
	}
	return []provider.Part{textPart(wrapHermesResponse(p.ToolName, unwrapToolResult(o)))}
}

func formatApprovalResponse(p provider.Part) string {
	s := "[Tool Approval "
	if p.Approved {
		s += "Approved"
	} else {
		s += "Denied"
	}
	if p.Reason != nil && *p.Reason != "" {
		s += ": " + *p.Reason
	}
	return s + "]"
}

func toolRoleContentToUserMessage(content []provider.Part) provider.Message {
	var sections []provider.Part
	appendSection := func(section []provider.Part) {
		if len(section) == 0 {
			return
		}
		if len(sections) > 0 {
			sections = append(sections, textPart("\n"))
		}
		sections = append(sections, section...)
	}
	for _, p := range content {
		if p.Type == provider.PartToolResult {
			appendSection(formatToolResponse(p))
		}
	}
	for _, p := range content {
		if p.Type == provider.PartToolApprovalResponse {
			appendSection([]provider.Part{textPart(formatApprovalResponse(p))})
		}
	}
	if len(sections) == 0 {
		sections = []provider.Part{textPart("")}
	}
	var merged []provider.Part
	for _, p := range sections {
		if n := len(merged); n > 0 && p.Type == provider.PartText && merged[n-1].Type == provider.PartText && p.ProviderOptions == nil && merged[n-1].ProviderOptions == nil {
			merged[n-1].Text += p.Text
			continue
		}
		merged = append(merged, p)
	}
	return provider.Message{Role: provider.RoleUser, Content: merged}
}

// assistantToolCallsToText is assistantToolCallsToTextContent.
func assistantToolCallsToText(content []provider.Part) []provider.Part {
	out := make([]provider.Part, 0, len(content))
	for _, p := range content {
		switch p.Type {
		case provider.PartToolCall:
			out = append(out, textPart(formatToolCall(p)))
		case provider.PartText, provider.PartReasoning:
			out = append(out, p)
		default:
			out = append(out, textPart(jsjson.MarshalString(p)))
		}
	}
	texts := make([]string, 0, len(out))
	for _, p := range out {
		if p.Type != provider.PartText {
			return out
		}
		texts = append(texts, p.Text)
	}
	return []provider.Part{textPart(strings.Join(texts, "\n"))}
}

func allText(content []provider.Part) bool {
	for _, p := range content {
		if p.Type != provider.PartText {
			return false
		}
	}
	return true
}

func joinText(content []provider.Part) string {
	texts := make([]string, len(content))
	for i, p := range content {
		texts[i] = p.Text
	}
	return strings.Join(texts, "\n")
}

// convertToolPrompt is transform-handler.ts convertToolPrompt.
func convertToolPrompt(prompt provider.Prompt) provider.Prompt {
	out := make(provider.Prompt, 0, len(prompt))
	for _, m := range prompt {
		switch m.Role {
		case provider.RoleAssistant:
			out = append(out, provider.Message{Role: provider.RoleAssistant, Content: assistantToolCallsToText(m.Content)})
		case provider.RoleTool:
			out = append(out, toolRoleContentToUserMessage(m.Content))
		default:
			out = append(out, m)
		}
	}
	// condenseTextContent (system content is a string, never condensed)
	for i, m := range out {
		if m.Role == provider.RoleSystem {
			continue
		}
		if allText(m.Content) && len(m.Content) > 1 {
			out[i] = provider.Message{Role: m.Role, Content: []provider.Part{textPart(joinText(m.Content))}}
		}
	}
	// mergeConsecutiveUserMessages
	for i := len(out) - 1; i > 0; i-- {
		cur, prev := out[i], out[i-1]
		if cur.Role != provider.RoleUser || prev.Role != provider.RoleUser {
			continue
		}
		if !allText(prev.Content) || !allText(cur.Content) {
			continue
		}
		out[i-1] = provider.Message{Role: provider.RoleUser, Content: []provider.Part{textPart(joinText(prev.Content) + "\n" + joinText(cur.Content))}}
		out = append(out[:i], out[i+1:]...)
	}
	return out
}

// buildFinalPrompt with placement "last".
func buildFinalPrompt(system string, prompt provider.Prompt) provider.Prompt {
	if polJsTrim(system) == "" {
		return prompt
	}
	for i, m := range prompt {
		if m.Role == provider.RoleSystem {
			out := append(provider.Prompt{}, prompt...)
			out[i].System = m.System + "\n\n" + system
			return out
		}
	}
	return append(append(provider.Prompt{}, prompt...), provider.Message{Role: provider.RoleSystem, System: system})
}
