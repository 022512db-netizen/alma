package hermes

// Port of @ai-sdk-tool/parser 5.1.4 dist/src-CytHQk7d.js:
//   - src/core/utils/structured-text-escapes.ts
//   - src/core/utils/prototype-sensitive-keys.ts
//   - src/core/utils/protocol-utils.ts (the parts the Hermes path uses)
//   - src/core/utils/generated-text-sensitive-candidates.ts

import (
	"errors"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// ---- structured-text-escapes.ts ----

var (
	xmlEntityRegex          = polJsRegexp(`&(#x[0-9a-fA-F]+|#\d+|amp|lt|gt|quot|apos);`, true)
	xmlNestedAmpEntityRegex = polJsRegexp(`&(?:amp;)+(#x[0-9a-fA-F]+|#\d+|amp|lt|gt|quot|apos);`, true)
	jsonUnicodeEscapeRegex  = polJsRegexp(`\\+u([0-9a-fA-F]{4})`, false)
)

var xmlNamedEntities = map[string]string{
	"amp":  "&",
	"apos": "'",
	"gt":   ">",
	"lt":   "<",
	"quot": "\"",
}

const (
	maxXMLCodePoint          = 1114111
	maxXMLEntityDecodePasses = 4
)

func polHexVal(c byte) rune {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0')
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + 10
	default:
		return rune(c-'A') + 10
	}
}

// decodeJsonUnicodeEscapes replaces every `\+uXXXX` with its code unit.
func decodeJsonUnicodeEscapes(text string) string {
	idx := jsonUnicodeEscapeRegex.FindAllStringSubmatchIndex(text, -1)
	if idx == nil {
		return text
	}
	out := make([]byte, 0, len(text))
	last := 0
	for _, m := range idx {
		out = append(out, text[last:m[0]]...)
		h := text[m[2]:m[3]]
		cu := polHexVal(h[0])<<12 | polHexVal(h[1])<<8 | polHexVal(h[2])<<4 | polHexVal(h[3])
		out = polAppendCodeUnit(out, cu)
		last = m[1]
	}
	out = append(out, text[last:]...)
	return polJoinSurrogates(string(out))
}

func decodeXmlEntity(match, entity string) string {
	normalized := strings.ToLower(entity)
	codePoint := -1.0
	switch {
	case strings.HasPrefix(normalized, "#x"):
		codePoint = polParseIntSaturating(normalized[2:], 16)
	case strings.HasPrefix(normalized, "#"):
		codePoint = polParseIntSaturating(normalized[1:], 10)
	}
	if codePoint >= 0 && codePoint <= maxXMLCodePoint {
		return string(polAppendCodeUnit(nil, rune(codePoint)))
	}
	if v, ok := xmlNamedEntities[normalized]; ok {
		return v
	}
	return match
}

// polParseIntSaturating parses digits already validated by the entity regex;
// overflow saturates (only the <= MAX_XML_CODE_POINT comparison matters).
func polParseIntSaturating(digits string, base float64) float64 {
	v := 0.0
	for i := 0; i < len(digits); i++ {
		v = v*base + float64(polHexVal(digits[i]))
		if v > math.MaxInt32 {
			return math.MaxInt32
		}
	}
	return v
}

func polReplaceEntities(re interface {
	FindAllStringSubmatchIndex(string, int) [][]int
}, text string) string {
	idx := re.FindAllStringSubmatchIndex(text, -1)
	if idx == nil {
		return text
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		b.WriteString(text[last:m[0]])
		b.WriteString(decodeXmlEntity(text[m[0]:m[1]], text[m[2]:m[3]]))
		last = m[1]
	}
	b.WriteString(text[last:])
	return polJoinSurrogates(b.String())
}

func decodeXmlEntities(text string) string {
	decoded := text
	for pass := 0; pass < maxXMLEntityDecodePasses; pass++ {
		next := polReplaceEntities(xmlEntityRegex, polReplaceEntities(xmlNestedAmpEntityRegex, decoded))
		if next == decoded {
			return decoded
		}
		decoded = next
	}
	return decoded
}

func decodeStructuredTextEscapes(text string) string {
	return decodeJsonUnicodeEscapes(decodeXmlEntities(decodeJsonUnicodeEscapes(text)))
}

// ---- prototype-sensitive-keys.ts ----

const protoKeyAlt = `(?:__proto__|constructor|prototype)`

var (
	prototypeSensitiveJSONKeyTextRegex = polJsRegexp(`\\?["']`+protoKeyAlt+`\\?["']\s*:|[{,]\s*`+protoKeyAlt+`\s*:`, false)
	// The JS source's lookahead `(?=[^>]*\bname\s*=\s*(...|P(?=[\s/>]|$)))`
	// closes its alternative, so for .test() it is the same as consuming it.
	prototypeSensitiveTextRegex = polJsRegexp(
		`\\?["']`+protoKeyAlt+`\\?["']\s*:`+
			`|[{,]\s*`+protoKeyAlt+`\s*:`+
			`|<\s*`+protoKeyAlt+`(?:\s|>|\/|$)`+
			`|<\s*(?:parameter|param|argument|arg)\s*=\s*["']?`+protoKeyAlt+`(?:["']?\s|["']?\s*\/?>|$)`+
			`|<\s*(?:parameter|param|argument|arg)\b[^>]*\bname\s*=\s*(?:"\s*`+protoKeyAlt+`\s*"|'\s*`+protoKeyAlt+`\s*'|`+protoKeyAlt+`(?:[\s/>]|$))`+
			`|<\s*(?:parameter|param|argument|arg)\s*>\s*`+protoKeyAlt+`\s*<\s*\/\s*(?:parameter|param|argument|arg)\s*>`, true)
	prototypeSensitiveXMLTextKeyRegex            = polJsRegexp(`<\s*[A-Za-z_][\w.:-]*\b[^>]*>\s*(?:<!\[CDATA\[)?\s*(?:__proto__\s*:|(?:constructor|prototype)\s*:\s*(?:$|\r?\n|[\[{"']|[^\r\n<]*\r?\n\s*(?:"[^"\r\n]+"|'[^'\r\n]+'|[A-Za-z0-9_][A-Za-z0-9_.-]*)\s*:))`, true)
	prototypeSensitiveYAMLKeyTextRegex           = polJsRegexp(`(?:^|\n)\s*`+protoKeyAlt+`\s*:`, true)
	protoPropertyYAMLKeyTextRegex                = polJsRegexp(`(?:^|\n)\s*__proto__\s*:`, true)
	prototypeSensitiveStringYAMLKeyTextRegex     = polJsRegexp(`(?:^|\n)\s*(?:constructor|prototype)\s*:\s*(?:$|\r?\n|[\[{"'])`, true)
	prototypeSensitiveStructuredYAMLKeyTextRegex = polJsRegexp(`(?:^|\n)\s*`+protoKeyAlt+`\s*:\s*(?:$|\r?\n|[\[{"']|true\b|false\b|null\b|[-+]?\d)`, true)
	yamlMappingKeyTextRegex                      = polJsRegexp(`(?:^|\n)\s*(?:"[^"\r\n]+"|'[^'\r\n]+'|[A-Za-z0-9_][A-Za-z0-9_.-]*)\s*:`, false)
)

// enqueueRecordOwnValues pushes a record's own values; true when an own key
// is (or \u-decodes to) a prototype-sensitive key.
func enqueueRecordOwnValues(record *jsjson.Object, stack *[]any) bool {
	for _, key := range record.Keys() {
		if isPrototypeSensitiveArgumentKey(key) || isPrototypeSensitiveArgumentKey(decodeJsonUnicodeEscapes(key)) {
			return true
		}
		v, _ := record.Get(key)
		*stack = append(*stack, v)
	}
	return false
}

// enqueueArrayItems: true when value is an array (its items are pushed the
// first time it is seen).
func enqueueArrayItems(value any, seen polSeenSet, stack *[]any) bool {
	arr, ok := polAsArray(value)
	if !ok {
		return false
	}
	if !seen.has(arr) {
		seen.add(arr)
		*stack = append(*stack, arr...)
	}
	return true
}

func polParseJsonText(text string) (any, bool) {
	v, err := jsjson.DecodeString(text)
	if err != nil {
		return nil, false
	}
	return v, true
}

// polParseRelaxedJsonText: (value, ok, sawPrototypeSensitiveKey).
func polParseRelaxedJsonText(text string) (any, bool, bool) {
	v, saw, err := rjsonParsePrototypeSafe(text)
	return v, err == nil, saw
}

func toolCallTextHasPrototypeSensitiveKey(text string) bool {
	decoded := decodeStructuredTextEscapes(text)
	return prototypeSensitiveTextRegex.MatchString(decoded) || prototypeSensitiveXMLTextKeyRegex.MatchString(decoded) || hasPrototypeSensitiveYamlKeyText(decoded)
}

func hasPrototypeSensitiveYamlKeyText(text string) bool {
	if !prototypeSensitiveYAMLKeyTextRegex.MatchString(text) {
		return false
	}
	if prototypeSensitiveStructuredYAMLKeyTextRegex.MatchString(text) {
		return true
	}
	return len(yamlMappingKeyTextRegex.FindAllStringIndex(text, -1)) > 1
}

func stringLeafHasPrototypeSensitiveYamlKeyText(text string) bool {
	if protoPropertyYAMLKeyTextRegex.MatchString(text) {
		return true
	}
	if !prototypeSensitiveYAMLKeyTextRegex.MatchString(text) {
		return false
	}
	if prototypeSensitiveStringYAMLKeyTextRegex.MatchString(text) {
		return true
	}
	return len(yamlMappingKeyTextRegex.FindAllStringIndex(text, -1)) > 1
}

func stringLeafHasPrototypeSensitiveArgumentKey(text string) bool {
	decoded := polJsTrimStart(decodeStructuredTextEscapes(text))
	looksJSONLike := strings.HasPrefix(decoded, "{") || strings.HasPrefix(decoded, "[")
	if looksJSONLike {
		if v, ok := polParseJsonText(text); ok {
			return hasPrototypeSensitiveArgumentValue(v)
		}
		v, ok, saw := polParseRelaxedJsonText(text)
		if saw {
			return true
		}
		if ok {
			return hasPrototypeSensitiveArgumentValue(v)
		}
	}
	if !(looksJSONLike || strings.HasPrefix(decoded, "<") || prototypeSensitiveYAMLKeyTextRegex.MatchString(decoded) || yamlMappingKeyTextRegex.MatchString(decoded)) {
		return false
	}
	if stringLeafHasPrototypeSensitiveYamlKeyText(decoded) {
		return true
	}
	if prototypeSensitiveYAMLKeyTextRegex.MatchString(decoded) {
		return false
	}
	return toolCallTextHasPrototypeSensitiveKey(text)
}

// hasPrototypeSensitiveStructuralKey walks arrays and records for an own
// prototype-sensitive key. (hasUnsafePrototype never holds for jsjson values:
// they all have Object.prototype or a null prototype.)
func hasPrototypeSensitiveStructuralKey(value any) bool {
	seen := polSeenSet{}
	stack := []any{value}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if enqueueArrayItems(current, seen, &stack) {
			continue
		}
		rec := polAsRecord(current)
		if rec == nil || seen.has(rec) {
			continue
		}
		seen.add(rec)
		if enqueueRecordOwnValues(rec, &stack) {
			return true
		}
	}
	return false
}

func hasPrototypeSensitiveArgumentValue(value any) bool {
	seen := polSeenSet{}
	stack := []any{value}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s, ok := current.(string); ok {
			if stringLeafHasPrototypeSensitiveArgumentKey(s) {
				return true
			}
			continue
		}
		if enqueueArrayItems(current, seen, &stack) {
			continue
		}
		rec := polAsRecord(current)
		if rec == nil || seen.has(rec) {
			continue
		}
		seen.add(rec)
		if enqueueRecordOwnValues(rec, &stack) {
			return true
		}
	}
	return false
}

// toolCallInputHasPrototypeSensitiveKey: input is any jsjson value; a string
// is parsed (strict, then relaxed, then scanned as text).
func toolCallInputHasPrototypeSensitiveKey(input any) bool {
	text, ok := input.(string)
	if !ok {
		return hasPrototypeSensitiveArgumentValue(input)
	}
	if v, ok := polParseJsonText(text); ok {
		return hasPrototypeSensitiveArgumentValue(v)
	}
	v, ok, saw := polParseRelaxedJsonText(text)
	if saw {
		return true
	}
	if ok {
		return hasPrototypeSensitiveArgumentValue(v)
	}
	return prototypeSensitiveJSONKeyTextRegex.MatchString(text) || toolCallTextHasPrototypeSensitiveKey(text)
}

// ---- protocol-utils.ts ----

const redactedSensitiveToolCallText = "[redacted sensitive tool call]"

var prototypeSensitiveErrorDetailRegex = polJsRegexp(`\b(?:__proto__|constructor|prototype)\b|prototype-sensitive`, true)

// extractToolNames is `tools.map((t) => t.name).filter(Boolean)`.
func extractToolNames(tools []Tool) []string {
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		if t.Name != "" {
			names = append(names, t.Name)
		}
	}
	return names
}

// addTextSegment appends {type: "text", text} when text is not blank.
func addTextSegment(text string, processedElements *[]any) {
	if polJsTrim(text) != "" {
		*processedElements = append(*processedElements, jsjson.Obj("type", "text", "text", text))
	}
}

// safeToolCallMetadataText: non-string values pass through.
func safeToolCallMetadataText(text any) any {
	s, ok := text.(string)
	if !ok {
		return text
	}
	if toolCallTextHasPrototypeSensitiveKey(s) {
		return redactedSensitiveToolCallText
	}
	return s
}

// errorHasPrototypeSensitiveDetails checks the message and the Unwrap chain
// (Go errors have no .stack; a cause is the wrapped error).
func errorHasPrototypeSensitiveDetails(err error) bool {
	msg := err.Error()
	if prototypeSensitiveErrorDetailRegex.MatchString(msg) || toolCallTextHasPrototypeSensitiveKey(msg) {
		return true
	}
	if cause := errors.Unwrap(err); cause != nil {
		return errorHasPrototypeSensitiveDetails(cause)
	}
	return false
}

func safeToolCallMetadataValue(value any) any {
	if s, ok := value.(string); ok {
		if toolCallInputHasPrototypeSensitiveKey(s) {
			return redactedSensitiveToolCallText
		}
		return s
	}
	if err, ok := value.(error); ok {
		if errorHasPrototypeSensitiveDetails(err) {
			return redactedSensitiveToolCallText
		}
		return value
	}
	if toolCallInputHasPrototypeSensitiveKey(value) {
		return redactedSensitiveToolCallText
	}
	return value
}

// safeToolCallMetadataError: sourceText is checked when it is a string.
func safeToolCallMetadataError(err any, sourceText any) any {
	if s, ok := sourceText.(string); ok && toolCallTextHasPrototypeSensitiveKey(s) {
		return redactedSensitiveToolCallText
	}
	return safeToolCallMetadataValue(err)
}

// parseFailure mirrors logParseFailure's options object.
type parseFailure struct {
	Phase   string
	Reason  string
	Snippet any
	Error   any
}

// logParseFailure is debug logging (DEBUG_PARSER_MW=parse); a no-op here.
func logParseFailure(parseFailure) {}

// ---- generated-text-sensitive-candidates.ts ----

var (
	toolCallOpenRegex  = polJsRegexp(`<tool_call\b[^>]*>`, true)
	toolCallCloseRegex = polJsRegexp(`<\/tool_call\s*>`, true)
)

// dropSpan is a byte range [StartIndex, EndIndex) of the text.
type dropSpan struct {
	StartIndex int
	EndIndex   int
	DropReason string
}

type jsonCharScanState struct {
	depth              int
	escaping, inString bool
}

func scanJsonChar(state jsonCharScanState, char byte) jsonCharScanState {
	if state.inString {
		if state.escaping {
			state.escaping = false
			return state
		}
		if char == '\\' {
			state.escaping = true
			return state
		}
		if char == '"' {
			state.inString = false
		}
		return state
	}
	switch char {
	case '"':
		state.inString = true
	case '{':
		state.depth++
	case '}':
		state.depth = max(0, state.depth-1)
	}
	return state
}

// findJsonObjectEnd returns the index after the closing brace, or -1.
func findJsonObjectEnd(text string, startIndex int) int {
	var state jsonCharScanState
	for index := startIndex; index < len(text); index++ {
		char := text[index]
		state = scanJsonChar(state, char)
		if !state.inString && char == '}' && state.depth == 0 {
			return index + 1
		}
	}
	return -1
}

func hasKnownJsonToolReference(text string, toolNames []string) bool {
	normalizedText := decodeStructuredTextEscapes(text)
	for _, toolName := range toolNames {
		name := polJsEscapeRegExpCI(toolName)
		quoted := polJsRegexp(`["'](?:name|tool|function)["']\s*:\s*["']`+name+`["']`, true)
		relaxed := polJsRegexp(`(?:^|[{,]\s*)(?:name|tool|function)\s*:\s*["']`+name+`["']`, true)
		if quoted.MatchString(normalizedText) || relaxed.MatchString(normalizedText) {
			return true
		}
	}
	return false
}

func isSensitiveKnownToolText(text string, toolNames []string, allowSingleToolArgs bool) bool {
	if !toolCallTextHasPrototypeSensitiveKey(text) {
		return false
	}
	return hasKnownJsonToolReference(text, toolNames) || allowSingleToolArgs && len(toolNames) == 1
}

func polFindRegexIndex(text string, re interface{ FindStringIndex(string) []int }) int {
	if m := re.FindStringIndex(text); m != nil {
		return m[0]
	}
	return -1
}

// findIncompleteGenericToolCallEnd returns -1 for JS null.
func findIncompleteGenericToolCallEnd(text string, bodyStart int) int {
	body := text[bodyStart:]
	closeIndex := polFindRegexIndex(body, toolCallCloseRegex)
	nextOpenIndex := polFindRegexIndex(body, toolCallOpenRegex)
	if closeIndex != -1 && (nextOpenIndex == -1 || closeIndex < nextOpenIndex) {
		return -1
	}
	if nextOpenIndex == -1 {
		return len(text)
	}
	return bodyStart + nextOpenIndex
}

func namedXmlOpenRegexSource(tagName string) string {
	// `<\s*TAG(?=\s|>|/)[^>]*>` without the lookahead.
	return `<\s*` + polJsEscapeRegExpCI(tagName) + `(?:>|[\s/][^>]*>)`
}

func findIncompleteNamedXmlEnd(text, tagName string, bodyStart int) int {
	body := text[bodyStart:]
	closeIndex := polFindRegexIndex(body, polJsRegexp(`</\s*`+polJsEscapeRegExpCI(tagName)+`\s*>`, true))
	nextOpenIndex := polFindRegexIndex(body, polJsRegexp(namedXmlOpenRegexSource(tagName), true))
	if closeIndex != -1 && (nextOpenIndex == -1 || closeIndex < nextOpenIndex) {
		return -1
	}
	if nextOpenIndex == -1 {
		return len(text)
	}
	return bodyStart + nextOpenIndex
}

func addDropSpan(spans []dropSpan, startIndex, endIndex int) []dropSpan {
	if startIndex < endIndex {
		spans = append(spans, dropSpan{StartIndex: startIndex, EndIndex: endIndex, DropReason: "prototype-sensitive-tool-candidate"})
	}
	return spans
}

func collectGenericToolCallSpans(text string, toolNames []string) []dropSpan {
	var spans []dropSpan
	for _, m := range toolCallOpenRegex.FindAllStringIndex(text, -1) {
		startIndex := m[0]
		endIndex := findIncompleteGenericToolCallEnd(text, m[1])
		if endIndex != -1 && isSensitiveKnownToolText(text[startIndex:endIndex], toolNames, true) {
			spans = addDropSpan(spans, startIndex, endIndex)
		}
	}
	return spans
}

func collectNamedXmlToolSpans(text string, toolNames []string) []dropSpan {
	var spans []dropSpan
	for _, toolName := range toolNames {
		openTag := polJsRegexp(namedXmlOpenRegexSource(toolName), true)
		for _, m := range openTag.FindAllStringIndex(text, -1) {
			startIndex := m[0]
			endIndex := findIncompleteNamedXmlEnd(text, toolName, m[1])
			if endIndex != -1 && toolCallTextHasPrototypeSensitiveKey(text[startIndex:endIndex]) {
				spans = addDropSpan(spans, startIndex, endIndex)
			}
		}
	}
	return spans
}

func collectUnbalancedJsonSpans(text string, toolNames []string) []dropSpan {
	var spans []dropSpan
	for index := 0; index < len(text); index++ {
		if text[index] != '{' {
			continue
		}
		if findJsonObjectEnd(text, index) != -1 {
			continue
		}
		if isSensitiveKnownToolText(text[index:], toolNames, false) {
			spans = addDropSpan(spans, index, len(text))
			break
		}
	}
	return spans
}

// extractSensitiveIncompleteToolCallDropSpans returns byte-offset spans.
func extractSensitiveIncompleteToolCallDropSpans(text string, tools []Tool) []dropSpan {
	if !toolCallTextHasPrototypeSensitiveKey(text) {
		return nil
	}
	toolNames := extractToolNames(tools)
	if len(toolNames) == 0 {
		return nil
	}
	var spans []dropSpan
	spans = append(spans, collectGenericToolCallSpans(text, toolNames)...)
	spans = append(spans, collectNamedXmlToolSpans(text, toolNames)...)
	spans = append(spans, collectUnbalancedJsonSpans(text, toolNames)...)
	return spans
}
