package hermes

// Port of hermes-call-boundary.ts and hermes-json-object-key-scanner.ts
// (@ai-sdk-tool/parser 5.1.4). Indices are byte offsets into UTF-8 text;
// every character the scanners compare is ASCII, and the JS \s tests go
// through isJSSpaceAt / isJSSpaceBefore so multi-byte spaces count as one.

import (
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// ---- hermes-call-boundary.ts ----

var rjsonNumberTokenRe = jsRegexp(`^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$`, false)

// isRjsonIdentifierByte is /[$a-zA-Z0-9_\-+.*?!|&%^/#\\]/ on one character;
// non-ASCII bytes never match (as their UTF-16 units never do).
func isRjsonIdentifierByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte(`$_-+.*?!|&%^/#\`, c) >= 0
}

func isRjsonIdentifierAt(s string, i int) bool {
	return i >= 0 && i < len(s) && isRjsonIdentifierByte(s[i])
}

func isRjsonPropertyLikeDelimiter(startTag string) bool {
	if !strings.HasSuffix(startTag, ":") {
		return false
	}
	key := startTag[:len(startTag)-1]
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		if !isRjsonIdentifierByte(key[i]) {
			return false
		}
	}
	return true
}

func previousRjsonToken(json string, index, minIndex int) string {
	start := index - 1
	for start >= minIndex && isRjsonIdentifierAt(json, start) {
		start--
	}
	return json[start+1 : index]
}

func previousTokenAllowsComment(json string, index, minIndex int) bool {
	previous := previousRjsonToken(json, index, minIndex)
	if previous == "" {
		return true
	}
	return rjsonNumberTokenRe.MatchString(previous) || previous == "true" || previous == "false" || previous == "null"
}

func startsRjsonComment(json string, index, minIndex int) bool {
	if !(byteAtIs(json, index, '/') && (byteAtIs(json, index+1, '/') || byteAtIs(json, index+1, '*'))) {
		return false
	}
	if index > minIndex && isRjsonIdentifierAt(json, index-1) {
		return previousTokenAllowsComment(json, index, minIndex)
	}
	return true
}

func byteAtIs(s string, i int, c byte) bool { return i >= 0 && i < len(s) && s[i] == c }

func hasNestedStartBoundary(segment string, startIndex int) bool {
	if startIndex <= 0 {
		return true
	}
	if sp, _ := isJSSpaceBefore(segment, startIndex); sp {
		return true
	}
	return segment[startIndex-1] == '}'
}

func isLikelyNestedToolCallStart(segment string, startIndex int, startTag string) bool {
	if isRjsonPropertyLikeDelimiter(startTag) {
		return false
	}
	return byteAtIs(segment, skipJsonWhitespace(segment, startIndex+len(startTag)), '{') && hasNestedStartBoundary(segment, startIndex)
}

type boundary struct {
	kind             string // "end" | "nested"
	endIdx           int
	nestedStartIndex int
}

func findToolCallBoundaryOutsideRjsonSyntax(text string, scanFrom int, startTag, endTag string) (boundary, bool) {
	var quote byte
	esc := false
	inLineComment, inBlockComment := false, false
	lineSaw, blockSaw := false, false
	nestedStartIndex := -1
	startFollowedByBrace := func(index int) bool {
		return strings.HasPrefix(text[index:], startTag) && byteAtIs(text, skipJsonWhitespace(text, index+len(startTag)), '{')
	}
	for index := scanFrom; index < len(text); index++ {
		ch := text[index]
		if esc {
			esc = false
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				esc = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if inLineComment {
			if ch == '\n' || ch == '\r' {
				inLineComment = false
				lineSaw = false
				continue
			}
			if strings.HasPrefix(text[index:], endTag) {
				lineSaw = true
				index += len(endTag) - 1
				continue
			}
			if lineSaw && startFollowedByBrace(index) {
				nestedStartIndex = index
				inLineComment = false
				lineSaw = false
				index += len(startTag) - 1
			}
			continue
		}
		if inBlockComment {
			if ch == '*' && byteAtIs(text, index+1, '/') {
				inBlockComment = false
				blockSaw = false
				index++
				continue
			}
			if strings.HasPrefix(text[index:], endTag) {
				blockSaw = true
				index += len(endTag) - 1
				continue
			}
			if blockSaw && startFollowedByBrace(index) {
				nestedStartIndex = index
				inBlockComment = false
				blockSaw = false
				index += len(startTag) - 1
			}
			continue
		}
		if startsRjsonComment(text, index, scanFrom) {
			if text[index+1] == '/' {
				inLineComment = true
				lineSaw = false
				index++
				continue
			}
			if text[index+1] == '*' {
				inBlockComment = true
				blockSaw = false
				index++
				continue
			}
		}
		if strings.HasPrefix(text[index:], endTag) {
			if nestedStartIndex < 0 {
				return boundary{kind: "end", endIdx: index}, true
			}
			return boundary{kind: "nested", endIdx: index, nestedStartIndex: nestedStartIndex}, true
		}
		if nestedStartIndex < 0 && strings.HasPrefix(text[index:], startTag) && isLikelyNestedToolCallStart(text, index, startTag) {
			nestedStartIndex = index
			index += len(startTag) - 1
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
		}
	}
	return boundary{}, false
}

// ---- hermes-json-object-key-scanner.ts ----

func isUnquotedRjsonKeyStart(char string) bool {
	if len(char) != 1 {
		return false
	}
	c := char[0]
	return c == '_' || c == '$' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isUnquotedRjsonKeyChar(char string) bool {
	if isUnquotedRjsonKeyStart(char) {
		return true
	}
	return len(char) == 1 && ((char[0] >= '0' && char[0] <= '9') || char[0] == '-')
}

type parsedObjectKey struct {
	key string
	end int
}

func parseQuotedObjectKey(text string, keyStart int) (parsedObjectKey, bool) {
	quote := text[keyStart]
	escaped := false
	for index := keyStart + 1; index < len(text); index++ {
		c := text[index]
		if escaped {
			escaped = false
		} else if c == '\\' {
			escaped = true
		} else if c == quote {
			if quote == '"' {
				v, err := jsjson.DecodeString(text[keyStart : index+1])
				s, ok := v.(string)
				if err != nil || !ok {
					return parsedObjectKey{}, false
				}
				return parsedObjectKey{s, index}, true
			}
			return parsedObjectKey{parseSingleQuotedObjectKey(text[keyStart+1 : index]), index}, true
		}
	}
	return parsedObjectKey{}, false
}

func isHexWord(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if !isHexDigit(s[i]) {
			return false
		}
	}
	return true
}

func parseSingleQuotedObjectKey(body string) string {
	var out []byte
	for index := 0; index < len(body); {
		c := body[index]
		if c != '\\' || index == len(body)-1 {
			_, w := utf8.DecodeRuneInString(body[index:])
			out = append(out, body[index:index+w]...)
			index += w
			continue
		}
		escaped := body[index+1]
		if escaped == 'u' {
			end := min(index+6, len(body))
			hex := body[index+2 : end]
			if isHexWord(hex) {
				out = polAppendCodeUnit(out, rune(hexValue(hex)))
				index += 6
				continue
			}
		}
		switch escaped {
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		default:
			_, w := utf8.DecodeRuneInString(body[index+1:])
			out = append(out, body[index+1:index+1+w]...)
			index += 1 + w
			continue
		}
		index += 2
	}
	return polJoinSurrogates(string(out))
}

func hexValue(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*16 + int(polHexVal(s[i]))
	}
	return n
}

func parseUnquotedObjectKey(text string, keyStart int) (parsedObjectKey, bool) {
	if !isUnquotedRjsonKeyStart(charAt(text, keyStart)) {
		return parsedObjectKey{}, false
	}
	index := keyStart + 1
	for index < len(text) && isUnquotedRjsonKeyChar(charAt(text, index)) {
		index++
	}
	return parsedObjectKey{text[keyStart:index], index - 1}, true
}

// previousSignificantChar returns the character before index skipping JS
// whitespace and rjson comments ("" at the start).
func previousSignificantChar(text string, index int) string {
	cursor := index - 1
	for cursor >= 0 {
		for cursor >= 0 {
			// cursor is the last byte of a character; step over a whole
			// JS-space character.
			sp, w := isJSSpaceBefore(text, cursor+1)
			if !sp {
				break
			}
			cursor -= w
		}
		if cursor < 0 {
			return ""
		}
		if text[cursor] == '/' && byteAtIs(text, cursor-1, '*') {
			commentStart := polJsLastIndexOf(text, "/*", max(0, cursor-2))
			if commentStart == -1 {
				return "/"
			}
			cursor = commentStart - 1
			continue
		}
		lineStart := strings.LastIndexByte(text[:cursor+1], '\n') + 1
		lineCommentStart := findLineCommentStartBefore(text, lineStart, cursor)
		if lineCommentStart >= lineStart {
			cursor = lineCommentStart - 1
			continue
		}
		return text[cursor : cursor+1]
	}
	return ""
}

func findLineCommentStartBefore(text string, lineStart, cursor int) int {
	var quote byte
	escaping := false
	lastCommentStart := -1
	index := lineStart
	for index < cursor {
		c := text[index]
		if quote != 0 {
			if escaping {
				escaping = false
			} else if c == '\\' {
				escaping = true
			} else if c == quote {
				quote = 0
			}
			index++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			index++
			continue
		}
		if c == '/' && byteAtIs(text, index+1, '*') {
			blockEnd := polJsIndexOf(text, "*/", index+2)
			if blockEnd == -1 || blockEnd > cursor {
				return lastCommentStart
			}
			index = blockEnd + 2
			continue
		}
		if c == '/' && byteAtIs(text, index+1, '/') && startsRjsonComment(text, index, lineStart) {
			lastCommentStart = index
			index += 2
			continue
		}
		index++
	}
	return lastCommentStart
}

// skipJsonComment returns the index of the comment's last character.
func skipJsonComment(text string, index int) (int, bool) {
	if !byteAtIs(text, index, '/') {
		return 0, false
	}
	if byteAtIs(text, index+1, '/') {
		lf := polJsIndexOf(text, "\n", index+2)
		cr := polJsIndexOf(text, "\r", index+2)
		end := min(lf, cr)
		if lf == -1 {
			end = cr
		} else if cr == -1 {
			end = lf
		}
		if end == -1 {
			return len(text) - 1, true
		}
		return end - 1, true
	}
	if byteAtIs(text, index+1, '*') {
		end := polJsIndexOf(text, "*/", index+2)
		if end == -1 {
			return len(text) - 1, true
		}
		return end + 1, true
	}
	return 0, false
}

type jsonScanState struct {
	depth    int
	escaping bool
	inString bool
}

func consumeJsonStringScanChar(state *jsonScanState, c byte) bool {
	if state.escaping {
		state.escaping = false
		return true
	}
	if state.inString {
		if c == '\\' {
			state.escaping = true
		} else if c == '"' {
			state.inString = false
		}
		return true
	}
	if c == '"' {
		state.inString = true
		return true
	}
	return false
}

func consumeJsonDepthOpen(state *jsonScanState, c byte) bool {
	if c != '{' && c != '[' {
		return false
	}
	state.depth++
	return true
}

func consumeJsonDepthClose(state *jsonScanState, c byte) string {
	if c != '}' && c != ']' {
		return "none"
	}
	if state.depth > 0 {
		state.depth--
		return "nested-close"
	}
	return "top-level-close"
}

func consumeExistingJsonString(state *jsonScanState, c byte) bool {
	if !state.inString {
		return false
	}
	if state.escaping {
		state.escaping = false
	} else if c == '\\' {
		state.escaping = true
	} else if c == '"' {
		state.inString = false
	}
	return true
}

func consumeJsonObjectDepth(state *jsonScanState, c byte) bool {
	if c == '{' {
		state.depth++
		return true
	}
	if c == '}' {
		state.depth = max(0, state.depth-1)
		return true
	}
	return false
}

type strictPropertyCandidate struct {
	key           string
	hasKey        bool
	valueStart    int
	hasValueStart bool
	nextIndex     int
}

func readStrictJsonPropertyCandidate(text string, index int) (strictPropertyCandidate, bool) {
	parsedKey, ok := parseQuotedObjectKey(text, index)
	if !ok {
		return strictPropertyCandidate{}, false
	}
	valueCursor := skipJsonWhitespace(text, parsedKey.end+1)
	if valueCursor >= len(text) || text[valueCursor] != ':' {
		return strictPropertyCandidate{nextIndex: parsedKey.end}, true
	}
	valueCursor = skipJsonWhitespace(text, valueCursor+1)
	return strictPropertyCandidate{key: parsedKey.key, hasKey: true, nextIndex: valueCursor - 1, valueStart: valueCursor, hasValueStart: true}, true
}

// keyCandidate: ok=false is JS null (invalid); present=false is undefined.
type keyCandidate struct {
	key       string
	hasKey    bool
	nextIndex int
	present   bool
}

func readUnquotedObjectKeyCandidate(text string, index int) (keyCandidate, bool) {
	if !isUnquotedRjsonKeyStart(charAt(text, index)) {
		return keyCandidate{}, true
	}
	previous := previousSignificantChar(text, index)
	if previous != "{" && previous != "," {
		return keyCandidate{}, true
	}
	parsedKey, ok := parseUnquotedObjectKey(text, index)
	if !ok {
		return keyCandidate{}, false
	}
	valueCursor := skipJsonWhitespace(text, parsedKey.end+1)
	if byteAtIs(text, valueCursor, ':') {
		return keyCandidate{key: parsedKey.key, hasKey: true, nextIndex: valueCursor, present: true}, true
	}
	return keyCandidate{}, true
}

func readQuotedObjectKeyCandidate(text string, index int) (keyCandidate, bool) {
	parsedKey, ok := parseQuotedObjectKey(text, index)
	if !ok {
		return keyCandidate{}, false
	}
	valueCursor := skipJsonWhitespace(text, parsedKey.end+1)
	if byteAtIs(text, valueCursor, ':') {
		return keyCandidate{key: parsedKey.key, hasKey: true, nextIndex: valueCursor, present: true}, true
	}
	return keyCandidate{nextIndex: parsedKey.end, present: true}, true
}

func collectObjectKeys(text string, objectStart int, includeNested bool) ([]string, bool) {
	if !byteAtIs(text, objectStart, '{') {
		return nil, false
	}
	keys := []string{}
	var quote byte
	escaping := false
	depth := 0
	for index := objectStart; index < len(text); index++ {
		c := text[index]
		if quote != 0 {
			if escaping {
				escaping = false
			} else if c == '\\' {
				escaping = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if end, ok := skipJsonComment(text, index); ok {
			index = end
			continue
		}
		if c == '{' {
			depth++
			continue
		}
		if c == '}' {
			depth--
			if depth == 0 {
				return keys, true
			}
			continue
		}
		if !(depth >= 1 && (includeNested || depth == 1)) {
			if c == '"' || c == '\'' {
				quote = c
			}
			continue
		}
		var cand keyCandidate
		var ok bool
		if c == '"' || c == '\'' {
			cand, ok = readQuotedObjectKeyCandidate(text, index)
		} else {
			cand, ok = readUnquotedObjectKeyCandidate(text, index)
		}
		if !ok {
			return nil, false
		}
		// JS: `if (candidate?.key) keys.push(key)` — an empty key is skipped.
		if cand.hasKey && cand.key != "" {
			keys = append(keys, cand.key)
		}
		if cand.present {
			index = cand.nextIndex
		}
	}
	return nil, false
}

func hasPrototypeSensitiveKeyInJsonLikeObject(text string) bool {
	firstBrace := skipJsonWhitespace(text, 0)
	for {
		end, ok := skipJsonComment(text, firstBrace)
		if !ok {
			break
		}
		firstBrace = skipJsonWhitespace(text, end+1)
	}
	if !byteAtIs(text, firstBrace, '{') {
		firstBrace = polJsIndexOf(text, "{", firstBrace)
	}
	if firstBrace == -1 {
		return false
	}
	keys, _ := collectObjectKeys(text, firstBrace, true)
	for _, k := range keys {
		if isPrototypeSensitiveArgumentKey(k) {
			return true
		}
	}
	return false
}
