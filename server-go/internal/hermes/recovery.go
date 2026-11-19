package hermes

// Port of generated-text-json-candidates.ts, generated-text-qwen-markup.ts
// and generated-text-json-recovery.ts (@ai-sdk-tool/parser 5.1.4).

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// recoveredPart is a recovered text or tool-call content part.
type recoveredPart struct {
	Type       string // "text" | "tool-call"
	Text       string
	ToolCallID string
	ToolName   string
	Input      string
}

type toolCallCandidate struct {
	toolName string
	input    string
}

type jsonLikeCandidate struct {
	text       string
	startIndex int
	endIndex   int
}

type recoverySpan struct {
	startIndex int
	endIndex   int
	payload    *toolCallCandidate // nil for a drop span
}

// ---- generated-text-json-candidates.ts ----

// parseJsonCandidate is parse$1 with undefined (ok=false) on a throw.
func parseJsonCandidate(text string) (any, bool) {
	v, err := rjsonParse(text)
	if err != nil {
		return nil, false
	}
	return v, true
}

var codeBlockRe = jsRegexp("```(?:json|yaml|xml)?\\s*([\\s\\S]*?)```", true)

func extractCodeBlockCandidates(text string) []jsonLikeCandidate {
	var out []jsonLikeCandidate
	for _, m := range codeBlockRe.FindAllStringSubmatchIndex(text, -1) {
		body := jsTrim(text[m[2]:m[3]])
		if body != "" {
			out = append(out, jsonLikeCandidate{body, m[0], m[1]})
		}
	}
	return out
}

func extractBalancedJsonObjects(text string) []jsonLikeCandidate {
	const maxCandidateLength = 10000
	var out []jsonLikeCandidate
	var state jsonCharScanState
	currentStart := -1
	currentStartU16 := 0
	ignoreCurrent := false
	u16 := 0 // UTF-16 index of text[index]
	for index := 0; index < len(text); {
		c := text[index]
		r, w := rune(c), 1
		if c >= utf8.RuneSelf {
			r, w = utf8.DecodeRuneInString(text[index:])
		}
		if !state.inString && c == '{' && state.depth == 0 {
			currentStart = index
			currentStartU16 = u16
			ignoreCurrent = false
		}
		// A non-ASCII lead byte is an ordinary character to the scan (it
		// ends a pending escape, as its UTF-16 unit does in the JS).
		state = scanJsonChar(state, c)
		units := 1
		if r >= 0x10000 {
			units = 2
		}
		if currentStart >= 0 && !ignoreCurrent && u16+units-1-currentStartU16+1 > maxCandidateLength {
			ignoreCurrent = true
		}
		if !state.inString && c == '}' && state.depth == 0 {
			if currentStart >= 0 && !ignoreCurrent {
				endIndex := index + 1
				if endIndex-currentStart > 1 {
					out = append(out, jsonLikeCandidate{text[currentStart:endIndex], currentStart, endIndex})
				}
			}
			currentStart = -1
			ignoreCurrent = false
		}
		index += w
		u16 += units
	}
	return out
}

var taggedToolCallRe = jsRegexp(`<tool_call>([\s\S]*?)<\/tool_call>`, true)

func extractTaggedToolCallCandidates(text string) []jsonLikeCandidate {
	var out []jsonLikeCandidate
	for _, m := range taggedToolCallRe.FindAllStringSubmatchIndex(text, -1) {
		body := jsTrim(text[m[2]:m[3]])
		if body == "" {
			continue
		}
		out = append(out, jsonLikeCandidate{body, m[0], m[1]})
	}
	return out
}

func extractJsonLikeCandidates(text string) []jsonLikeCandidate {
	all := append(append(extractTaggedToolCallCandidates(text), extractCodeBlockCandidates(text)...), extractBalancedJsonObjects(text)...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].startIndex == all[j].startIndex {
			return all[i].endIndex > all[j].endIndex
		}
		return all[i].startIndex < all[j].startIndex
	})
	return all
}

// ---- generated-text-qwen-markup.ts ----

var (
	qwenCallBlockOpenRe   = jsRegexp(`<\s*(call|function|tool|invoke)\b[^>]*>`, true)
	qwenParamOpenRe       = jsRegexp(`<\s*(?:parameter|param|argument|arg)\b[^>]*>`, true)
	qwenParamBoundaryRe   = jsRegexp(`<\s*(?:parameter|param|argument|arg)\b|<\s*\/\s*(?:parameter|param|argument|arg|call|function|tool|invoke)\s*>`, true)
	qwenNameChildRe       = jsRegexp(`<\s*(?:name|tool_name)\b[^>]*>([\s\S]*?)<\s*\/\s*(?:name|tool_name)\s*>`, true)
	selfClosingTagRe      = jsRegexp(`\/\s*>$`, false)
	qwenTagShorthandValRe = jsRegexp(`^<\s*[A-Za-z_][\w.-]*\b\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>/<]+))`, true)
	qwenNameAttrRe        = jsRegexp(`\bname\s*=\s*(?:"([^"]*)"|'([^']*)')`, true)
)

func isSelfClosingTag(openTag string) bool { return selfClosingTagRe.MatchString(openTag) }

func firstGroup(s string, m []int, groups ...int) (string, bool) {
	for _, g := range groups {
		if m[2*g] >= 0 {
			return s[m[2*g]:m[2*g+1]], true
		}
	}
	return "", false
}

// readQwenTagValue: ok=false is JS null.
func readQwenTagValue(openTag string) (string, bool) {
	if m := qwenTagShorthandValRe.FindStringSubmatchIndex(openTag); m != nil {
		if v, ok := firstGroup(openTag, m, 1, 2, 3); ok {
			return unescapeXml(v), true
		}
	}
	if m := qwenNameAttrRe.FindStringSubmatchIndex(openTag); m != nil {
		v, _ := firstGroup(openTag, m, 1, 2)
		return unescapeXml(v), true
	}
	return "", false
}

func readQwenCallToolName(openTag, body string) (string, bool) {
	if v, ok := readQwenTagValue(openTag); ok && jsTrim(v) != "" {
		return jsTrim(v), true
	}
	if m := qwenNameChildRe.FindStringSubmatchIndex(body); m != nil {
		child := body[m[2]:m[3]]
		if jsTrim(child) != "" {
			return jsTrim(unescapeXml(child)), true
		}
	}
	return "", false
}

// readFunctionBlockParams returns nil for JS null.
func readFunctionBlockParams(body string) *jsjson.Object {
	params := jsjson.NewObject()
	lastIndex := 0
	exec := func() []int {
		if lastIndex > len(body) {
			return nil
		}
		m := qwenParamOpenRe.FindStringIndex(body[lastIndex:])
		if m == nil {
			return nil
		}
		return []int{m[0] + lastIndex, m[1] + lastIndex}
	}
	for m := exec(); m != nil; m = exec() {
		openTag := body[m[0]:m[1]]
		key := ""
		if v, ok := readQwenTagValue(openTag); ok {
			key = jsTrim(v)
		}
		if key == "" {
			if isSelfClosingTag(openTag) {
				lastIndex = m[1]
				continue
			}
			return nil
		}
		if isPrototypeSensitiveArgumentKey(key) {
			return nil
		}
		valueStart := m[1]
		if isSelfClosingTag(openTag) {
			params.Set(key, "")
			lastIndex = valueStart
			continue
		}
		valueEnd := len(body)
		if b := qwenParamBoundaryRe.FindStringIndex(body[valueStart:]); b != nil {
			valueEnd = valueStart + b[0]
		}
		params.Set(key, jsTrim(body[valueStart:valueEnd]))
		lastIndex = valueEnd
	}
	return params
}

type tagSpan struct{ start, end int }

func findQwenCallCloseTag(text string, startIndex int, tagName string, beforeIndex int) (tagSpan, bool) {
	body := ""
	if beforeIndex > startIndex {
		body = text[startIndex:beforeIndex]
	}
	tagRe := jsRegexp(`<\s*(\/?)\s*(parameter|param|argument|arg)\b[^>]*>|<\s*\/\s*`+tagName+`\b[^>]*>`, true)
	parameterDepth := 0
	var fallback tagSpan
	hasFallback := false
	for _, m := range tagRe.FindAllStringSubmatchIndex(body, -1) {
		tag := body[m[0]:m[1]]
		if m[4] >= 0 && m[5] > m[4] {
			if m[2] >= 0 && m[3] > m[2] {
				parameterDepth = max(0, parameterDepth-1)
			} else if !isSelfClosingTag(tag) {
				parameterDepth++
			}
			continue
		}
		start := startIndex + m[0]
		closeTag := tagSpan{start, start + len(tag)}
		if parameterDepth == 0 {
			return closeTag, true
		}
		if !hasFallback {
			fallback, hasFallback = closeTag, true
		}
	}
	return fallback, hasFallback
}

// ---- generated-text-json-recovery.ts ----

func toToolCallPart(c *toolCallCandidate) recoveredPart {
	return recoveredPart{Type: "tool-call", ToolCallID: generateToolCallId(), ToolName: c.toolName, Input: c.input}
}

func toToolCallCandidate(toolName string, args any, tools []Tool) *toolCallCandidate {
	input, ok := coerceToolCallInput(toolName, args, tools)
	if !ok {
		return nil
	}
	return &toolCallCandidate{toolName, input}
}

var (
	orphanTagBeforeCallRe   = jsRegexp(`(?:<\/?tool_call>\s*)+$`, false)
	orphanTagAfterCallRe    = jsRegexp(`^(?:\s*<\/?tool_call>)+`, false)
	arrayPunctuationOnlyRe  = jsRegexp(`^[\s,[\]]*$`, false)
	recoveryToolNameKeys    = []string{"name", "tool", "function"}
	recoveryToolArgsKeys    = []string{"arguments", "parameters"}
	recoveryToolNameKeysAlt = strings.Join(recoveryToolNameKeys, "|")
)

func replaceFirst(s string, re interface{ FindStringIndex(string) []int }) string {
	if m := re.FindStringIndex(s); m != nil {
		return s[:m[0]] + s[m[1]:]
	}
	return s
}

func pushRecoveredTextSegment(out []recoveredPart, segment string) []recoveredPart {
	trimmed := replaceFirst(replaceFirst(segment, orphanTagAfterCallRe), orphanTagBeforeCallRe)
	if arrayPunctuationOnlyRe.MatchString(trimmed) {
		return out
	}
	if jsTrim(trimmed) != "" {
		out = append(out, recoveredPart{Type: "text", Text: trimmed})
	}
	return out
}

func readToolNameField(payload *jsjson.Object) (string, bool) {
	for _, key := range recoveryToolNameKeys {
		if !payload.Has(key) {
			continue
		}
		if s, ok := objGet(payload, key).(string); ok && jsTrim(s) != "" {
			return jsTrim(s), true
		}
	}
	return "", false
}

func readToolArgsField(payload *jsjson.Object) any {
	for _, key := range recoveryToolArgsKeys {
		if payload.Has(key) {
			return objGet(payload, key)
		}
	}
	return jsjson.NewObject()
}

func hasNameEnvelope(payload *jsjson.Object) bool {
	for _, key := range recoveryToolNameKeys {
		if s, ok := objGet(payload, key).(string); ok && s != "" {
			return true
		}
	}
	return false
}

func hasArgumentsEnvelope(payload *jsjson.Object) bool {
	for _, key := range recoveryToolArgsKeys {
		if !payload.Has(key) {
			continue
		}
		v := objGet(payload, key)
		if _, ok := v.(string); ok || isRecordValue(v) {
			return true
		}
	}
	return false
}

func hasToolNamed(tools []Tool, name string) bool {
	_, ok := findTool(tools, name)
	return ok
}

func textHasKnownToolReference(text string, tools []Tool) bool {
	for _, tool := range tools {
		name := jsEscapeRegExpCI(tool.Name)
		quoted := jsRegexp(`["'](?:`+recoveryToolNameKeysAlt+`)["']\s*:\s*["']`+name+`["']`, true)
		relaxed := jsRegexp(`(?:^|[{,]\s*)(?:`+recoveryToolNameKeysAlt+`)\s*:\s*["']`+name+`["']`, true)
		qwen := jsRegexp(`<\s*(?:call|function|tool|invoke)\b[^>]*(?:=\s*["']?`+name+`["']?|\bname\s*=\s*["']`+name+`["'])`, true)
		if quoted.MatchString(text) || relaxed.MatchString(text) || qwen.MatchString(text) {
			return true
		}
	}
	return false
}

func parseAsToolPayload(payload any, tools []Tool) *toolCallCandidate {
	rec, ok := asPlain(payload)
	if !ok {
		return nil
	}
	toolName, ok := readToolNameField(rec)
	if !ok || !hasToolNamed(tools, toolName) {
		return nil
	}
	rawArgs := readToolArgsField(rec)
	if s, ok := rawArgs.(string); ok && strings.HasPrefix(jsTrimStart(s), "{") && !toolCallTextHasPrototypeSensitiveKey(s) {
		if unwrapped, ok := parseJsonCandidate(s); ok && isRecordValue(unwrapped) {
			rawArgs = unwrapped
		}
	}
	if !isRecordValue(rawArgs) || toolCallInputHasPrototypeSensitiveKey(rawArgs) {
		return nil
	}
	return toToolCallCandidate(toolName, rawArgs, tools)
}

func isLikelyArgumentsShapeForTool(args *jsjson.Object, tool Tool) bool {
	unwrapped, ok := asPlain(unwrapJsonSchema(tool.InputSchema))
	if !ok || getSchemaType(unwrapped) != "object" {
		return false
	}
	props, ok := asPlain(objGet(unwrapped, "properties"))
	if !ok {
		return false
	}
	keys := args.Keys()
	if len(keys) == 0 {
		return false
	}
	for _, k := range keys {
		if props.Has(k) {
			return true
		}
	}
	return false
}

func parseAsArgumentsOnly(payload any, tools []Tool) *toolCallCandidate {
	if len(tools) != 1 {
		return nil
	}
	rec, ok := asPlain(payload)
	if !ok || hasNameEnvelope(rec) || hasArgumentsEnvelope(rec) {
		return nil
	}
	if !isLikelyArgumentsShapeForTool(rec, tools[0]) || toolCallInputHasPrototypeSensitiveKey(rec) {
		return nil
	}
	return toToolCallCandidate(tools[0].Name, rec, tools)
}

func looksLikeKnownToolCandidate(payload any, tools []Tool) bool {
	rec, ok := asPlain(payload)
	if !ok {
		return false
	}
	if name, ok := readToolNameField(rec); ok && hasToolNamed(tools, name) {
		return true
	}
	return len(tools) == 1 && !hasNameEnvelope(rec) && !hasArgumentsEnvelope(rec) && isLikelyArgumentsShapeForTool(rec, tools[0])
}

func isSensitiveRejectedJsonCandidate(c jsonLikeCandidate, tools []Tool) bool {
	rawSensitive := toolCallTextHasPrototypeSensitiveKey(c.text)
	parsed, parsedOK := parseJsonCandidate(c.text)
	var p any = jsjson.Undefined
	if parsedOK {
		p = parsed
	}
	known := looksLikeKnownToolCandidate(p, tools)
	structural := parsedOK && hasPrototypeSensitiveStructuralKey(parsed)
	stringArgs := false
	if rec, ok := asPlain(p); ok {
		if s, ok := readToolArgsField(rec).(string); ok {
			stringArgs = toolCallTextHasPrototypeSensitiveKey(s)
		}
	}
	inputSensitive := known && parsedOK && toolCallInputHasPrototypeSensitiveKey(parsed)
	if !(rawSensitive || structural || stringArgs || inputSensitive) {
		return false
	}
	if known {
		return true
	}
	return textHasKnownToolReference(c.text, tools)
}

func resolveCandidatePayload(c jsonLikeCandidate, tools []Tool) *toolCallCandidate {
	if toolCallTextHasPrototypeSensitiveKey(c.text) {
		return nil
	}
	parsed, ok := parseJsonCandidate(c.text)
	if !ok || hasPrototypeSensitiveStructuralKey(parsed) {
		return nil
	}
	if p := parseAsToolPayload(parsed, tools); p != nil {
		return p
	}
	return parseAsArgumentsOnly(parsed, tools)
}

type qwenBlock struct {
	startIndex, endIndex int
	toolName             string
	body                 string
}

// scanQwenCallBlocks walks the call-block opens the way both span
// extractors do, yielding blocks whose tool name is known.
func scanQwenCallBlocks(text string, tools []Tool) []qwenBlock {
	var out []qwenBlock
	opens := qwenCallBlockOpenRe.FindAllStringSubmatchIndex(text, -1)
	for index, open := range opens {
		tagName := strings.ToLower(text[open[2]:open[3]])
		openTag := text[open[0]:open[1]]
		bodyStart := open[1]
		nextOpenIndex := len(text)
		if index+1 < len(opens) {
			nextOpenIndex = opens[index+1][0]
		}
		selfClosing := isSelfClosingTag(openTag)
		var closeTag tagSpan
		hasClose := false
		if !selfClosing {
			closeTag, hasClose = findQwenCallCloseTag(text, bodyStart, tagName, nextOpenIndex)
		}
		bodyEnd := nextOpenIndex
		if hasClose {
			bodyEnd = closeTag.start
		}
		body := ""
		if !selfClosing && bodyEnd > bodyStart {
			body = text[bodyStart:bodyEnd]
		}
		toolName, ok := readQwenCallToolName(openTag, body)
		if !ok || !hasToolNamed(tools, toolName) {
			continue
		}
		endIndex := nextOpenIndex
		if selfClosing {
			endIndex = open[0] + len(openTag)
		} else if hasClose {
			endIndex = closeTag.end
		}
		out = append(out, qwenBlock{open[0], endIndex, toolName, body})
	}
	return out
}

func extractFunctionBlockCallSpans(text string, tools []Tool) []recoverySpan {
	var spans []recoverySpan
	for _, b := range scanQwenCallBlocks(text, tools) {
		params := readFunctionBlockParams(b.body)
		if params == nil {
			continue
		}
		if payload := toToolCallCandidate(b.toolName, params, tools); payload != nil {
			spans = append(spans, recoverySpan{b.startIndex, b.endIndex, payload})
		}
	}
	return spans
}

func extractSensitiveFunctionBlockDropSpans(text string, tools []Tool) []recoverySpan {
	if !toolCallTextHasPrototypeSensitiveKey(text) {
		return nil
	}
	var spans []recoverySpan
	for _, b := range scanQwenCallBlocks(text, tools) {
		if toolCallTextHasPrototypeSensitiveKey(text[b.startIndex:max(b.startIndex, b.endIndex)]) {
			spans = append(spans, recoverySpan{b.startIndex, b.endIndex, nil})
		}
	}
	return spans
}

var (
	toolCallBlockOpenRe = jsRegexp(`<tool_call\s*>`, true)
	closingTagRe        = jsRegexp(`<\/\s*([A-Za-z_][\w.:-]*)\s*>`, false)
)

type yamlBlock struct {
	startIndex, endIndex int
	body                 string
	closeTagName         string
	hasCloseTag          bool
}

func scanYamlToolCallBlocks(text string) []yamlBlock {
	var out []yamlBlock
	opens := toolCallBlockOpenRe.FindAllStringIndex(text, -1)
	for i, m := range opens {
		bodyStart := m[1]
		blockEnd := len(text)
		if i+1 < len(opens) {
			blockEnd = opens[i+1][0]
		}
		body := text[bodyStart:blockEnd]
		endIndex := blockEnd
		b := yamlBlock{startIndex: m[0]}
		if cm := closingTagRe.FindStringSubmatchIndex(body); cm != nil {
			b.closeTagName = body[cm[2]:cm[3]]
			b.hasCloseTag = true
			endIndex = bodyStart + cm[1]
			body = body[:cm[0]]
		}
		b.endIndex = endIndex
		b.body = body
		out = append(out, b)
	}
	return out
}

func lastColonSegment(s string) string {
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func resolveYamlBlockPayload(mapping *jsjson.Object, b yamlBlock, tools []Tool) *toolCallCandidate {
	if name, ok := readToolNameField(mapping); ok && hasToolNamed(tools, name) {
		args := readToolArgsField(mapping)
		if args == nil || isUndef(args) {
			args = jsjson.NewObject()
		}
		if isRecordValue(args) && !toolCallInputHasPrototypeSensitiveKey(args) {
			return toToolCallCandidate(name, args, tools)
		}
		return nil
	}
	if b.hasCloseTag && b.closeTagName != "" {
		for _, name := range []string{b.closeTagName, lastColonSegment(b.closeTagName)} {
			if hasToolNamed(tools, name) {
				return toToolCallCandidate(name, mapping, tools)
			}
		}
	}
	if len(tools) == 1 && isLikelyArgumentsShapeForTool(mapping, tools[0]) {
		return toToolCallCandidate(tools[0].Name, mapping, tools)
	}
	return nil
}

func extractYamlToolCallBlockSpans(text string, tools []Tool) []recoverySpan {
	var spans []recoverySpan
	for _, b := range scanYamlToolCallBlocks(text) {
		parsed, ok := yamlParse(b.body)
		if !ok {
			continue
		}
		mapping, ok := asPlain(parsed)
		if !ok || toolCallInputHasPrototypeSensitiveKey(mapping) {
			continue
		}
		if payload := resolveYamlBlockPayload(mapping, b, tools); payload != nil {
			spans = append(spans, recoverySpan{b.startIndex, b.endIndex, payload})
		}
	}
	return spans
}

func extractSensitiveYamlToolCallBlockDropSpans(text string, tools []Tool) []recoverySpan {
	var spans []recoverySpan
	for _, b := range scanYamlToolCallBlocks(text) {
		parsed, ok := yamlParse(b.body)
		if !ok {
			continue
		}
		mapping, ok := asPlain(parsed)
		if !ok || !toolCallInputHasPrototypeSensitiveKey(mapping) {
			continue
		}
		envelopeName, hasEnvelope := readToolNameField(mapping)
		closeName := ""
		if b.hasCloseTag {
			closeName = lastColonSegment(b.closeTagName)
		}
		knownEnvelope := hasEnvelope && hasToolNamed(tools, envelopeName)
		knownClose := closeName != "" && hasToolNamed(tools, closeName)
		likelySingle := len(tools) == 1 && isLikelyArgumentsShapeForTool(mapping, tools[0])
		if knownEnvelope || knownClose || likelySingle {
			spans = append(spans, recoverySpan{b.startIndex, b.endIndex, nil})
		}
	}
	return spans
}

type recoveryResult struct {
	kind    string // "recovered" | "dropped-sensitive-candidate" | "none"
	content []recoveredPart
}

func recoverToolCallFromJsonCandidatesWithStatus(text string, tools []Tool) recoveryResult {
	if len(tools) == 0 {
		return recoveryResult{kind: "none"}
	}
	var spans []recoverySpan
	for _, c := range extractJsonLikeCandidates(text) {
		if payload := resolveCandidatePayload(c, tools); payload != nil {
			spans = append(spans, recoverySpan{c.startIndex, c.endIndex, payload})
		} else if isSensitiveRejectedJsonCandidate(c, tools) {
			spans = append(spans, recoverySpan{c.startIndex, c.endIndex, nil})
		}
	}
	spans = append(spans, extractFunctionBlockCallSpans(text, tools)...)
	spans = append(spans, extractSensitiveFunctionBlockDropSpans(text, tools)...)
	spans = append(spans, extractYamlToolCallBlockSpans(text, tools)...)
	spans = append(spans, extractSensitiveYamlToolCallBlockDropSpans(text, tools)...)
	for _, d := range extractSensitiveIncompleteToolCallDropSpans(text, tools) {
		spans = append(spans, recoverySpan{d.StartIndex, d.EndIndex, nil})
	}
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].startIndex == spans[j].startIndex {
			return spans[i].endIndex > spans[j].endIndex
		}
		return spans[i].startIndex < spans[j].startIndex
	})
	var out []recoveredPart
	cursor := 0
	recoveredAny, droppedAny := false, false
	for _, span := range spans {
		if span.startIndex < cursor {
			continue
		}
		out = pushRecoveredTextSegment(out, text[cursor:max(cursor, span.startIndex)])
		cursor = span.endIndex
		if span.payload != nil {
			out = append(out, toToolCallPart(span.payload))
			recoveredAny = true
		} else {
			droppedAny = true
		}
	}
	if recoveredAny || droppedAny {
		out = pushRecoveredTextSegment(out, text[min(cursor, len(text)):])
	}
	if !recoveredAny {
		if droppedAny {
			return recoveryResult{kind: "dropped-sensitive-candidate", content: out}
		}
		return recoveryResult{kind: "none"}
	}
	return recoveryResult{kind: "recovered", content: out}
}

// recoverToolCallFromJsonCandidates returns nil for JS null.
func recoverToolCallFromJsonCandidates(text string, tools []Tool) []recoveredPart {
	r := recoverToolCallFromJsonCandidatesWithStatus(text, tools)
	if r.kind != "recovered" {
		return nil
	}
	if r.content == nil {
		return []recoveredPart{}
	}
	return r.content
}
