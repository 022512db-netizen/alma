package hermes

// Port of hermes-json-repair.ts (@ai-sdk-tool/parser 5.1.4) except the
// pieces listed with the policy layer (topLevelNullArgumentMatchesToolSchema,
// normalizeInvalidJsonEscapes): a best-effort repair of a <tool_call> body
// whose string values carry unescaped quotes.

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

const repairMaxArgsBodySize = 102400

var (
	repairFirstKeyRe      = jsRegexp(`^\s*"([^"]+)"\s*:\s*`, false)
	repairKVPatternRe     = jsRegexp(`,\s*"([^"]+)"\s*:\s*`, false)
	repairTrailingCommaRe = jsRegexp(`,\s*$`, false)
)

func getTopLevelPositionMap(body string) []bool {
	top := make([]bool, len(body)+1)
	depth := 0
	inStr, esc := false, false
	top[0] = true
	for i := 0; i < len(body); i++ {
		c := body[i]
		if esc {
			esc = false
		} else if c == '\\' && inStr {
			esc = true
		} else if c == '"' {
			inStr = !inStr
		} else if !inStr {
			if c == '{' || c == '[' {
				depth++
			}
			if c == '}' || c == ']' {
				depth--
			}
		}
		top[i+1] = depth == 0
	}
	return top
}

func hasCommaAfterWhitespace(text string, from int) bool {
	return charAt(text, skipJsonWhitespace(text, from)) == ","
}

func hasTrailingTopLevelFieldAfterArgumentsObject(body string) bool {
	state := &jsonScanState{}
	for index := 0; index < len(body); index++ {
		c := body[index]
		if consumeJsonStringScanChar(state, c) {
			continue
		}
		if consumeJsonDepthOpen(state, c) {
			continue
		}
		if close := consumeJsonDepthClose(state, c); close == "none" || close == "nested-close" {
			continue
		}
		if hasCommaAfterWhitespace(body, index+1) {
			return true
		}
	}
	return false
}

func findLikelyRepairArgumentsClose(raw string, argsStart int) int {
	state := &jsonScanState{depth: 1}
	for index := argsStart; index < len(raw); index++ {
		c := raw[index]
		if consumeJsonStringScanChar(state, c) {
			continue
		}
		if consumeJsonDepthOpen(state, c) {
			continue
		}
		if consumeJsonDepthClose(state, c) == "none" || state.depth > 0 {
			continue
		}
		next := charAt(raw, skipJsonWhitespace(raw, index+1))
		if next == "" || next == "," || next == "}" {
			return index
		}
		state.depth = 1
	}
	return -1
}

func hasStrictTopLevelFieldAfterArgumentsClose(raw string, argsClose int) bool {
	cursor := skipJsonWhitespace(raw, argsClose+1)
	if charAt(raw, cursor) != "," {
		return false
	}
	cursor = skipJsonWhitespace(raw, cursor+1)
	return charAt(raw, cursor) == `"`
}

// jsSpaceEndingAt reports whether the character ending at byte end (exclusive)
// is JS \s, and its start.
func jsSpaceEndingAt(s string, end int) (bool, int) {
	ok, w := isJSSpaceBefore(s, end)
	return ok, end - w
}

func findRepairArgumentsBody(raw string) (string, bool) {
	valueStart, ok := findStrictTopLevelJsonPropertyValueStart(raw, "arguments")
	if !ok || raw[valueStart] != '{' {
		return "", false
	}
	argsStart := valueStart + 1
	if c := findLikelyRepairArgumentsClose(raw, argsStart); c != -1 && hasStrictTopLevelFieldAfterArgumentsClose(raw, c) {
		return "", false
	}
	// Walk back over whitespace characters (a multi-byte JS space is one
	// character) to the closing braces.
	backToBrace := func(from int) int {
		for i := from; i >= argsStart; {
			if raw[i] == '}' {
				return i
			}
			sp, start := jsSpaceEndingAt(raw, i+1)
			if !sp {
				return -1
			}
			i = start - 1
		}
		return -1
	}
	outerClose := backToBrace(len(raw) - 1)
	if outerClose == -1 {
		return "", false
	}
	argsClose := backToBrace(outerClose - 1)
	if argsClose == -1 {
		return "", false
	}
	return raw[argsStart:argsClose], true
}

func parseArgsBodyWithoutRepair(body string, policy *argumentKeyPolicy) any {
	v, err := jsjson.DecodeString("{" + body + "}")
	if err != nil {
		return nil
	}
	out, err := applyArgumentKeyPolicyChecked(v, policy)
	if err != nil {
		return nil
	}
	return out
}

type repairKeyPosition struct {
	key        string
	matchStart int
	valueStart int
}

func collectRepairKeyPositions(body string) []repairKeyPosition {
	m := repairFirstKeyRe.FindStringSubmatchIndex(body)
	if m == nil {
		return nil
	}
	positions := []repairKeyPosition{{key: body[m[2]:m[3]], matchStart: 0, valueStart: m[1]}}
	for _, kv := range repairKVPatternRe.FindAllStringSubmatchIndex(body, -1) {
		positions = append(positions, repairKeyPosition{key: body[kv[2]:kv[3]], matchStart: kv[0], valueStart: kv[1]})
	}
	top := getTopLevelPositionMap(body)
	out := positions[:0:0]
	for _, p := range positions {
		if p.matchStart == 0 || top[p.matchStart] {
			out = append(out, p)
		}
	}
	return out
}

func uniqueRepairKeyPositions(positions []repairKeyPosition, keepLast bool) []repairKeyPosition {
	selected := map[string]int{}
	for i, p := range positions {
		if _, ok := selected[p.key]; keepLast || !ok {
			selected[p.key] = i
		}
	}
	var out []repairKeyPosition
	for i, p := range positions {
		if selected[p.key] == i {
			out = append(out, p)
		}
	}
	return out
}

func sameRepairPositions(a, b []repairKeyPosition) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].matchStart != b[i].matchStart {
			return false
		}
	}
	return true
}

func escapeMalformedStringInner(inner string) string {
	var b strings.Builder
	backslashes := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case c == '\\':
			backslashes++
			b.WriteByte(c)
		case c == '"' && backslashes%2 == 0:
			backslashes = 0
			b.WriteString(`\"`)
		default:
			backslashes = 0
			b.WriteByte(c)
		}
	}
	s := b.String()
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	return strings.ReplaceAll(s, "\t", `\t`)
}

func lastQuoteIndex(value string) int {
	cursor := len(value) - 1
	for cursor > 0 && value[cursor] != '"' {
		cursor--
	}
	return cursor
}

// parsePossiblyMalformedJsonString returns jsjson.Undefined when the value
// cannot be read as a string.
func parsePossiblyMalformedJsonString(value string) any {
	if charAt(value, 0) != `"` {
		return jsjson.Undefined
	}
	quoteEnd := lastQuoteIndex(value)
	if quoteEnd <= 0 {
		return jsjson.Undefined
	}
	v, err := jsjson.DecodeString(`"` + escapeMalformedStringInner(value[1:quoteEnd]) + `"`)
	if err != nil {
		return jsjson.Undefined
	}
	return v
}

func repairValueSlice(body string, positions []repairKeyPosition, index int) string {
	end := len(body)
	if index+1 < len(positions) {
		end = positions[index+1].matchStart
	}
	v := body[positions[index].valueStart:end]
	if loc := repairTrailingCommaRe.FindStringIndex(v); loc != nil {
		v = v[:loc[0]] + v[loc[1]:]
	}
	return v
}

func scoreRepairKeyPositions(body string, positions []repairKeyPosition) (int, int) {
	rawOk, repaired := 0, 0
	for i := range positions {
		v := repairValueSlice(body, positions, i)
		if _, err := jsjson.DecodeString(v); err == nil {
			rawOk++
		} else if !jsjson.IsUndefined(parsePossiblyMalformedJsonString(v)) {
			repaired++
		}
	}
	return rawOk, repaired
}

func chooseRepairKeyPositions(body string, positions []repairKeyPosition) []repairKeyPosition {
	first := uniqueRepairKeyPositions(positions, false)
	last := uniqueRepairKeyPositions(positions, true)
	if sameRepairPositions(first, last) {
		return first
	}
	f0, f1 := scoreRepairKeyPositions(body, first)
	l0, l1 := scoreRepairKeyPositions(body, last)
	if l0 > f0 || l0 == f0 && l1 > f1 {
		return last
	}
	return first
}

func parseRepairValue(value string) any {
	if v, err := jsjson.DecodeString(value); err == nil {
		return v
	}
	return parsePossiblyMalformedJsonString(value)
}

func parseRepairArguments(body string, positions []repairKeyPosition, policy *argumentKeyPolicy) any {
	args := jsjson.NewObject()
	for i, p := range positions {
		v := parseRepairValue(repairValueSlice(body, positions, i))
		if jsjson.IsUndefined(v) {
			return nil
		}
		args.Set(p.key, v)
	}
	if args.Len() == 0 {
		return nil
	}
	out, err := applyArgumentKeyPolicyChecked(args, policy)
	if err != nil {
		return nil
	}
	return out
}

type repairedToolCall struct {
	name      string
	arguments any
}

// repairToolCallJson: ok=false is JS null (a throw inside it is caught by
// repairToolCallJsonForTools and becomes null too).
func repairToolCallJson(raw, toolName string, policy *argumentKeyPolicy) (repairedToolCall, bool) {
	if hasPrototypeSensitiveKeyInJsonLikeObject(raw) {
		return repairedToolCall{}, false
	}
	body, ok := findRepairArgumentsBody(raw)
	if !ok || utf16Len(body) > repairMaxArgsBodySize || hasTrailingTopLevelFieldAfterArgumentsObject(body) {
		return repairedToolCall{}, false
	}
	if args := parseArgsBodyWithoutRepair(body, policy); args != nil {
		return repairedToolCall{toolName, args}, true
	}
	keys := collectRepairKeyPositions(body)
	if len(keys) == 0 {
		return repairedToolCall{}, false
	}
	args := parseRepairArguments(body, chooseRepairKeyPositions(body, keys), policy)
	if args == nil {
		return repairedToolCall{}, false
	}
	return repairedToolCall{toolName, args}, true
}

func repairToolCallJsonForTools(raw string, tools []Tool) (repairedToolCall, bool) {
	name, ok := extractStrictTopLevelStringProperty(raw, "name")
	if !ok || name == "" {
		return repairedToolCall{}, false
	}
	return repairToolCallJson(raw, name, extractArgumentKeyPolicy(tools, name))
}
