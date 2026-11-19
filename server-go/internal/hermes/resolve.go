package hermes

// Port of the hermes-call-parsing.ts resolution functions and the
// recovery helpers of hermes-stream-lifecycle.ts (@ai-sdk-tool/parser 5.1.4).

import (
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

type resolvedToolCall struct {
	toolName string
	input    string
}

// parseToolCallRecord is the shared head of resolveToolCall,
// emitStreamingToolInputProgress and emitIncompleteToolCall: the relaxed
// parse of a <tool_call> body that must be an object with an own string name.
func parseToolCallRecord(toolCallJson string) (name string, args any, err error) {
	parsed, err := rjsonParse(normalizeInvalidJsonEscapes(normalizeJsonStringCtrl(toolCallJson)))
	if err != nil {
		return "", nil, err
	}
	if !isParsedToolCallRecord(parsed) {
		return "", nil, errors.New("Tool call object is missing own name or arguments")
	}
	o := parsed.(*jsjson.Object)
	name, _ = objGet(o, "name").(string)
	args = jsjson.Undefined
	if o.Has("arguments") {
		args = objGet(o, "arguments")
	}
	return name, args, nil
}

// resolveToolCall: the error is an argumentKeyPolicyError when the schema key
// policy rejected the call (callers then skip salvage).
func resolveToolCall(toolCallJson string, tools []Tool) (resolvedToolCall, error) {
	r, err := func() (resolvedToolCall, error) {
		name, args, err := parseToolCallRecord(toolCallJson)
		if err != nil {
			return resolvedToolCall{}, err
		}
		if hasPrototypeSensitiveKeyInJsonLikeObject(toolCallJson) {
			return resolvedToolCall{}, errors.New("Tool call arguments contain prototype-sensitive keys")
		}
		policyArgs, ok, err := applyToolArgumentKeyPolicy(name, args, tools)
		if err != nil {
			return resolvedToolCall{}, err
		}
		if !ok {
			return resolvedToolCall{}, newArgumentKeyPolicyError("Tool call arguments were rejected by schema key policy")
		}
		input, err := stringifyResolvedToolInput(name, policyArgs, tools)
		if err != nil {
			return resolvedToolCall{}, err
		}
		return resolvedToolCall{name, input}, nil
	}()
	if err == nil {
		return r, nil
	}
	if isArgumentKeyPolicyError(err) {
		return resolvedToolCall{}, err
	}
	if repaired, ok := repairToolCallJsonForTools(toolCallJson, tools); ok {
		input, rerr := stringifyResolvedToolInput(repaired.name, repaired.arguments, tools)
		if rerr != nil {
			return resolvedToolCall{}, rerr
		}
		return resolvedToolCall{repaired.name, input}, nil
	}
	return resolvedToolCall{}, err
}

var markupOnlyTextRe = jsRegexp(`^\s*(?:<[^<>\n]*>\s*)*$`, false)

// recoverKnownToolCallsFromText returns nil for JS null.
func recoverKnownToolCallsFromText(text string, tools []Tool) []resolvedToolCall {
	if hasPrototypeSensitiveKeyInJsonLikeObject(text) {
		return nil
	}
	parts := recoverToolCallFromJsonCandidates(text, tools)
	if parts == nil {
		return nil
	}
	var calls []resolvedToolCall
	for _, part := range parts {
		if part.Type == "text" {
			if !markupOnlyTextRe.MatchString(part.Text) {
				return nil
			}
			continue
		}
		if part.Type != "tool-call" {
			return nil
		}
		parsed, err := jsjson.DecodeString(part.Input)
		if err != nil {
			return nil
		}
		policyArgs, ok, err := applyToolArgumentKeyPolicy(part.ToolName, parsed, tools)
		if err != nil || !ok {
			return nil
		}
		input, err := stringifyParsedToolInput(policyArgs)
		if err != nil {
			return nil
		}
		calls = append(calls, resolvedToolCall{part.ToolName, input})
	}
	return calls
}

func isStrictToolCallArray(value any) bool {
	arr, ok := value.([]any)
	if !ok || len(arr) < 2 || toolCallInputHasPrototypeSensitiveKey(value) {
		return false
	}
	for _, item := range arr {
		rec, ok := item.(*jsjson.Object)
		if !ok {
			return false
		}
		name, isStr := objGet(rec, "name").(string)
		if !rec.Has("name") || !isStr || len(jsTrim(name)) == 0 || !rec.Has("arguments") {
			return false
		}
		if _, ok := objGet(rec, "arguments").(*jsjson.Object); !ok {
			return false
		}
	}
	return true
}

func recoverCompleteKnownCallBeforeNestedStart(text string, tools []Tool) (resolvedToolCall, bool) {
	candidate := jsTrim(text)
	parsed, err := jsjson.DecodeString(candidate)
	if err != nil {
		return resolvedToolCall{}, false
	}
	rec, ok := parsed.(*jsjson.Object)
	if !ok || !rec.Has("name") || !rec.Has("arguments") {
		return resolvedToolCall{}, false
	}
	name, ok := objGet(rec, "name").(string)
	if !ok {
		return resolvedToolCall{}, false
	}
	if _, ok := objGet(rec, "arguments").(*jsjson.Object); !ok {
		return resolvedToolCall{}, false
	}
	if _, known := findTool(tools, name); !known {
		return resolvedToolCall{}, false
	}
	r, err := resolveToolCall(candidate, tools)
	return r, err == nil
}

func stripPartialEndFromPossibleCallArray(text, toolCallEnd string) (string, bool) {
	trimmed := jsTrimEnd(text)
	maxLen := min(utf16Len(toolCallEnd)-1, utf16Len(trimmed))
	// toolCallEnd is ASCII ("</tool_call>"), so its UTF-16 prefixes are its
	// byte prefixes.
	for n := maxLen; n >= 2; n-- {
		if n > len(toolCallEnd) {
			continue
		}
		partial := toolCallEnd[:n]
		if !strings.HasSuffix(trimmed, partial) {
			continue
		}
		return jsTrimEnd(trimmed[:len(trimmed)-n]), true
	}
	return "", false
}

type callArrayRecovery struct {
	matchedArrayShape bool
	recoveredCalls    []resolvedToolCall
}

func recoverCompleteCallArrayBeforePartialEnd(text, toolCallEnd string, tools []Tool) callArrayRecovery {
	candidate, ok := stripPartialEndFromPossibleCallArray(text, toolCallEnd)
	if !ok || !strings.HasPrefix(jsTrimStart(candidate), "[") {
		return callArrayRecovery{}
	}
	parsed, err := jsjson.DecodeString(candidate)
	if err != nil || !isStrictToolCallArray(parsed) {
		return callArrayRecovery{matchedArrayShape: true}
	}
	return callArrayRecovery{true, recoverKnownToolCallsFromText(candidate, tools)}
}
