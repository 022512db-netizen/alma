package openai

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Mapping of the hosted (provider-executed) output items of the Responses
// API, shared by DoGenerate and DoStream. No provider tools are declared by
// Alma, so toolNameMapping is the identity and the tool names below are the
// provider names ("web_search", "computer", ...).

// jsStringify is JSON.stringify.
func jsStringify(v any) string { return jsjson.MarshalString(v) }

// escapeJSONDelta is JSON.stringify(delta).slice(1, -1).
func escapeJSONDelta(s string) string {
	q := jsStringify(s)
	return q[1 : len(q)-1]
}

// mapWebSearchOutput maps a web_search_call action to the tool result.
func mapWebSearchOutput(action any) *jsjson.Object {
	a, ok := action.(*jsjson.Object)
	if !ok {
		return jsjson.NewObject()
	}
	switch oStr(a, "type") {
	case "search":
		act := jsjson.Obj("type", "search", "query", jsjson.Undefined)
		if !oNullish(a, "query") {
			act.Set("query", oGet(a, "query"))
		}
		if !oNullish(a, "queries") {
			act.Set("queries", oGet(a, "queries"))
		}
		out := jsjson.Obj("action", act)
		if !oNullish(a, "sources") {
			out.Set("sources", oGet(a, "sources"))
		}
		return out
	case "open_page":
		return jsjson.Obj("action", jsjson.Obj("type", "openPage", "url", oVal(a, "url")))
	case "find_in_page":
		return jsjson.Obj("action", jsjson.Obj("type", "findInPage", "url", oVal(a, "url"), "pattern", oVal(a, "pattern")))
	}
	return nil
}

// mapComputerAction maps one computer_call action to the tool input form.
func mapComputerAction(a *jsjson.Object) any {
	withKeys := func(o *jsjson.Object) *jsjson.Object {
		if !oNullish(a, "keys") {
			o.Set("keys", oGet(a, "keys"))
		}
		return o
	}
	switch oStr(a, "type") {
	case "click":
		return withKeys(jsjson.Obj("type", "click", "button", oVal(a, "button"), "x", oVal(a, "x"), "y", oVal(a, "y")))
	case "double_click":
		return withKeys(jsjson.Obj("type", "double_click", "x", oVal(a, "x"), "y", oVal(a, "y")))
	case "drag":
		return withKeys(jsjson.Obj("type", "drag", "path", oVal(a, "path")))
	case "move":
		return withKeys(jsjson.Obj("type", "move", "x", oVal(a, "x"), "y", oVal(a, "y")))
	case "scroll":
		return withKeys(jsjson.Obj("type", "scroll", "x", oVal(a, "x"), "y", oVal(a, "y"),
			"scrollX", oVal(a, "scroll_x"), "scrollY", oVal(a, "scroll_y")))
	}
	return a // keypress, screenshot, type, wait
}

// computerCallInput is JSON.stringify(mapComputerCallInput(item)).
func computerCallInput(item *jsjson.Object) string {
	var actions []any
	if list, ok := oGet(item, "actions").([]any); ok {
		actions = list
	} else if a := oObj(item, "action"); a != nil {
		actions = []any{a}
	}
	mapped := make([]any, 0, len(actions))
	for _, a := range actions {
		mapped = append(mapped, mapComputerAction(a.(*jsjson.Object)))
	}
	checks := []any{}
	if list, ok := oGet(item, "pending_safety_checks").([]any); ok {
		for _, c := range list {
			co := c.(*jsjson.Object)
			sc := jsjson.Obj("id", oGet(co, "id"))
			if !oNullish(co, "code") {
				sc.Set("code", oGet(co, "code"))
			}
			if !oNullish(co, "message") {
				sc.Set("message", oGet(co, "message"))
			}
			checks = append(checks, sc)
		}
	}
	return jsStringify(jsjson.Obj("actions", mapped, "pendingSafetyChecks", checks, "status", oVal(item, "status")))
}

// fileSearchResult is the file_search tool result.
func fileSearchResult(item *jsjson.Object) *jsjson.Object {
	var results any
	if list, ok := oGet(item, "results").([]any); ok {
		out := make([]any, 0, len(list))
		for _, r := range list {
			ro := r.(*jsjson.Object)
			out = append(out, jsjson.Obj("attributes", oVal(ro, "attributes"), "fileId", oVal(ro, "file_id"),
				"filename", oVal(ro, "filename"), "score", oVal(ro, "score"), "text", oVal(ro, "text")))
		}
		results = out
	}
	return jsjson.Obj("queries", oVal(item, "queries"), "results", results)
}

// shellOutputResult is the shell tool result of a shell_call_output item.
func shellOutputResult(item *jsjson.Object) *jsjson.Object {
	list, _ := oGet(item, "output").([]any)
	out := make([]any, 0, len(list))
	for _, e := range list {
		eo := e.(*jsjson.Object)
		outcome := oObj(eo, "outcome")
		var oc *jsjson.Object
		if oStr(outcome, "type") == "exit" {
			oc = jsjson.Obj("type", "exit", "exitCode", oVal(outcome, "exit_code"))
		} else {
			oc = jsjson.Obj("type", "timeout")
		}
		out = append(out, jsjson.Obj("stdout", oVal(eo, "stdout"), "stderr", oVal(eo, "stderr"), "outcome", oc))
	}
	return jsjson.Obj("output", out)
}

// mcpCallResult is the tool result of an mcp_call item.
func mcpCallResult(item *jsjson.Object) *jsjson.Object {
	r := jsjson.Obj("type", "call", "serverLabel", oVal(item, "server_label"), "name", oVal(item, "name"),
		"arguments", oVal(item, "arguments"))
	if !oNullish(item, "output") {
		r.Set("output", oGet(item, "output"))
	}
	if !oNullish(item, "error") {
		r.Set("error", oGet(item, "error"))
	}
	return r
}

// toolSearchInput is JSON.stringify({arguments, call_id}).
func toolSearchInput(arguments, callID any) string {
	return jsStringify(jsjson.Obj("arguments", arguments, "call_id", callID))
}

// applyPatchInput is JSON.stringify({callId, operation}).
func applyPatchInput(callID, operation any) string {
	return jsStringify(jsjson.Obj("callId", callID, "operation", operation))
}

// approvalMappingFromPrompt is extractApprovalRequestIdToToolCallIdMapping.
func approvalMappingFromPrompt(prompt provider.Prompt) map[string]string {
	mapping := map[string]string{}
	for _, msg := range prompt {
		if msg.Role != "assistant" {
			continue
		}
		for _, part := range msg.Content {
			if part.Type != provider.PartToolCall {
				continue
			}
			if id := approvalKey(oGet(part.ProviderOptions.Get("openai"), "approvalRequestId")); id != "" {
				mapping[id] = part.ToolCallID
			}
		}
	}
	return mapping
}

// approvalKey renders a JS property key ("" for null/undefined).
func approvalKey(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return jsjson.FormatNumber(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return ""
}

func boolPtr(b bool) *bool { return &b }

// hostedCall is a provider-executed tool-call part.
func hostedCall(id, toolName, input string) provider.StreamPart {
	return provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: id, ToolName: toolName, Input: input, ProviderExecuted: boolPtr(true)}
}

func toolResult(id, toolName string, result any, md provider.ProviderMetadata) provider.StreamPart {
	return provider.StreamPart{Type: provider.StreamToolResult, ToolCallID: id, ToolName: toolName, Result: result, ProviderMetadata: md}
}

func itemMD(name string, item *jsjson.Object) provider.ProviderMetadata {
	return provider.ProviderMetadata{name: jsjson.Obj("itemId", oGet(item, "id"))}
}
