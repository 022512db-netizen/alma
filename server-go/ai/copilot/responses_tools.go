package copilot

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// argU is `args.key` (Undefined when absent).
func argU(args *jsjson.Object, key string) any { return optGet(args, key) }

// prepareResponsesTools is responses/openai-responses-prepare-tools.ts.
func prepareResponsesTools(tools []provider.Tool, choice *provider.ToolChoice, strict bool) (any, any, []provider.Warning, error) {
	warnings := []provider.Warning{}
	if len(tools) == 0 {
		return jsjson.Undefined, jsjson.Undefined, warnings, nil
	}
	out := []any{}
	for _, t := range tools {
		switch t.Type {
		case "function":
			var params any = jsjson.Undefined
			if t.InputSchema != nil {
				params = t.InputSchema
			}
			out = append(out, providerutils.ObjU("type", "function", "name", t.Name,
				"description", providerutils.OrUndef(t.Description), "parameters", params, "strict", strict))
		case "provider":
			a := t.Args
			switch t.ID {
			case "openai.file_search":
				if rarr(argU(a, "vectorStoreIds")) == nil {
					return nil, nil, nil, &provider.TypeValidationError{Value: a}
				}
				var ranking any = jsjson.Undefined
				if r := argU(a, "ranking"); truthy(r) {
					ranking = providerutils.ObjU("ranker", undef(rget(r, "ranker")), "score_threshold", undef(rget(r, "scoreThreshold")))
				}
				out = append(out, providerutils.ObjU("type", "file_search", "vector_store_ids", argU(a, "vectorStoreIds"),
					"max_num_results", argU(a, "maxNumResults"), "ranking_options", ranking, "filters", argU(a, "filters")))
			case "openai.local_shell":
				out = append(out, jsjson.Obj("type", "local_shell"))
			case "openai.web_search_preview":
				out = append(out, providerutils.ObjU("type", "web_search_preview",
					"search_context_size", argU(a, "searchContextSize"), "user_location", argU(a, "userLocation")))
			case "openai.web_search":
				var filters any = jsjson.Undefined
				if f := argU(a, "filters"); !rnull(f) {
					filters = providerutils.ObjU("allowed_domains", undef(rget(f, "allowedDomains")))
				}
				out = append(out, providerutils.ObjU("type", "web_search", "filters", filters,
					"search_context_size", argU(a, "searchContextSize"), "user_location", argU(a, "userLocation")))
			case "openai.code_interpreter":
				var container any
				switch c := argU(a, "container").(type) {
				case string:
					container = c
				default:
					if rnull(c) {
						container = providerutils.ObjU("type", "auto", "file_ids", jsjson.Undefined)
					} else {
						container = providerutils.ObjU("type", "auto", "file_ids", undef(rget(c, "fileIds")))
					}
				}
				out = append(out, jsjson.Obj("type", "code_interpreter", "container", container))
			case "openai.image_generation":
				var mask any = jsjson.Undefined
				if mk := argU(a, "inputImageMask"); truthy(mk) {
					mask = providerutils.ObjU("file_id", undef(rget(mk, "fileId")), "image_url", undef(rget(mk, "imageUrl")))
				}
				out = append(out, providerutils.ObjU("type", "image_generation",
					"background", argU(a, "background"), "input_fidelity", argU(a, "inputFidelity"),
					"input_image_mask", mask, "model", argU(a, "model"), "moderation", argU(a, "moderation"),
					"partial_images", argU(a, "partialImages"), "quality", argU(a, "quality"),
					"output_compression", argU(a, "outputCompression"), "output_format", argU(a, "outputFormat"),
					"size", argU(a, "size")))
			}
		default:
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "tool type"})
		}
	}
	if choice == nil {
		return out, jsjson.Undefined, warnings, nil
	}
	switch choice.Type {
	case "auto", "none", "required":
		return out, choice.Type, warnings, nil
	case "tool":
		switch choice.ToolName {
		case "code_interpreter", "file_search", "image_generation", "web_search_preview", "web_search":
			return out, jsjson.Obj("type", choice.ToolName), warnings, nil
		}
		return out, jsjson.Obj("type", "function", "name", choice.ToolName), warnings, nil
	}
	return nil, nil, nil, provider.NewUnsupportedFunctionalityError("tool choice type: "+choice.Type, "")
}
