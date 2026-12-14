// Package toolanalysis is the Go port of electron/tool-analysis.ts: the
// tool-selection request the tool model answers before a turn (which
// built-in and MCP tools the assistant gets), and its prompt builders,
// response parsing and fill rules.
//
// The model call itself is the caller's (Generate): the tool-model test
// route passes toolgen, and so can the Go turn path. Text lengths and cuts
// count UTF-16 code units, as the TypeScript does.
package toolanalysis

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AnalysisInputMaxChars is analysis-input.ts ANALYSIS_INPUT_MAX_CHARS, the
// bound on the user message the tool model is shown
// (TOOL_ANALYSIS_MESSAGE_MAX_CHARS).
const AnalysisInputMaxChars = 6000

// GenerateTimeout is the AbortSignal.timeout on the generateText call.
const GenerateTimeout = 25 * time.Second

// timeoutMessage is the DOMException message of an AbortSignal.timeout abort.
const timeoutMessage = "The operation was aborted due to timeout"

// Keys is ALL_ANALYZABLE_TOOL_KEYS, in TOOL_DESCRIPTIONS order.
var Keys = func() []string {
	out := make([]string, len(descriptions))
	for i, d := range descriptions {
		out[i] = d.Name
	}
	return out
}()

// byLower is BUILT_IN_TOOL_NAME_BY_LOWERCASE.
var byLower = func() map[string]string {
	m := make(map[string]string, len(descriptions))
	for _, d := range descriptions {
		m[strings.ToLower(d.Name)] = d.Name
	}
	return m
}()

// chromeRelayFill is the ChromeRelay set added next to Browser tools while
// Chrome Relay is connected.
var chromeRelayFill = []string{
	"ChromeRelayListTabs", "ChromeRelayNavigate", "ChromeRelayClick", "ChromeRelayType",
	"ChromeRelayScreenshot", "ChromeRelayRead", "ChromeRelayReadDom", "ChromeRelayEval",
	"ChromeRelayScroll", "ChromeRelayBack", "ChromeRelayForward", "ChromeRelayCloseTab",
}

// MCPTool is MCPToolInfo.
type MCPTool struct {
	ID, Name, Description, ServerName string
}

// ContextMessage is a prior turn shown to the tool model.
type ContextMessage struct {
	Role, Text string
}

// Usage is ToolAnalysisUsage.
type Usage struct {
	PromptTokens, CompletionTokens, TotalTokens int
}

// Result is ToolAnalysisResult. Usage is nil and Error "" when the TS
// leaves them undefined; Reasoning is nil when it is undefined.
type Result struct {
	Tools     []string
	MCPTools  []string
	Reasoning *string
	Usage     *Usage
	Error     string
}

// Response is what Generate hands back from generateText: the text, the
// joined text/reasoning content parts (getToolAnalysisTextCandidates), the
// reasoning text, and the usage (nil tokens count as 0).
type Response struct {
	Text, ContentText, ReasoningText string
	InputTokens, OutputTokens        *int
}

type readyKey struct{}

// Ready is what a Generate calls once it has built the model, before it
// sends the request (a no-op when ctx carries none).
func Ready(ctx context.Context) {
	if f, ok := ctx.Value(readyKey{}).(func()); ok {
		f()
	}
}

// Generate runs generateText({ model, instructions: system, prompt }) for
// providerID:modelID. ok=false is getAIModelByProviderId's null. An error
// Analyze's passthrough accepts (a defer: nothing was sent) comes back
// from Analyze as is; any other is the request's failure.
type Generate func(ctx context.Context, providerID, modelID, system, prompt string) (resp *Response, ok bool, err error)

// Input is analyzeToolsForMessage's arguments, with the model already
// resolved (override, else getEffectiveToolModel) and the environment the
// TypeScript reads at call time: the platform and Chrome Relay's state.
type Input struct {
	Message  string
	Context  []ContextMessage
	MCPTools []MCPTool
	// Model is the tool model string ("" = none configured).
	Model string
	// Darwin is process.platform === 'darwin'.
	Darwin bool
	// RelayConnected is chromeRelayManager.isConnected(), read when the
	// prompt is built and again after the answer.
	RelayConnected func() bool
	// Parse is parseModelString: ok=false for an invalid string.
	Parse func(model string) (providerID, modelID string, ok bool)
	// Progress is onProgress (stage analyzing, selecting, ready); nil for
	// none.
	Progress func(stage, message string, selected []string)
}

// description is the description the prompt lists for a tool.
func description(darwin bool, i int) string {
	if darwin && descriptions[i].Mac != "" {
		return descriptions[i].Mac
	}
	return descriptions[i].Desc
}

// BuildPrompt is buildToolAnalysisPrompt.
func BuildPrompt(mcp []MCPTool, relayConnected, darwin bool) string {
	var b strings.Builder
	b.WriteString(promptHead)
	for i, d := range descriptions {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- ")
		b.WriteString(d.Name)
		b.WriteString(": ")
		b.WriteString(description(darwin, i))
	}
	if len(mcp) > 0 {
		b.WriteString("\n\nMCP (Model Context Protocol) Tools - External tools from connected servers:\n")
		for i, t := range mcp {
			if i > 0 {
				b.WriteByte('\n')
			}
			desc := t.Description
			if desc == "" {
				desc = t.Name
			}
			b.WriteString("- " + t.ID + ": [MCP:" + t.ServerName + "] " + desc)
		}
	}
	b.WriteString(promptAfterTools)
	if darwin {
		b.WriteString(macGuidelines)
	}
	b.WriteString(promptAfterGuidelines)
	if relayConnected {
		b.WriteString(relayStatusConnected)
	} else {
		b.WriteString(relayStatusNotConnected)
	}
	b.WriteString(promptExamples)
	if relayConnected {
		b.WriteString(examplesRelayConnected)
	} else {
		b.WriteString(examplesRelayNotConnected)
	}
	if darwin {
		b.WriteString(macExamples)
	}
	return b.String()
}

// BuildUserPrompt is buildToolAnalysisUserPrompt.
func BuildUserPrompt(message string, context []ContextMessage) string {
	msg := ExcerptText(message, AnalysisInputMaxChars)
	if len(context) > 0 {
		parts := make([]string, len(context))
		for i, m := range context {
			parts[i] = m.Role + ": " + m.Text
		}
		return "Previous conversation context:\n" + strings.Join(parts, "\n\n") +
			"\n\nCurrent user message: \"" + msg + "\"\n\nAnalyze the current user message (considering the conversation context) and return the appropriate tools as JSON."
	}
	return "User message: \"" + msg + "\"\n\nAnalyze this message and return the appropriate tools as JSON."
}

// units is s as UTF-16 code units (invalid UTF-8 bytes become U+FFFD, as
// they reach JS).
func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// fromUnits is the string of UTF-16 units; a lone surrogate becomes U+FFFD,
// which is what the well-formed JSON the server answers with makes of it.
func fromUnits(u []uint16) string { return string(utf16.Decode(u)) }

// ExcerptText is analysis-input.ts excerptText: the head and tail of text
// within maxChars UTF-16 units, the cut marked.
func ExcerptText(text string, maxChars int) string {
	if utf8.ValidString(text) && len(text) <= maxChars {
		return text
	}
	u := units(text)
	if len(u) <= maxChars {
		return fromUnits(u)
	}
	marker := func(omitted int) string {
		return "\n[… " + strconv.Itoa(omitted) + " characters omitted from this excerpt; the assistant receives the full content …]\n"
	}
	room := maxChars - len(units(marker(len(u))))
	if room < 0 {
		room = 0
	}
	headLen := (room*3 + 3) / 4 // Math.ceil(room * 0.75)
	tailLen := room - headLen
	omitted := len(u) - headLen - tailLen
	out := fromUnits(u[:headLen]) + marker(omitted)
	if tailLen > 0 {
		out += fromUnits(u[len(u)-tailLen:])
	}
	return out
}

// Payload is ParsedToolAnalysisPayload.
type Payload struct {
	Tools     []string
	Reasoning *string
}

// extractJSONObjects is extractJsonObjects: the complete top-level {…}
// spans of text. Every delimiter is ASCII, so byte offsets cut where the
// TypeScript's UTF-16 offsets do.
func extractJSONObjects(text string) []string {
	var out []string
	start, depth := -1, 0
	inString, escaped := false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
		case c == '{':
			if depth == 0 {
				start = i
			}
			depth++
		case c == '}' && depth > 0:
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, text[start:i+1])
				start = -1
			}
		}
	}
	return out
}

// ParsePayload is parseToolAnalysisPayload: the first candidate whose text
// (or, last object first, one of its embedded objects) is JSON with a
// "tools" array.
func ParsePayload(candidates []string) (*Payload, bool) {
	for _, raw := range candidates {
		text := jsonx.TrimJS(raw)
		if text == "" {
			continue
		}
		cands := append([]string{text}, extractJSONObjects(text)...)
		for i := len(cands) - 1; i >= 0; i-- {
			v, err := jsonx.Parse([]byte(cands[i]))
			if err != nil {
				continue
			}
			o, ok := jsonx.AsObject(v)
			if !ok {
				continue
			}
			list, ok := o.Val("tools").([]any)
			if !ok {
				continue
			}
			p := &Payload{Tools: []string{}}
			for _, t := range list {
				if s, ok := t.(string); ok {
					p.Tools = append(p.Tools, s)
				}
			}
			if s, ok := o.Val("reasoning").(string); ok {
				p.Reasoning = &s
			}
			return p, true
		}
	}
	return nil, false
}

// jsLower lowercases s the way String.prototype.toLowerCase does, as far
// as matching the (ASCII) tool names goes: ASCII letters fold, and of the
// other characters only KELVIN SIGN lowercases to ASCII ('k'). Go's
// strings.ToLower would also fold U+0130 to 'i', which JS turns into
// "i̇".
func jsLower(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		case r == 0x212A:
			b.WriteByte('k')
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		default:
			// Never ASCII after JS lowercasing: keep it non-ASCII so it
			// cannot match a key.
			b.WriteRune(0xFFFD)
		}
	}
	return b.String()
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func str(s string) *string { return &s }

// Analyze is analyzeToolsForMessage (no progress callback).
func Analyze(ctx context.Context, gen Generate, in Input, passthrough func(error) bool) (*Result, error) {
	empty := func(reason string) *Result {
		return &Result{Tools: []string{}, MCPTools: []string{}, Reasoning: str(reason)}
	}
	if in.Model == "" {
		return empty("No tool model configured"), nil
	}
	pid, mid, ok := in.Parse(in.Model)
	if !ok {
		return empty("Invalid tool model format"), nil
	}
	mcpIDs := map[string]bool{}
	for _, t := range in.MCPTools {
		mcpIDs[t.ID] = true
	}
	connected := func() bool { return in.RelayConnected != nil && in.RelayConnected() }
	system := BuildPrompt(in.MCPTools, connected(), in.Darwin)
	prompt := BuildUserPrompt(in.Message, in.Context)

	progress := func(stage, message string, selected []string) {
		if in.Progress != nil {
			in.Progress(stage, message, selected)
		}
	}
	gctx, cancel := context.WithTimeout(ctx, GenerateTimeout)
	defer cancel()
	// analyzing goes out once the model is built (Generator calls it), as
	// Node reports it after getAIModelByProviderId answered.
	gctx = context.WithValue(gctx, readyKey{}, func() { progress("analyzing", "Analyzing your request...", nil) })
	resp, ok, err := gen(gctx, pid, mid, system, prompt)
	if err != nil {
		if passthrough != nil && passthrough(err) {
			return nil, err
		}
		msg := err.Error()
		if errors.Is(gctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			msg = timeoutMessage
		}
		r := empty("Analysis failed")
		r.Error = "Tool model request failed: " + msg
		return r, nil
	}
	if !ok {
		return empty("Tool model provider not available"), nil
	}

	progress("selecting", "Selecting tools...", nil)

	candidates := []string{resp.Text, resp.ContentText, resp.ReasoningText}
	parsed, ok := ParsePayload(candidates)
	if !ok {
		var present []string
		for _, c := range candidates {
			if c != "" {
				present = append(present, c)
			}
		}
		raw := strings.Join(present, "\n")
		r := empty("Failed to parse response")
		if raw != "" {
			u := units(raw)
			if len(u) > 300 {
				u = u[:300]
			}
			r.Error = "Could not parse the model response as tool-selection JSON: " + fromUnits(u)
		} else {
			r.Error = "Could not parse the model response as tool-selection JSON (empty response)"
		}
		return r, nil
	}

	var all []string
	for _, t := range parsed.Tools {
		if t = jsonx.TrimJS(t); t != "" {
			all = append(all, t)
		}
	}
	tools := []string{}
	for _, t := range all {
		if k, ok := byLower[jsLower(t)]; ok && !contains(tools, k) {
			tools = append(tools, k)
		}
	}
	mcp := []string{}
	for _, t := range all {
		if mcpIDs[t] && !contains(mcp, t) {
			mcp = append(mcp, t)
		}
	}
	if contains(tools, "BashOutput") && !contains(tools, "Bash") {
		tools = append(tools, "Bash")
	}
	if contains(tools, "Task") && !contains(tools, "TaskOutput") {
		tools = append(tools, "TaskOutput")
	}
	if connected() {
		browser := false
		for _, t := range tools {
			if strings.HasPrefix(t, "Browser") {
				browser = true
				break
			}
		}
		if browser {
			for _, t := range chromeRelayFill {
				if !contains(tools, t) {
					tools = append(tools, t)
				}
			}
		}
	}
	n := len(tools) + len(mcp)
	msg := "No tools needed"
	if n == 1 {
		msg = "Selected 1 tool"
	} else if n > 1 {
		msg = "Selected " + strconv.Itoa(n) + " tools"
	}
	progress("ready", msg, append(append([]string{}, tools...), mcp...))
	deref := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	in0, out0 := deref(resp.InputTokens), deref(resp.OutputTokens)
	return &Result{
		Tools:     tools,
		MCPTools:  mcp,
		Reasoning: parsed.Reasoning,
		Usage:     &Usage{PromptTokens: in0, CompletionTokens: out0, TotalTokens: in0 + out0},
	}, nil
}

// JSON is the result as the TypeScript object serializes (undefined
// fields left out).
func (r *Result) JSON() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("tools", strs(r.Tools))
	o.Set("mcpTools", strs(r.MCPTools))
	if r.Reasoning != nil {
		o.Set("reasoning", *r.Reasoning)
	}
	if r.Usage != nil {
		u := jsonx.NewObject()
		u.Set("promptTokens", r.Usage.PromptTokens)
		u.Set("completionTokens", r.Usage.CompletionTokens)
		u.Set("totalTokens", r.Usage.TotalTokens)
		o.Set("usage", u)
	}
	if r.Error != "" {
		o.Set("error", r.Error)
	}
	return o
}

func strs(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}
