package hermes

// Port of hermes-streaming-progress.ts (@ai-sdk-tool/parser 5.1.4): relaxed
// scanners that read the tool name and the arguments slice out of a
// <tool_call> body while it is still streaming. Indices are byte offsets
// into the UTF-8 text; every delimiter compared is ASCII, so they land on
// the same characters as the JS UTF-16 indices do.

import "unicode/utf8"

// skipJsonWhitespace is the streaming-progress skipJsonWhitespace (JS \s).
func skipJsonWhitespace(text string, from int) int {
	i := from
	for i < len(text) && isJSSpaceAt(text, i) {
		_, w := utf8.DecodeRuneInString(text[i:])
		i += w
	}
	return i
}

func findTopLevelPropertyValueStart(text, property string) (int, bool) {
	objectStart := skipJsonWhitespace(text, 0)
	if objectStart >= len(text) || text[objectStart] != '{' {
		return 0, false
	}
	depth := 0
	var quote byte
	escaping := false
	for index := objectStart; index < len(text); index++ {
		c := text[index]
		if quote != 0 {
			if escaping {
				escaping = false
				continue
			}
			if c == '\\' {
				escaping = true
				continue
			}
			if c == quote {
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
			depth = max(0, depth-1)
			continue
		}
		if depth != 1 {
			if c == '"' || c == '\'' {
				quote = c
			}
			continue
		}
		var key parsedObjectKey
		var ok bool
		if c == '"' || c == '\'' {
			key, ok = parseQuotedObjectKey(text, index)
		} else {
			if !isUnquotedRjsonKeyStart(charAt(text, index)) {
				continue
			}
			prev := previousSignificantChar(text, index)
			if prev != "{" && prev != "," {
				continue
			}
			key, ok = parseUnquotedObjectKey(text, index)
		}
		if !ok {
			return 0, false
		}
		valueCursor := skipJsonWhitespace(text, key.end+1)
		if valueCursor >= len(text) || text[valueCursor] != ':' {
			index = key.end
			continue
		}
		valueCursor = skipJsonWhitespace(text, valueCursor+1)
		if key.key == property {
			return valueCursor, valueCursor < len(text)
		}
		index = valueCursor - 1
	}
	return 0, false
}

func findStrictTopLevelJsonPropertyValueStart(text, property string) (int, bool) {
	objectStart := skipJsonWhitespace(text, 0)
	if objectStart >= len(text) || text[objectStart] != '{' {
		return 0, false
	}
	state := &jsonScanState{}
	for index := objectStart; index < len(text); index++ {
		c := text[index]
		if consumeExistingJsonString(state, c) {
			continue
		}
		if consumeJsonObjectDepth(state, c) {
			continue
		}
		if c != '"' {
			continue
		}
		if state.depth != 1 {
			state.inString = true
			continue
		}
		cand, ok := readStrictJsonPropertyCandidate(text, index)
		if !ok {
			return 0, false
		}
		if cand.key == property {
			if cand.hasValueStart && cand.valueStart < len(text) {
				return cand.valueStart, true
			}
			return 0, false
		}
		index = cand.nextIndex
	}
	return 0, false
}

// quotedValueAt is the raw text between the quotes of the string starting at
// valueStart (escapes kept), as the extract*TopLevelStringProperty pair do.
func quotedValueAt(text string, valueStart int) (string, bool) {
	if valueStart >= len(text) || text[valueStart] != '"' {
		return "", false
	}
	escaped := false
	for end := valueStart + 1; end < len(text); end++ {
		c := text[end]
		if escaped {
			escaped = false
		} else if c == '\\' {
			escaped = true
		} else if c == '"' {
			return text[valueStart+1 : end], true
		}
	}
	return "", false
}

func extractTopLevelStringProperty(text, property string) (string, bool) {
	start, ok := findTopLevelPropertyValueStart(text, property)
	if !ok {
		return "", false
	}
	return quotedValueAt(text, start)
}

func extractStrictTopLevelStringProperty(text, property string) (string, bool) {
	start, ok := findStrictTopLevelJsonPropertyValueStart(text, property)
	if !ok {
		return "", false
	}
	return quotedValueAt(text, start)
}

type jsonValueSlice struct {
	text     string
	complete bool
}

func extractJsonValueSlice(text string, valueStart int) (jsonValueSlice, bool) {
	if valueStart >= len(text) {
		return jsonValueSlice{}, false
	}
	first := text[valueStart]
	if first == '{' || first == '[' {
		stack := []byte{first}
		inString, escaped := false, false
		for index := valueStart + 1; index < len(text); index++ {
			c := text[index]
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
			if c == '"' {
				inString = true
				continue
			}
			if c == '{' || c == '[' {
				stack = append(stack, c)
				continue
			}
			if c == '}' || c == ']' {
				open := stack[len(stack)-1]
				if open == '{' && c == '}' || open == '[' && c == ']' {
					stack = stack[:len(stack)-1]
					if len(stack) == 0 {
						return jsonValueSlice{text[valueStart : index+1], true}, true
					}
				}
			}
		}
		return jsonValueSlice{text[valueStart:], false}, true
	}
	if first == '"' {
		escaped := false
		for index := valueStart + 1; index < len(text); index++ {
			c := text[index]
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				return jsonValueSlice{text[valueStart : index+1], true}, true
			}
		}
		return jsonValueSlice{text[valueStart:], false}, true
	}
	index := valueStart
	for index < len(text) {
		c := text[index]
		if c == ',' || c == '}' || isJSSpaceAt(text, index) {
			break
		}
		index++
	}
	return jsonValueSlice{text[valueStart:index], index < len(text)}, true
}

type streamingToolCallProgress struct {
	toolName          string
	hasToolName       bool
	argumentsText     string
	hasArgumentsText  bool
	argumentsComplete bool
}

func extractStreamingToolCallProgress(toolCallJson string) streamingToolCallProgress {
	var p streamingToolCallProgress
	p.toolName, p.hasToolName = extractTopLevelStringProperty(toolCallJson, "name")
	start, ok := findTopLevelPropertyValueStart(toolCallJson, "arguments")
	if !ok {
		return p
	}
	if s, ok := extractJsonValueSlice(toolCallJson, start); ok {
		p.argumentsText, p.hasArgumentsText, p.argumentsComplete = s.text, true, s.complete
	}
	return p
}
