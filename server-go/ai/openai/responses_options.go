package openai

import (
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// zResponsesOptions is openaiLanguageModelResponsesOptionsSchema. The
// number bounds of logprobs (1..20) and allowedTools.toolNames (min 1) are
// checked in parseResponsesOptions.
var zResponsesOptions = zObj(
	zF("conversation", zStr().nullish()),
	zF("include", zArr(zLit("reasoning.encrypted_content", "file_search_call.results", "web_search_call.results", "message.output_text.logprobs")).nullish()),
	zF("instructions", zStr().nullish()),
	zF("logprobs", zOr(zBoolean(), zNum()).opt()),
	zF("maxToolCalls", zNum().nullish()),
	zF("metadata", zAnything().nullish()),
	zF("parallelToolCalls", zBoolean().nullish()),
	zF("previousResponseId", zStr().nullish()),
	zF("promptCacheKey", zStr().nullish()),
	zF("promptCacheOptions", zObj(zF("mode", zLit("implicit", "explicit").opt()), zF("ttl", zLit("30m").opt())).opt()),
	zF("promptCacheRetention", zLit("in_memory", "24h").nullish()),
	zF("reasoningEffort", zStr().nullish()),
	zF("reasoningMode", zLit("standard", "pro").opt()),
	zF("reasoningContext", zLit("auto", "current_turn", "all_turns").opt()),
	zF("reasoningSummary", zStr().nullish()),
	zF("safetyIdentifier", zStr().nullish()),
	zF("serviceTier", zLit("auto", "flex", "priority", "default").nullish()),
	zF("store", zBoolean().nullish()),
	zF("passThroughUnsupportedFiles", zBoolean().opt()),
	zF("strictJsonSchema", zBoolean().nullish()),
	zF("textVerbosity", zLit("low", "medium", "high").nullish()),
	zF("truncation", zLit("auto", "disabled").nullish()),
	zF("user", zStr().nullish()),
	zF("systemMessageMode", zLit("system", "developer", "remove").opt()),
	zF("forceReasoning", zBoolean().opt()),
	zF("contextManagement", zArr(zObj(zF("type", zLit("compaction")), zF("compactThreshold", zNum()))).nullish()),
	zF("allowedTools", zObj(zF("toolNames", zArr(zStr())), zF("mode", zLit("auto", "required").opt())).opt()),
)

// parseResponsesOptions is parseProviderOptions({provider: name, schema:
// openaiLanguageModelResponsesOptionsSchema}): nil when the options are
// absent, the zod output otherwise.
func parseResponsesOptions(po provider.ProviderOptions, name string) (*jsjson.Object, error) {
	raw := po.Get(name)
	if raw == nil {
		return nil, nil
	}
	invalid := provider.InvalidArgumentError("providerOptions", "invalid "+name+" provider options")
	v, ok := zParse(zResponsesOptions, raw, true)
	if !ok {
		return nil, invalid
	}
	o := v.(*jsjson.Object)
	if lp, ok := oGet(o, "logprobs").(float64); ok && (lp < 1 || lp > responsesTopLogprobsMax) {
		return nil, invalid
	}
	if at := oObj(o, "allowedTools"); at != nil {
		if names, _ := oGet(at, "toolNames").([]any); len(names) < 1 {
			return nil, invalid
		}
	}
	return o, nil
}
