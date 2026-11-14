package google

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Provider tool ids (google.tools.* in TS). The Go side has no tool factories:
// callers pass provider.Tool{Type: "provider", ID: ToolGoogleSearch, Args: …}.
const (
	ToolGoogleSearch        = "google.google_search"
	ToolEnterpriseWebSearch = "google.enterprise_web_search"
	ToolURLContext          = "google.url_context"
	ToolCodeExecution       = "google.code_execution"
	ToolFileSearch          = "google.file_search"
	ToolVertexRAGStore      = "google.vertex_rag_store"
	ToolGoogleMaps          = "google.google_maps"
)

func spreadArgs(a *jsjson.Object) *jsjson.Object {
	if a == nil {
		return jsjson.NewObject()
	}
	return a.Clone()
}

// prepareTools mirrors google-prepare-tools.ts. tools/toolConfig are
// jsjson.Undefined when absent.
func prepareTools(tools []provider.Tool, toolChoice *provider.ToolChoice, modelID string, isVertexProvider bool) (any, any, []provider.Warning, error) {
	var warnings []provider.Warning
	isLatest := modelID == "gemini-flash-latest" || modelID == "gemini-flash-lite-latest" || modelID == "gemini-pro-latest"
	isGemini2orNewer := strings.Contains(modelID, "gemini-2") || strings.Contains(modelID, "gemini-3") || strings.Contains(modelID, "nano-banana") || isLatest
	isGemini3orNewer := strings.Contains(modelID, "gemini-3")
	supportsFileSearch := strings.Contains(modelID, "gemini-2.5") || strings.Contains(modelID, "gemini-3")
	if len(tools) == 0 {
		return jsjson.Undefined, jsjson.Undefined, warnings, nil
	}
	hasFunctionTools, hasProviderTools := false, false
	for _, t := range tools {
		switch t.Type {
		case "function":
			hasFunctionTools = true
		case "provider":
			hasProviderTools = true
		}
	}
	if hasFunctionTools && hasProviderTools && !isGemini3orNewer {
		warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "combination of function and provider-defined tools"})
	}
	functionDeclaration := func(t provider.Tool) *jsjson.Object {
		desc := ""
		if t.Description != nil {
			desc = *t.Description
		}
		return jsjson.Obj("name", t.Name, "description", desc, "parameters", convertJSONSchemaToOpenAPISchema(t.InputSchema, true))
	}
	if hasProviderTools {
		var googleTools []any
		unsupported := func(t provider.Tool, details string) {
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "provider-defined tool " + t.ID, Details: details})
		}
		for _, t := range tools {
			if t.Type != "provider" {
				continue
			}
			switch t.ID {
			case ToolGoogleSearch:
				if isGemini2orNewer {
					googleTools = append(googleTools, jsjson.Obj("googleSearch", spreadArgs(t.Args)))
				} else {
					unsupported(t, "Google Search requires Gemini 2.0 or newer.")
				}
			case ToolEnterpriseWebSearch:
				if isGemini2orNewer {
					googleTools = append(googleTools, jsjson.Obj("enterpriseWebSearch", jsjson.NewObject()))
				} else {
					unsupported(t, "Enterprise Web Search requires Gemini 2.0 or newer.")
				}
			case ToolURLContext:
				if isGemini2orNewer {
					googleTools = append(googleTools, jsjson.Obj("urlContext", jsjson.NewObject()))
				} else {
					unsupported(t, "The URL context tool is not supported with other Gemini models than Gemini 2.")
				}
			case ToolCodeExecution:
				if isGemini2orNewer {
					googleTools = append(googleTools, jsjson.Obj("codeExecution", jsjson.NewObject()))
				} else {
					unsupported(t, "The code execution tool is not supported with other Gemini models than Gemini 2.")
				}
			case ToolFileSearch:
				if supportsFileSearch {
					googleTools = append(googleTools, jsjson.Obj("fileSearch", spreadArgs(t.Args)))
				} else {
					unsupported(t, "The file search tool is only supported with Gemini 2.5 models and Gemini 3 models.")
				}
			case ToolVertexRAGStore:
				if isGemini2orNewer {
					var corpus, topK any = jsjson.Undefined, jsjson.Undefined
					if t.Args != nil {
						if v, ok := t.Args.Get("ragCorpus"); ok {
							corpus = v
						}
						if v, ok := t.Args.Get("topK"); ok {
							topK = v
						}
					}
					googleTools = append(googleTools, jsjson.Obj("retrieval", jsjson.Obj("vertex_rag_store", jsjson.Obj(
						"rag_resources", jsjson.Obj("rag_corpus", corpus),
						"similarity_top_k", topK,
					))))
				} else {
					unsupported(t, "The RAG store tool is not supported with other Gemini models than Gemini 2.")
				}
			case ToolGoogleMaps:
				if isGemini2orNewer {
					googleTools = append(googleTools, jsjson.Obj("googleMaps", jsjson.NewObject()))
				} else {
					unsupported(t, "The Google Maps grounding tool is not supported with Gemini models other than Gemini 2 or newer.")
				}
			default:
				unsupported(t, "")
			}
		}
		if hasFunctionTools && isGemini3orNewer && len(googleTools) > 0 {
			decls := []any{}
			for _, t := range tools {
				if t.Type == "function" {
					decls = append(decls, functionDeclaration(t))
				}
			}
			cfg := jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", "VALIDATED"))
			if !isVertexProvider {
				cfg.Set("includeServerSideToolInvocations", true)
			}
			if toolChoice != nil {
				switch toolChoice.Type {
				case "none":
					cfg.Set("functionCallingConfig", jsjson.Obj("mode", "NONE"))
				case "required":
					cfg.Set("functionCallingConfig", jsjson.Obj("mode", "ANY"))
				case "tool":
					cfg.Set("functionCallingConfig", jsjson.Obj("mode", "ANY", "allowedFunctionNames", []any{toolChoice.ToolName}))
				}
			}
			return append(googleTools, jsjson.Obj("functionDeclarations", decls)), cfg, warnings, nil
		}
		if len(googleTools) > 0 {
			return googleTools, jsjson.Undefined, warnings, nil
		}
		return jsjson.Undefined, jsjson.Undefined, warnings, nil
	}

	decls := []any{}
	hasStrict := false
	for _, t := range tools {
		if t.Type == "function" {
			decls = append(decls, functionDeclaration(t))
			if provider.IsTrue(t.Strict) {
				hasStrict = true
			}
		} else {
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "function tool " + t.Name})
		}
	}
	toolsOut := []any{jsjson.Obj("functionDeclarations", decls)}
	pick := func(strict, normal string) string {
		if hasStrict {
			return strict
		}
		return normal
	}
	if toolChoice == nil {
		if hasStrict {
			return toolsOut, jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", "VALIDATED")), warnings, nil
		}
		return toolsOut, jsjson.Undefined, warnings, nil
	}
	switch toolChoice.Type {
	case "auto":
		return toolsOut, jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", pick("VALIDATED", "AUTO"))), warnings, nil
	case "none":
		return toolsOut, jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", "NONE")), warnings, nil
	case "required":
		return toolsOut, jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", pick("VALIDATED", "ANY"))), warnings, nil
	case "tool":
		return toolsOut, jsjson.Obj("functionCallingConfig", jsjson.Obj("mode", pick("VALIDATED", "ANY"), "allowedFunctionNames", []any{toolChoice.ToolName})), warnings, nil
	}
	return nil, nil, nil, provider.NewUnsupportedFunctionalityError("tool choice type: "+toolChoice.Type, "")
}
