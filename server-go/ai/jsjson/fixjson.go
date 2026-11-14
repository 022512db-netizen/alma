package jsjson

import "strings"

// FixJSON closes an incomplete JSON text (port of ai/util/fix-json.ts).
func FixJSON(input string) string {
	const (
		ROOT = iota
		FINISH
		INSIDE_STRING
		INSIDE_STRING_ESCAPE
		INSIDE_STRING_UNICODE_ESCAPE
		INSIDE_LITERAL
		INSIDE_NUMBER
		INSIDE_OBJECT_START
		INSIDE_OBJECT_KEY
		INSIDE_OBJECT_AFTER_KEY
		INSIDE_OBJECT_BEFORE_VALUE
		INSIDE_OBJECT_AFTER_VALUE
		INSIDE_OBJECT_AFTER_COMMA
		INSIDE_ARRAY_START
		INSIDE_ARRAY_AFTER_VALUE
		INSIDE_ARRAY_AFTER_COMMA
	)
	stack := []int{ROOT}
	lastValidIndex := -1
	literalStart := -1
	unicodeEscapeDigits := 0
	pop := func() {
		stack = stack[:len(stack)-1]
	}
	push := func(s int) { stack = append(stack, s) }
	top := func() int {
		if len(stack) == 0 {
			return -1
		}
		return stack[len(stack)-1]
	}
	isHex := func(c byte) bool {
		return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') || (c >= 'a' && c <= 'f')
	}
	processValueStart := func(c byte, i int, swap int) {
		switch c {
		case '"':
			lastValidIndex = i
			pop()
			push(swap)
			push(INSIDE_STRING)
		case 'f', 't', 'n':
			lastValidIndex = i
			literalStart = i
			pop()
			push(swap)
			push(INSIDE_LITERAL)
		case '-':
			pop()
			push(swap)
			push(INSIDE_NUMBER)
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			lastValidIndex = i
			pop()
			push(swap)
			push(INSIDE_NUMBER)
		case '{':
			lastValidIndex = i
			pop()
			push(swap)
			push(INSIDE_OBJECT_START)
		case '[':
			lastValidIndex = i
			pop()
			push(swap)
			push(INSIDE_ARRAY_START)
		}
	}
	processAfterObjectValue := func(c byte, i int) {
		switch c {
		case ',':
			pop()
			push(INSIDE_OBJECT_AFTER_COMMA)
		case '}':
			lastValidIndex = i
			pop()
		}
	}
	processAfterArrayValue := func(c byte, i int) {
		switch c {
		case ',':
			pop()
			push(INSIDE_ARRAY_AFTER_COMMA)
		case ']':
			lastValidIndex = i
			pop()
		}
	}
	for i := 0; i < len(input); i++ {
		c := input[i]
		switch top() {
		case ROOT:
			processValueStart(c, i, FINISH)
		case INSIDE_OBJECT_START:
			switch c {
			case '"':
				pop()
				push(INSIDE_OBJECT_KEY)
			case '}':
				lastValidIndex = i
				pop()
			}
		case INSIDE_OBJECT_AFTER_COMMA:
			if c == '"' {
				pop()
				push(INSIDE_OBJECT_KEY)
			}
		case INSIDE_OBJECT_KEY:
			if c == '"' {
				pop()
				push(INSIDE_OBJECT_AFTER_KEY)
			}
		case INSIDE_OBJECT_AFTER_KEY:
			if c == ':' {
				pop()
				push(INSIDE_OBJECT_BEFORE_VALUE)
			}
		case INSIDE_OBJECT_BEFORE_VALUE:
			processValueStart(c, i, INSIDE_OBJECT_AFTER_VALUE)
		case INSIDE_OBJECT_AFTER_VALUE:
			processAfterObjectValue(c, i)
		case INSIDE_STRING:
			switch c {
			case '"':
				pop()
				lastValidIndex = i
			case '\\':
				push(INSIDE_STRING_ESCAPE)
			default:
				lastValidIndex = i
			}
		case INSIDE_ARRAY_START:
			if c == ']' {
				lastValidIndex = i
				pop()
			} else {
				lastValidIndex = i
				processValueStart(c, i, INSIDE_ARRAY_AFTER_VALUE)
			}
		case INSIDE_ARRAY_AFTER_VALUE:
			switch c {
			case ',':
				pop()
				push(INSIDE_ARRAY_AFTER_COMMA)
			case ']':
				lastValidIndex = i
				pop()
			default:
				lastValidIndex = i
			}
		case INSIDE_ARRAY_AFTER_COMMA:
			processValueStart(c, i, INSIDE_ARRAY_AFTER_VALUE)
		case INSIDE_STRING_ESCAPE:
			pop()
			if c == 'u' {
				unicodeEscapeDigits = 0
				push(INSIDE_STRING_UNICODE_ESCAPE)
			} else {
				lastValidIndex = i
			}
		case INSIDE_STRING_UNICODE_ESCAPE:
			if isHex(c) {
				unicodeEscapeDigits++
				if unicodeEscapeDigits == 4 {
					pop()
					lastValidIndex = i
				}
			}
		case INSIDE_NUMBER:
			switch c {
			case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
				lastValidIndex = i
			case 'e', 'E', '-', '.':
			case ',':
				pop()
				if top() == INSIDE_ARRAY_AFTER_VALUE {
					processAfterArrayValue(c, i)
				}
				if top() == INSIDE_OBJECT_AFTER_VALUE {
					processAfterObjectValue(c, i)
				}
			case '}':
				pop()
				if top() == INSIDE_OBJECT_AFTER_VALUE {
					processAfterObjectValue(c, i)
				}
			case ']':
				pop()
				if top() == INSIDE_ARRAY_AFTER_VALUE {
					processAfterArrayValue(c, i)
				}
			default:
				pop()
			}
		case INSIDE_LITERAL:
			partial := input[literalStart : i+1]
			if !strings.HasPrefix("false", partial) && !strings.HasPrefix("true", partial) && !strings.HasPrefix("null", partial) {
				pop()
				if top() == INSIDE_OBJECT_AFTER_VALUE {
					processAfterObjectValue(c, i)
				} else if top() == INSIDE_ARRAY_AFTER_VALUE {
					processAfterArrayValue(c, i)
				}
			} else {
				lastValidIndex = i
			}
		}
	}
	var sb strings.Builder
	sb.WriteString(input[:lastValidIndex+1])
	for i := len(stack) - 1; i >= 0; i-- {
		switch stack[i] {
		case INSIDE_STRING:
			sb.WriteByte('"')
		case INSIDE_OBJECT_KEY, INSIDE_OBJECT_AFTER_KEY, INSIDE_OBJECT_AFTER_COMMA, INSIDE_OBJECT_START, INSIDE_OBJECT_BEFORE_VALUE, INSIDE_OBJECT_AFTER_VALUE:
			sb.WriteByte('}')
		case INSIDE_ARRAY_START, INSIDE_ARRAY_AFTER_COMMA, INSIDE_ARRAY_AFTER_VALUE:
			sb.WriteByte(']')
		case INSIDE_LITERAL:
			partial := input[literalStart:]
			if strings.HasPrefix("true", partial) {
				sb.WriteString("true"[len(partial):])
			} else if strings.HasPrefix("false", partial) {
				sb.WriteString("false"[len(partial):])
			} else if strings.HasPrefix("null", partial) {
				sb.WriteString("null"[len(partial):])
			}
		}
	}
	return sb.String()
}

// PartialState is the result state of ParsePartial.
type PartialState string

const (
	PartialUndefinedInput   PartialState = "undefined-input"
	PartialSuccessfulParse  PartialState = "successful-parse"
	PartialRepairedParse    PartialState = "repaired-parse"
	PartialFailedParse      PartialState = "failed-parse"
)

// ParsePartial is ai's parsePartialJson for a defined input.
func ParsePartial(text string) (any, PartialState) {
	if v, err := DecodeString(text); err == nil {
		return v, PartialSuccessfulParse
	}
	if v, err := DecodeString(FixJSON(text)); err == nil {
		return v, PartialRepairedParse
	}
	return Undefined, PartialFailedParse
}
