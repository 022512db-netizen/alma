package openai

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// hostedToolChoiceNames are the tool names that map to {type: name} in
// tool_choice (prepareResponsesTools).
var hostedToolChoiceNames = map[string]bool{
	"code_interpreter": true, "file_search": true, "image_generation": true,
	"web_search_preview": true, "web_search": true, "mcp": true,
	"apply_patch": true, "computer": true,
}

// prepareResponsesTools mirrors openai-responses-prepare-tools.ts for
// function tools. Provider-defined tools (openai.web_search, ...) are not
// ported and fail the call. allowedTools is providerOptions.allowedTools.
func prepareResponsesTools(tools []provider.Tool, choice *provider.ToolChoice, allowedTools *jsjson.Object) (outTools, outChoice any, warnings []provider.Warning, err error) {
	outTools, outChoice = jsjson.Undefined, jsjson.Undefined
	if len(tools) == 0 {
		return
	}
	list := []any{}
	namespaces := map[string]*jsjson.Object{}
	for _, t := range tools {
		switch t.Type {
		case "function":
			opts := t.ProviderOptions.Get("openai")
			fn := jsjson.Obj("type", "function", "name", t.Name)
			if t.Description != nil {
				fn.Set("description", *t.Description)
			}
			if t.InputSchema != nil {
				fn.Set("parameters", t.InputSchema)
			}
			if t.Strict != nil {
				fn.Set("strict", *t.Strict)
			}
			if dl := oGet(opts, "deferLoading"); dl != nil {
				fn.Set("defer_loading", dl)
			}
			ns, _ := oGet(opts, "namespace").(*jsjson.Object)
			if ns == nil {
				list = append(list, fn)
				break
			}
			name := oStr(ns, "name")
			desc := oVal(ns, "description")
			nt := namespaces[name]
			if nt == nil {
				nt = jsjson.NewObject()
				nt.Set("type", "namespace")
				nt.Set("name", oVal(ns, "name"))
				nt.Set("description", desc)
				nt.Set("tools", []any{})
				namespaces[name] = nt
				list = append(list, nt)
			} else if d, _ := nt.Get("description"); jsjson.MarshalString(d) != jsjson.MarshalString(desc) {
				return nil, nil, nil, provider.NewUnsupportedFunctionalityError(`conflicting descriptions for OpenAI tool namespace "`+name+`"`, "")
			}
			sub, _ := nt.Get("tools")
			nt.Set("tools", append(sub.([]any), fn))
		case "provider":
			return nil, nil, nil, provider.NewUnsupportedFunctionalityError("provider tool "+t.ID+" (not ported to Go)", "")
		default:
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "function tool [object Object]"})
		}
	}
	outTools = list
	if allowedTools != nil {
		mode := oGet(allowedTools, "mode")
		if mode == nil {
			mode = "auto"
		}
		names, _ := oGet(allowedTools, "toolNames").([]any)
		at := make([]any, 0, len(names))
		for _, n := range names {
			at = append(at, jsjson.Obj("type", "function", "name", n))
		}
		outChoice = jsjson.Obj("type", "allowed_tools", "mode", mode, "tools", at)
		return
	}
	if choice == nil {
		return
	}
	switch choice.Type {
	case "auto", "none", "required":
		outChoice = choice.Type
	case "tool":
		if hostedToolChoiceNames[choice.ToolName] {
			outChoice = jsjson.Obj("type", choice.ToolName)
		} else {
			outChoice = jsjson.Obj("type", "function", "name", choice.ToolName)
		}
	default:
		return nil, nil, nil, provider.NewUnsupportedFunctionalityError("tool choice type: "+choice.Type, "")
	}
	return
}
