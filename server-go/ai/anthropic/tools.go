package anthropic

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

type prepareToolsInput struct {
	tools                      []provider.Tool
	toolChoice                 *provider.ToolChoice
	disableParallelToolUse     *bool
	validator                  *cacheValidator
	supportsStructuredOutput   bool
	supportsStrictTools        bool
	defaultEagerInputStreaming bool
}

type preparedTools struct {
	tools      any // []any or Undefined
	toolChoice any // *jsjson.Object or Undefined
	warnings   []provider.Warning
	betas      *orderedSet
}

func argOf(args *jsjson.Object, k string) any {
	if args == nil {
		return jsjson.Undefined
	}
	v, ok := args.Get(k)
	if !ok {
		return jsjson.Undefined
	}
	return v
}

// prepareTools mirrors anthropic-prepare-tools.ts.
func prepareTools(in prepareToolsInput) (*preparedTools, error) {
	out := &preparedTools{tools: jsjson.Undefined, toolChoice: jsjson.Undefined, betas: &orderedSet{}}
	if len(in.tools) == 0 {
		return out, nil
	}
	list := []any{}
	for _, t := range in.tools {
		switch t.Type {
		case "function":
			cc := in.validator.get(t.ProviderOptions, "tool definition", true)
			a := t.ProviderOptions.Get("anthropic")
			eager := in.defaultEagerInputStreaming
			deferLoading, allowedCallers := any(jsjson.Undefined), any(jsjson.Undefined)
			if a != nil {
				if v, ok := a.Get("eagerInputStreaming"); ok && v != nil {
					eager = jsTruthy(v)
				}
				if v, ok := a.Get("deferLoading"); ok && v != nil {
					deferLoading = v
				}
				if v, ok := a.Get("allowedCallers"); ok && v != nil {
					allowedCallers = v
				}
			}
			if !in.supportsStrictTools && t.Strict != nil {
				out.warnings = append(out.warnings, provider.Warning{Type: "unsupported", Feature: "strict",
					Details: "Tool '" + t.Name + "' has strict: " + jsString(*t.Strict) + ", but strict mode is not supported by this provider. The strict property will be ignored."})
			}
			desc := any(jsjson.Undefined)
			if t.Description != nil {
				desc = *t.Description
			}
			o := jsjson.Obj("name", t.Name, "description", desc, "input_schema", t.InputSchema, "cache_control", cc)
			if eager {
				o.Set("eager_input_streaming", true)
			}
			if in.supportsStrictTools && t.Strict != nil {
				o.Set("strict", *t.Strict)
			}
			if !jsjson.IsUndefined(deferLoading) {
				o.Set("defer_loading", deferLoading)
			}
			if !jsjson.IsUndefined(allowedCallers) {
				o.Set("allowed_callers", allowedCallers)
			}
			if t.InputExamples != nil {
				ex := make([]any, len(t.InputExamples))
				for i, e := range t.InputExamples {
					ex[i] = e.Input
				}
				o.Set("input_examples", ex)
			}
			list = append(list, o)
			if in.supportsStructuredOutput {
				out.betas.add("structured-outputs-2025-11-13")
			}
			if t.InputExamples != nil || !jsjson.IsUndefined(allowedCallers) {
				out.betas.add("advanced-tool-use-2025-11-20")
			}
		case "provider":
			args := t.Args
			simple := func(beta, name, typ string) {
				if beta != "" {
					out.betas.add(beta)
				}
				list = append(list, jsjson.Obj("name", name, "type", typ))
			}
			computer := func(beta, typ string, zoom bool) {
				out.betas.add(beta)
				o := jsjson.Obj("name", "computer", "type", typ,
					"display_width_px", argOf(args, "displayWidthPx"),
					"display_height_px", argOf(args, "displayHeightPx"),
					"display_number", argOf(args, "displayNumber"))
				if zoom {
					o.Set("enable_zoom", argOf(args, "enableZoom"))
				}
				list = append(list, o)
			}
			webFetch := func(beta, typ string) {
				out.betas.add(beta)
				list = append(list, jsjson.Obj("type", typ, "name", "web_fetch",
					"max_uses", argOf(args, "maxUses"), "allowed_domains", argOf(args, "allowedDomains"),
					"blocked_domains", argOf(args, "blockedDomains"), "citations", argOf(args, "citations"),
					"max_content_tokens", argOf(args, "maxContentTokens")))
			}
			webSearch := func(beta, typ string) {
				if beta != "" {
					out.betas.add(beta)
				}
				list = append(list, jsjson.Obj("type", typ, "name", "web_search",
					"max_uses", argOf(args, "maxUses"), "allowed_domains", argOf(args, "allowedDomains"),
					"blocked_domains", argOf(args, "blockedDomains"), "user_location", argOf(args, "userLocation")))
			}
			switch t.ID {
			case "anthropic.code_execution_20250522":
				out.betas.add("code-execution-2025-05-22")
				list = append(list, jsjson.Obj("type", "code_execution_20250522", "name", "code_execution"))
			case "anthropic.code_execution_20250825":
				out.betas.add("code-execution-2025-08-25")
				list = append(list, jsjson.Obj("type", "code_execution_20250825", "name", "code_execution"))
			case "anthropic.code_execution_20260120":
				list = append(list, jsjson.Obj("type", "code_execution_20260120", "name", "code_execution"))
			case "anthropic.computer_20250124":
				computer("computer-use-2025-01-24", "computer_20250124", false)
			case "anthropic.computer_20251124":
				computer("computer-use-2025-11-24", "computer_20251124", true)
			case "anthropic.computer_20241022":
				computer("computer-use-2024-10-22", "computer_20241022", false)
			case "anthropic.text_editor_20250124":
				simple("computer-use-2025-01-24", "str_replace_editor", "text_editor_20250124")
			case "anthropic.text_editor_20241022":
				simple("computer-use-2024-10-22", "str_replace_editor", "text_editor_20241022")
			case "anthropic.text_editor_20250429":
				simple("computer-use-2025-01-24", "str_replace_based_edit_tool", "text_editor_20250429")
			case "anthropic.text_editor_20250728":
				list = append(list, jsjson.Obj("name", "str_replace_based_edit_tool", "type", "text_editor_20250728",
					"max_characters", argOf(args, "maxCharacters")))
			case "anthropic.bash_20250124":
				simple("computer-use-2025-01-24", "bash", "bash_20250124")
			case "anthropic.bash_20241022":
				simple("computer-use-2024-10-22", "bash", "bash_20241022")
			case "anthropic.memory_20250818":
				simple("context-management-2025-06-27", "memory", "memory_20250818")
			case "anthropic.web_fetch_20250910":
				webFetch("web-fetch-2025-09-10", "web_fetch_20250910")
			case "anthropic.web_fetch_20260209":
				webFetch("code-execution-web-tools-2026-02-09", "web_fetch_20260209")
			case "anthropic.web_search_20250305":
				webSearch("", "web_search_20250305")
			case "anthropic.web_search_20260209":
				webSearch("code-execution-web-tools-2026-02-09", "web_search_20260209")
			case "anthropic.tool_search_regex_20251119":
				list = append(list, jsjson.Obj("type", "tool_search_tool_regex_20251119", "name", "tool_search_tool_regex"))
			case "anthropic.tool_search_bm25_20251119":
				list = append(list, jsjson.Obj("type", "tool_search_tool_bm25_20251119", "name", "tool_search_tool_bm25"))
			case "anthropic.advisor_20260301":
				out.betas.add("advisor-tool-2026-03-01")
				list = append(list, jsjson.Obj("type", "advisor_20260301", "name", "advisor", "model", argOf(args, "model"),
					"max_uses", argOf(args, "maxUses"), "caching", argOf(args, "caching")))
			default:
				out.warnings = append(out.warnings, provider.Warning{Type: "unsupported", Feature: "provider-defined tool " + t.ID})
			}
		default:
			out.warnings = append(out.warnings, provider.Warning{Type: "unsupported", Feature: "tool [object Object]"})
		}
	}
	dpt := any(jsjson.Undefined)
	if in.disableParallelToolUse != nil {
		dpt = *in.disableParallelToolUse
	}
	if in.toolChoice == nil {
		out.tools = list
		if provider.IsTrue(in.disableParallelToolUse) {
			out.toolChoice = jsjson.Obj("type", "auto", "disable_parallel_tool_use", true)
		}
		return out, nil
	}
	switch in.toolChoice.Type {
	case "auto":
		out.tools = list
		out.toolChoice = jsjson.Obj("type", "auto", "disable_parallel_tool_use", dpt)
	case "required":
		out.tools = list
		out.toolChoice = jsjson.Obj("type", "any", "disable_parallel_tool_use", dpt)
	case "none":
	case "tool":
		out.tools = list
		out.toolChoice = jsjson.Obj("type", "tool", "name", in.toolChoice.ToolName, "disable_parallel_tool_use", dpt)
	default:
		return nil, provider.NewUnsupportedFunctionalityError("tool choice type: "+in.toolChoice.Type, "")
	}
	return out, nil
}
