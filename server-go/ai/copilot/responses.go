package copilot

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// ResponsesModel is the fork's OpenAIResponsesLanguageModel. It reads its
// options (and a reasoning part's itemId) from providerOptions.copilot and
// reports item ids under providerMetadata.openai, as the fork does.
type ResponsesModel struct {
	modelID string
	cfg     config
}

var _ provider.LanguageModel = (*ResponsesModel)(nil)

// Provider implements provider.LanguageModel.
func (m *ResponsesModel) Provider() string { return m.cfg.provider }

// ModelID implements provider.LanguageModel.
func (m *ResponsesModel) ModelID() string { return m.modelID }

var httpURLRE = regexp.MustCompile(`^https?://.*$`)

// SupportedURLs implements provider.LanguageModel.
func (m *ResponsesModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return map[string][]*regexp.Regexp{"image/*": {httpURLRE}, "application/pdf": {httpURLRE}}
}

const topLogprobsMax = 20

// responsesModelConfig is getResponsesModelConfig.
type responsesModelConfig struct {
	isReasoning            bool
	systemMode             string
	requiredAutoTruncation bool
	supportsFlex           bool
	supportsPriority       bool
}

func getResponsesModelConfig(id string) responsesModelConfig {
	has := func(p string) bool { return strings.HasPrefix(id, p) }
	c := responsesModelConfig{
		systemMode:   "system",
		supportsFlex: has("o3") || has("o4-mini") || (has("gpt-5") && !has("gpt-5-chat")),
		supportsPriority: has("gpt-4") || has("gpt-5-mini") ||
			(has("gpt-5") && !has("gpt-5-nano") && !has("gpt-5-chat")) || has("o3") || has("o4-mini"),
	}
	if has("gpt-5-chat") {
		return c
	}
	if has("o") || has("gpt-5") || has("codex-") || has("computer-use") {
		c.isReasoning = true
		if has("o1-mini") || has("o1-preview") {
			c.systemMode = "remove"
		} else {
			c.systemMode = "developer"
		}
	}
	return c
}

// responsesOptionKinds is openaiResponsesProviderOptionsSchema.
var responsesOptionKinds = map[string]string{
	"include": "include", "instructions": "str", "logprobs": "logprobs", "maxToolCalls": "num",
	"metadata": "any", "parallelToolCalls": "bool", "previousResponseId": "str", "promptCacheKey": "str",
	"reasoningEffort": "str", "reasoningSummary": "str", "safetyIdentifier": "str", "serviceTier": "tier",
	"store": "bool", "strictJsonSchema": "bool", "textVerbosity": "verbosity", "user": "str",
}

var includeValues = map[string]bool{"reasoning.encrypted_content": true, "file_search_call.results": true, "message.output_text.logprobs": true}

// parseResponsesOptions is parseProviderOptions({provider: 'copilot'}): nil
// when absent.
func parseResponsesOptions(po provider.ProviderOptions) (*jsjson.Object, error) {
	o := po.Get("copilot")
	if o == nil {
		return nil, nil
	}
	invalid := provider.InvalidArgumentError("providerOptions", "invalid copilot provider options")
	for k, kind := range responsesOptionKinds {
		v, ok := o.Get(k)
		if !ok || jsjson.IsUndefined(v) {
			continue
		}
		if v == nil {
			if kind == "logprobs" {
				return nil, invalid
			}
			continue
		}
		valid := true
		switch kind {
		case "str":
			_, valid = v.(string)
		case "num":
			_, valid = v.(float64)
		case "bool":
			_, valid = v.(bool)
		case "logprobs":
			switch t := v.(type) {
			case bool:
			case float64:
				valid = t >= 1 && t <= topLogprobsMax
			default:
				valid = false
			}
		case "tier":
			s, _ := v.(string)
			valid = s == "auto" || s == "flex" || s == "priority"
		case "verbosity":
			s, _ := v.(string)
			valid = s == "low" || s == "medium" || s == "high"
		case "include":
			arr, isArr := v.([]any)
			valid = isArr
			for _, x := range arr {
				s, _ := x.(string)
				if !includeValues[s] {
					valid = false
				}
			}
		}
		if !valid {
			return nil, invalid
		}
	}
	return o, nil
}

func unsupported(feature, details string) provider.Warning {
	return provider.Warning{Type: "unsupported", Feature: feature, Details: details}
}

func hasProviderTool(tools []provider.Tool, id string) bool {
	for _, t := range tools {
		if t.Type == "provider" && t.ID == id {
			return true
		}
	}
	return false
}

func (m *ResponsesModel) getArgs(opts provider.CallOptions) (*jsjson.Object, []provider.Warning, string, error) {
	warnings := []provider.Warning{}
	mc := getResponsesModelConfig(m.modelID)
	if opts.TopK != nil {
		warnings = append(warnings, unsupported("topK", ""))
	}
	if opts.Seed != nil {
		warnings = append(warnings, unsupported("seed", ""))
	}
	if opts.PresencePenalty != nil {
		warnings = append(warnings, unsupported("presencePenalty", ""))
	}
	if opts.FrequencyPenalty != nil {
		warnings = append(warnings, unsupported("frequencyPenalty", ""))
	}
	if opts.StopSequences != nil {
		warnings = append(warnings, unsupported("stopSequences", ""))
	}
	oo, err := parseResponsesOptions(opts.ProviderOptions)
	if err != nil {
		return nil, nil, "", err
	}
	opt := func(k string) any { return optGet(oo, k) }
	store := true
	if b, ok := opt("store").(bool); ok {
		store = b
	}
	input, inputWarnings, err := convertResponsesInput(opts.Prompt, mc.systemMode, store, hasProviderTool(opts.Tools, "openai.local_shell"))
	if err != nil {
		return nil, nil, "", err
	}
	warnings = append(warnings, inputWarnings...)
	strict, _ := opt("strictJsonSchema").(bool)
	include := opt("include")
	addInclude := func(k string) {
		if rnull(include) {
			include = []any{k}
			return
		}
		include = append(append([]any{}, rarr(include)...), k)
	}
	var topLogprobs any = jsjson.Undefined
	switch lp := opt("logprobs").(type) {
	case float64:
		topLogprobs = lp
	case bool:
		if lp {
			topLogprobs = float64(topLogprobsMax)
		}
	}
	if truthy(topLogprobs) {
		addInclude("message.output_text.logprobs")
	}
	webSearchToolName := ""
	for _, t := range opts.Tools {
		if t.Type == "provider" && (t.ID == "openai.web_search" || t.ID == "openai.web_search_preview") {
			webSearchToolName = t.Name
			break
		}
	}
	if webSearchToolName != "" {
		addInclude("web_search_call.action.sources")
	}
	if hasProviderTool(opts.Tools, "openai.code_interpreter") {
		addInclude("code_interpreter_call.outputs")
	}
	args := providerutils.ObjU(
		"model", m.modelID,
		"input", input,
		"temperature", providerutils.OrUndef(opts.Temperature),
		"top_p", providerutils.OrUndef(opts.TopP),
		"max_output_tokens", providerutils.OrUndef(opts.MaxOutputTokens),
	)
	rf := opts.ResponseFormat
	isJSON := rf != nil && rf.Type == "json"
	verbosity := opt("textVerbosity")
	if isJSON || truthy(verbosity) {
		text := jsjson.NewObject()
		if isJSON {
			if rf.Schema != nil {
				name := rf.Name
				if name == "" {
					name = "response"
				}
				var desc any = jsjson.Undefined
				if rf.Description != "" {
					desc = rf.Description
				}
				text.Set("format", providerutils.ObjU("type", "json_schema", "strict", strict, "name", name, "description", desc, "schema", rf.Schema))
			} else {
				text.Set("format", jsjson.Obj("type", "json_object"))
			}
		}
		if truthy(verbosity) {
			text.Set("verbosity", verbosity)
		}
		args.Set("text", text)
	}
	for _, kv := range [][2]string{
		{"max_tool_calls", "maxToolCalls"}, {"metadata", "metadata"}, {"parallel_tool_calls", "parallelToolCalls"},
		{"previous_response_id", "previousResponseId"}, {"store", "store"}, {"user", "user"},
		{"instructions", "instructions"}, {"service_tier", "serviceTier"},
	} {
		args.Set(kv[0], opt(kv[1]))
	}
	args.Set("include", include)
	args.Set("prompt_cache_key", opt("promptCacheKey"))
	args.Set("safety_identifier", opt("safetyIdentifier"))
	args.Set("top_logprobs", topLogprobs)
	effort, summary := opt("reasoningEffort"), opt("reasoningSummary")
	if mc.isReasoning && (!rnull(effort) || !rnull(summary)) {
		r := jsjson.NewObject()
		if !rnull(effort) {
			r.Set("effort", effort)
		}
		if !rnull(summary) {
			r.Set("summary", summary)
		}
		args.Set("reasoning", r)
	}
	if mc.requiredAutoTruncation {
		args.Set("truncation", "auto")
	}
	if mc.isReasoning {
		if opts.Temperature != nil {
			args.Set("temperature", jsjson.Undefined)
			warnings = append(warnings, unsupported("temperature", "temperature is not supported for reasoning models"))
		}
		if opts.TopP != nil {
			args.Set("top_p", jsjson.Undefined)
			warnings = append(warnings, unsupported("topP", "topP is not supported for reasoning models"))
		}
	} else {
		if !rnull(effort) {
			warnings = append(warnings, unsupported("reasoningEffort", "reasoningEffort is not supported for non-reasoning models"))
		}
		if !rnull(summary) {
			warnings = append(warnings, unsupported("reasoningSummary", "reasoningSummary is not supported for non-reasoning models"))
		}
	}
	tier := opt("serviceTier")
	if tier == "flex" && !mc.supportsFlex {
		warnings = append(warnings, unsupported("serviceTier", "flex processing is only available for o3, o4-mini, and gpt-5 models"))
		args.Delete("service_tier")
	}
	if tier == "priority" && !mc.supportsPriority {
		warnings = append(warnings, unsupported("serviceTier", "priority processing is only available for supported models (gpt-4, gpt-5, gpt-5-mini, o3, o4-mini) and requires Enterprise access. gpt-5-nano is not supported"))
		args.Delete("service_tier")
	}
	tools, toolChoice, toolWarnings, err := prepareResponsesTools(opts.Tools, opts.ToolChoice, strict)
	if err != nil {
		return nil, nil, "", err
	}
	args.Set("tools", tools)
	args.Set("tool_choice", toolChoice)
	return args, append(warnings, toolWarnings...), webSearchToolName, nil
}

// mapResponsesFinishReason is mapOpenAIResponseFinishReason.
func mapResponsesFinishReason(reason *string, hasFunctionCall bool) string {
	switch {
	case reason == nil:
		if hasFunctionCall {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	case *reason == "max_output_tokens":
		return provider.FinishLength
	case *reason == "content_filter":
		return provider.FinishContentFilter
	}
	if hasFunctionCall {
		return provider.FinishToolCalls
	}
	return provider.FinishOther
}

func openaiPM(kv ...any) provider.ProviderMetadata {
	return provider.ProviderMetadata{"openai": jsjson.Obj(kv...)}
}

func nullIfNullish(v any) any {
	if rnull(v) {
		return nil
	}
	return v
}

func providerExecuted() *bool { return boolPtr(true) }

func hostedCall(id, name, input string) provider.Content {
	return provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: name, Input: input, ProviderExecuted: providerExecuted()}
}

func toolResult(id, name string, result any) provider.Content {
	return provider.Content{Type: provider.StreamToolResult, ToolCallID: id, ToolName: name, Result: result}
}

// stripWebSearchAction is webSearchCallItem.action's zod output.
func stripWebSearchAction(a any) any {
	if rnull(a) {
		return a
	}
	switch deref(rstr(rget(a, "type"))) {
	case "search":
		return pick(a, "type", "query")
	case "open_page":
		return pick(a, "type", "url")
	case "find":
		return pick(a, "type", "url", "pattern")
	}
	return a
}

// stripCodeOutputs is codeInterpreterCallItem.outputs' zod output.
func stripCodeOutputs(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, o := range arr {
		switch deref(rstr(rget(o, "type"))) {
		case "logs":
			out[i] = pick(o, "type", "logs")
		case "image":
			out[i] = pick(o, "type", "url")
		default:
			out[i] = o
		}
	}
	return out
}

func fileSearchResult(item any) any {
	var results any = nil
	if rs, ok := rget(item, "results").([]any); ok {
		list := make([]any, len(rs))
		for i, r := range rs {
			list[i] = providerutils.ObjU("attributes", undef(rget(r, "attributes")), "fileId", undef(rget(r, "file_id")),
				"filename", undef(rget(r, "filename")), "score", undef(rget(r, "score")), "text", undef(rget(r, "text")))
		}
		results = list
	}
	return providerutils.ObjU("queries", undef(rget(item, "queries")), "results", results)
}

func localShellInput(action any, camel bool) string {
	if !camel {
		return jsStringify(jsjson.Obj("action", pick(action, "type", "command", "timeout_ms", "user", "working_directory", "env")))
	}
	return jsStringify(jsjson.Obj("action", providerutils.ObjU("type", "exec", "command", undef(rget(action, "command")),
		"timeoutMs", undef(rget(action, "timeout_ms")), "user", undef(rget(action, "user")),
		"workingDirectory", undef(rget(action, "working_directory")), "env", undef(rget(action, "env")))))
}

func (m *ResponsesModel) source(a any) *provider.Content {
	switch deref(rstr(rget(a, "type"))) {
	case "url_citation":
		return &provider.Content{Type: provider.StreamSource, SourceType: "url", ID: m.cfg.genID(),
			URL: deref(rstr(rget(a, "url"))), Title: deref(rstr(rget(a, "title")))}
	case "file_citation":
		title := rstr(rget(a, "quote"))
		if title == nil {
			title = rstr(rget(a, "filename"))
		}
		if title == nil {
			t := "Document"
			title = &t
		}
		fn := rstr(rget(a, "filename"))
		if fn == nil {
			fn = rstr(rget(a, "file_id"))
		}
		return &provider.Content{Type: provider.StreamSource, SourceType: "document", ID: m.cfg.genID(),
			MediaType: "text/plain", Title: *title, Filename: deref(fn)}
	}
	return nil
}

func stripResponsesUsage(u any) any {
	if robj(u) == nil {
		return u
	}
	o := pick(u, "input_tokens", "input_tokens_details", "output_tokens", "output_tokens_details").(*jsjson.Object)
	if d, ok := o.Get("input_tokens_details"); ok && robj(d) != nil {
		o.Set("input_tokens_details", pick(d, "cached_tokens"))
	}
	if d, ok := o.Get("output_tokens_details"); ok && robj(d) != nil {
		o.Set("output_tokens_details", pick(d, "reasoning_tokens"))
	}
	return o
}

func wantLogprobs(opts provider.CallOptions) bool {
	return truthy(optGet(opts.ProviderOptions.Get("openai"), "logprobs"))
}

// validGenerateResponse checks the required fields of the doGenerate zod
// schema.
func validGenerateResponse(raw any) bool {
	if rstr(rget(raw, "id")) == nil || rnum(rget(raw, "created_at")) == nil || rstr(rget(raw, "model")) == nil {
		return false
	}
	if _, ok := rget(raw, "output").([]any); !ok {
		return false
	}
	u := rget(raw, "usage")
	return rnum(rget(u, "input_tokens")) != nil && rnum(rget(u, "output_tokens")) != nil
}

// DoGenerate implements provider.LanguageModel.
func (m *ResponsesModel) DoGenerate(ctx context.Context, opts provider.CallOptions) (*provider.GenerateResult, error) {
	args, warnings, webSearchToolName, err := m.getArgs(opts)
	if err != nil {
		return nil, err
	}
	r, err := post(ctx, m.cfg, "/responses", opts, args)
	if err != nil {
		return nil, err
	}
	var discard json.RawMessage
	raw, err := providerutils.ReadJSONResponse(r.resp, r.url, args, &discard)
	if err != nil {
		return nil, err
	}
	if !validGenerateResponse(raw) {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Invalid JSON response", Cause: &provider.TypeValidationError{Value: raw},
			StatusCode: r.resp.StatusCode, URL: r.url, RequestBodyValues: args, ResponseHeaders: r.headers,
			ResponseBody: jsStringify(raw),
		}, boolPtr(false))
	}
	if e := rget(raw, "error"); !rnull(e) {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: deref(rstr(rget(e, "message"))), URL: r.url, RequestBodyValues: args, StatusCode: 400,
			ResponseHeaders: r.headers, ResponseBody: jsStringify(raw), IsRetryable: false,
		}, boolPtr(false))
	}
	webName := webSearchToolName
	if webName == "" {
		webName = "web_search"
	}
	content := []provider.Content{}
	logprobs := []any{}
	hasFunctionCall := false
	for _, part := range rarr(rget(raw, "output")) {
		id := deref(rstr(rget(part, "id")))
		switch deref(rstr(rget(part, "type"))) {
		case "reasoning":
			summary := rarr(rget(part, "summary"))
			if len(summary) == 0 {
				summary = []any{jsjson.Obj("type", "summary_text", "text", "")}
			}
			for _, s := range summary {
				content = append(content, provider.Content{Type: provider.ContentReasoning, Text: deref(rstr(rget(s, "text"))),
					ProviderMetadata: openaiPM("itemId", id, "reasoningEncryptedContent", nullIfNullish(rget(part, "encrypted_content")))})
			}
		case "image_generation_call":
			content = append(content, hostedCall(id, "image_generation", "{}"),
				toolResult(id, "image_generation", jsjson.Obj("result", undef(rget(part, "result")))))
		case "local_shell_call":
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: deref(rstr(rget(part, "call_id"))),
				ToolName: "local_shell", Input: localShellInput(rget(part, "action"), false), ProviderMetadata: openaiPM("itemId", id)})
		case "message":
			for _, cp := range rarr(rget(part, "content")) {
				if lp := rget(cp, "logprobs"); wantLogprobs(opts) && truthy(lp) {
					logprobs = append(logprobs, lp)
				}
				content = append(content, provider.Content{Type: provider.ContentText, Text: deref(rstr(rget(cp, "text"))),
					ProviderMetadata: openaiPM("itemId", id)})
				for _, a := range rarr(rget(cp, "annotations")) {
					if s := m.source(a); s != nil {
						content = append(content, *s)
					}
				}
			}
		case "function_call":
			hasFunctionCall = true
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: deref(rstr(rget(part, "call_id"))),
				ToolName: deref(rstr(rget(part, "name"))), Input: deref(rstr(rget(part, "arguments"))), ProviderMetadata: openaiPM("itemId", id)})
		case "web_search_call":
			content = append(content, hostedCall(id, webName, jsStringify(providerutils.ObjU("action", stripWebSearchAction(rget(part, "action"))))),
				toolResult(id, webName, providerutils.ObjU("status", undef(rget(part, "status")))))
		case "computer_call":
			status := rget(part, "status")
			if !truthy(status) {
				status = "completed"
			}
			content = append(content, hostedCall(id, "computer_use", ""),
				toolResult(id, "computer_use", jsjson.Obj("type", "computer_use_tool_result", "status", status)))
		case "file_search_call":
			content = append(content, hostedCall(id, "file_search", "{}"), toolResult(id, "file_search", fileSearchResult(part)))
		case "code_interpreter_call":
			content = append(content,
				hostedCall(id, "code_interpreter", jsStringify(providerutils.ObjU("code", undef(rget(part, "code")), "containerId", undef(rget(part, "container_id"))))),
				toolResult(id, "code_interpreter", jsjson.Obj("outputs", stripCodeOutputs(rget(part, "outputs")))))
		}
	}
	meta := jsjson.Obj("responseId", rget(raw, "id"))
	if len(logprobs) > 0 {
		meta.Set("logprobs", logprobs)
	}
	if st := rstr(rget(raw, "service_tier")); st != nil {
		meta.Set("serviceTier", *st)
	}
	reason := rstr(rpath(raw, "incomplete_details", "reason"))
	u := rget(raw, "usage")
	cached := rint(rpath(u, "input_tokens_details", "cached_tokens"))
	input := rint(rget(u, "input_tokens"))
	var noCache *int
	if cached != nil {
		noCache = provider.Int(*input - *cached)
	}
	return &provider.GenerateResult{
		Content:      content,
		FinishReason: provider.FinishReason{Unified: mapResponsesFinishReason(reason, hasFunctionCall), Raw: deref(reason)},
		Usage: provider.Usage{
			InputTokens:  provider.InputTokens{Total: input, NoCache: noCache, CacheRead: cached},
			OutputTokens: provider.OutputTokens{Total: rint(rget(u, "output_tokens")), Reasoning: rint(rpath(u, "output_tokens_details", "reasoning_tokens"))},
			Raw:          stripResponsesUsage(u),
		},
		ProviderMetadata: provider.ProviderMetadata{"openai": meta},
		Request:          &provider.RequestInfo{Body: jsjson.MarshalString(args)},
		Response: &provider.ResponseInfo{
			ID: deref(rstr(rget(raw, "id"))), ModelID: deref(rstr(rget(raw, "model"))),
			Timestamp: timestamp(rnum(rget(raw, "created_at"))), Headers: r.headers, Body: raw,
		},
		Warnings: warnings,
	}, nil
}

type ongoingCall struct {
	toolName, toolCallID, containerID string
}

type activeReasoningItem struct {
	canonicalID      string
	encryptedContent any
	summaryParts     []int
}

// escapeJSONDelta is JSON.stringify(s).slice(1, -1).
func escapeJSONDelta(s string) string {
	q := jsStringify(s)
	return q[1 : len(q)-1]
}

// stripErrorChunk is errorChunkSchema's output when the chunk matches it
// (else the loose fallback keeps every field).
func stripErrorChunk(v any) any {
	p := rget(v, "param")
	if rstr(rget(v, "code")) == nil || rstr(rget(v, "message")) == nil || rnum(rget(v, "sequence_number")) == nil ||
		(!rnull(p) && rstr(p) == nil) {
		return v
	}
	return pick(v, "type", "code", "message", "param", "sequence_number")
}

// DoStream implements provider.LanguageModel.
func (m *ResponsesModel) DoStream(ctx context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	args, warnings, webSearchToolName, err := m.getArgs(opts)
	if err != nil {
		return nil, err
	}
	body := args.Clone()
	body.Set("stream", true)
	r, err := post(ctx, m.cfg, "/responses", opts, body)
	if err != nil {
		return nil, err
	}
	webName := webSearchToolName
	if webName == "" {
		webName = "web_search"
	}
	seq := func(yield func(provider.StreamPart) bool) {
		defer r.resp.Body.Close()
		if !yield(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: warnings}) {
			return
		}
		finish := provider.FinishReason{Unified: provider.FinishOther}
		var inputTokens, outputTokens, totalTokens, reasoningTokens, cachedTokens *int
		logprobs := []any{}
		var responseID any
		ongoing := map[int]*ongoingCall{}
		hasFunctionCall := false
		active := map[int]*activeReasoningItem{}
		currentReasoning := -1
		currentTextID := ""
		var serviceTier *string
		for ev := range providerutils.ParseJSONEventStream[json.RawMessage](r.resp.Body) {
			var out []provider.StreamPart
			emit := func(p provider.StreamPart) { out = append(out, p) }
			if opts.IncludeRawChunks {
				emit(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.RawValue})
			}
			v := ev.RawValue
			typ := rstr(rget(v, "type"))
			switch {
			case ev.Err != nil:
				finish = provider.FinishReason{Unified: provider.FinishError}
				emit(provider.StreamPart{Type: provider.StreamError, Error: ev.Err})
			case typ == nil:
				finish = provider.FinishReason{Unified: provider.FinishError}
				emit(provider.StreamPart{Type: provider.StreamError, Error: &provider.TypeValidationError{Value: v}})
			default:
				m.streamChunk(v, *typ, opts, webName, emit, &streamState{
					finish: &finish, inputTokens: &inputTokens, outputTokens: &outputTokens, totalTokens: &totalTokens,
					reasoningTokens: &reasoningTokens, cachedTokens: &cachedTokens, logprobs: &logprobs,
					responseID: &responseID, ongoing: ongoing, hasFunctionCall: &hasFunctionCall, active: active,
					currentReasoning: &currentReasoning, currentTextID: &currentTextID, serviceTier: &serviceTier,
				})
			}
			for _, p := range out {
				if !yield(p) {
					return
				}
			}
		}
		if currentTextID != "" {
			if !yield(provider.StreamPart{Type: provider.StreamTextEnd, ID: currentTextID}) {
				return
			}
		}
		meta := jsjson.Obj("responseId", responseID)
		if len(logprobs) > 0 {
			meta.Set("logprobs", logprobs)
		}
		if serviceTier != nil {
			meta.Set("serviceTier", *serviceTier)
		}
		var noCache *int
		if inputTokens != nil && cachedTokens != nil {
			noCache = provider.Int(*inputTokens - *cachedTokens)
		}
		u := provider.Usage{
			InputTokens:  provider.InputTokens{Total: inputTokens, NoCache: noCache, CacheRead: cachedTokens},
			OutputTokens: provider.OutputTokens{Total: outputTokens, Reasoning: reasoningTokens},
			Raw: providerutils.ObjU("input_tokens", providerutils.OrUndef(inputTokens), "output_tokens", providerutils.OrUndef(outputTokens),
				"total_tokens", providerutils.OrUndef(totalTokens)),
		}
		yield(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &finish, Usage: &u, ProviderMetadata: provider.ProviderMetadata{"openai": meta}})
	}
	return &provider.StreamResult{Stream: seq, Request: &provider.RequestInfo{Body: args}, Response: &provider.ResponseInfo{Headers: r.headers}}, nil
}

type streamState struct {
	finish                                                                *provider.FinishReason
	inputTokens, outputTokens, totalTokens, reasoningTokens, cachedTokens **int
	logprobs                                                              *[]any
	responseID                                                            *any
	ongoing                                                               map[int]*ongoingCall
	hasFunctionCall                                                       *bool
	active                                                                map[int]*activeReasoningItem
	currentReasoning                                                      *int
	currentTextID                                                         *string
	serviceTier                                                           **string
}

func outputIndex(v any) int {
	if n := rint(rget(v, "output_index")); n != nil {
		return *n
	}
	return -1
}

func (m *ResponsesModel) streamChunk(v any, typ string, opts provider.CallOptions, webName string, emit func(provider.StreamPart), st *streamState) {
	item := rget(v, "item")
	itemType := deref(rstr(rget(item, "type")))
	itemID := deref(rstr(rget(item, "id")))
	idx := outputIndex(v)
	switch typ {
	case "response.output_item.added":
		switch itemType {
		case "function_call":
			callID, name := deref(rstr(rget(item, "call_id"))), deref(rstr(rget(item, "name")))
			st.ongoing[idx] = &ongoingCall{toolName: name, toolCallID: callID}
			emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: callID, ToolName: name})
		case "web_search_call":
			st.ongoing[idx] = &ongoingCall{toolName: webName, toolCallID: itemID}
			emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: itemID, ToolName: webName})
		case "computer_call":
			st.ongoing[idx] = &ongoingCall{toolName: "computer_use", toolCallID: itemID}
			emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: itemID, ToolName: "computer_use"})
		case "code_interpreter_call":
			cid := deref(rstr(rget(item, "container_id")))
			st.ongoing[idx] = &ongoingCall{toolName: "code_interpreter", toolCallID: itemID, containerID: cid}
			emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: itemID, ToolName: "code_interpreter"})
			emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: itemID, Delta: `{"containerId":"` + cid + `","code":"`})
		case "file_search_call":
			emit(hostedCall(itemID, "file_search", "{}"))
		case "image_generation_call":
			emit(hostedCall(itemID, "image_generation", "{}"))
		case "message":
			*st.currentTextID = itemID
			emit(provider.StreamPart{Type: provider.StreamTextStart, ID: itemID, ProviderMetadata: openaiPM("itemId", itemID)})
		case "reasoning":
			enc, ok := robjGet(item, "encrypted_content")
			if !ok {
				enc = jsjson.Undefined
			}
			st.active[idx] = &activeReasoningItem{canonicalID: itemID, encryptedContent: enc, summaryParts: []int{0}}
			*st.currentReasoning = idx
			emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: itemID + ":0",
				ProviderMetadata: openaiPM("itemId", itemID, "reasoningEncryptedContent", nullIfNullish(enc))})
		}
	case "response.output_item.done":
		switch itemType {
		case "function_call":
			delete(st.ongoing, idx)
			*st.hasFunctionCall = true
			callID := deref(rstr(rget(item, "call_id")))
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: callID})
			emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: callID, ToolName: deref(rstr(rget(item, "name"))),
				Input: deref(rstr(rget(item, "arguments"))), ProviderMetadata: openaiPM("itemId", itemID)})
		case "web_search_call":
			delete(st.ongoing, idx)
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: itemID})
			emit(hostedCall(itemID, "web_search", jsStringify(providerutils.ObjU("action", stripWebSearchAction(rget(item, "action"))))))
			emit(toolResult(itemID, "web_search", providerutils.ObjU("status", undef(rget(item, "status")))))
		case "computer_call":
			delete(st.ongoing, idx)
			status := rget(item, "status")
			if !truthy(status) {
				status = "completed"
			}
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: itemID})
			emit(hostedCall(itemID, "computer_use", ""))
			emit(toolResult(itemID, "computer_use", jsjson.Obj("type", "computer_use_tool_result", "status", status)))
		case "file_search_call":
			delete(st.ongoing, idx)
			emit(toolResult(itemID, "file_search", fileSearchResult(item)))
		case "code_interpreter_call":
			delete(st.ongoing, idx)
			emit(toolResult(itemID, "code_interpreter", jsjson.Obj("outputs", stripCodeOutputs(rget(item, "outputs")))))
		case "image_generation_call":
			emit(toolResult(itemID, "image_generation", jsjson.Obj("result", undef(rget(item, "result")))))
		case "local_shell_call":
			delete(st.ongoing, idx)
			emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: deref(rstr(rget(item, "call_id"))), ToolName: "local_shell",
				Input: localShellInput(rget(item, "action"), true), ProviderMetadata: openaiPM("itemId", itemID)})
		case "message":
			if *st.currentTextID != "" {
				emit(provider.StreamPart{Type: provider.StreamTextEnd, ID: *st.currentTextID})
				*st.currentTextID = ""
			}
		case "reasoning":
			a := st.active[idx]
			if a == nil {
				return
			}
			for _, si := range a.summaryParts {
				emit(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: a.canonicalID + ":" + itoa(si),
					ProviderMetadata: openaiPM("itemId", a.canonicalID, "reasoningEncryptedContent", nullIfNullish(rget(item, "encrypted_content")))})
			}
			delete(st.active, idx)
			if *st.currentReasoning == idx {
				*st.currentReasoning = -1
			}
		}
	case "response.function_call_arguments.delta":
		if tc := st.ongoing[idx]; tc != nil {
			emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: deref(rstr(rget(v, "delta")))})
		}
	case "response.image_generation_call.partial_image":
		p := toolResult(deref(rstr(rget(v, "item_id"))), "image_generation", jsjson.Obj("result", undef(rget(v, "partial_image_b64"))))
		p.Preliminary = boolPtr(true)
		emit(p)
	case "response.code_interpreter_call_code.delta":
		if tc := st.ongoing[idx]; tc != nil {
			emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: escapeJSONDelta(deref(rstr(rget(v, "delta"))))})
		}
	case "response.code_interpreter_call_code.done":
		if tc := st.ongoing[idx]; tc != nil {
			emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: `"}`})
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.toolCallID})
			emit(hostedCall(tc.toolCallID, "code_interpreter", jsStringify(providerutils.ObjU("code", undef(rget(v, "code")), "containerId", tc.containerID))))
		}
	case "response.created":
		resp := rget(v, "response")
		*st.responseID = rget(resp, "id")
		emit(provider.StreamPart{Type: provider.StreamResponseMetadata, ID: deref(rstr(rget(resp, "id"))),
			Timestamp: timestamp(rnum(rget(resp, "created_at"))), ModelID: deref(rstr(rget(resp, "model")))})
	case "response.output_text.delta":
		if *st.currentTextID == "" {
			*st.currentTextID = deref(rstr(rget(v, "item_id")))
			emit(provider.StreamPart{Type: provider.StreamTextStart, ID: *st.currentTextID, ProviderMetadata: openaiPM("itemId", rget(v, "item_id"))})
		}
		emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: *st.currentTextID, Delta: deref(rstr(rget(v, "delta")))})
		if lp := rget(v, "logprobs"); wantLogprobs(opts) && truthy(lp) {
			*st.logprobs = append(*st.logprobs, lp)
		}
	case "response.reasoning_summary_part.added":
		if a := st.active[*st.currentReasoning]; *st.currentReasoning >= 0 && a != nil {
			si := derefInt(rint(rget(v, "summary_index")))
			if si > 0 {
				a.summaryParts = append(a.summaryParts, si)
				emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: a.canonicalID + ":" + itoa(si),
					ProviderMetadata: openaiPM("itemId", a.canonicalID, "reasoningEncryptedContent", nullIfNullish(a.encryptedContent))})
			}
		}
	case "response.reasoning_summary_text.delta":
		if a := st.active[*st.currentReasoning]; *st.currentReasoning >= 0 && a != nil {
			emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: a.canonicalID + ":" + itoa(derefInt(rint(rget(v, "summary_index")))),
				Delta: deref(rstr(rget(v, "delta"))), ProviderMetadata: openaiPM("itemId", a.canonicalID)})
		}
	case "response.completed", "response.incomplete":
		resp := rget(v, "response")
		reason := rstr(rpath(resp, "incomplete_details", "reason"))
		*st.finish = provider.FinishReason{Unified: mapResponsesFinishReason(reason, *st.hasFunctionCall), Raw: deref(reason)}
		u := rget(resp, "usage")
		in, outT := rint(rget(u, "input_tokens")), rint(rget(u, "output_tokens"))
		*st.inputTokens, *st.outputTokens = in, outT
		if in != nil && outT != nil {
			*st.totalTokens = provider.Int(*in + *outT)
		} else {
			*st.totalTokens = nil
		}
		*st.reasoningTokens = rint(rpath(u, "output_tokens_details", "reasoning_tokens"))
		*st.cachedTokens = rint(rpath(u, "input_tokens_details", "cached_tokens"))
		if s := rstr(rget(resp, "service_tier")); s != nil {
			*st.serviceTier = s
		}
	case "response.output_text.annotation.added":
		if s := m.source(rget(v, "annotation")); s != nil {
			emit(*s)
		}
	case "error":
		emit(provider.StreamPart{Type: provider.StreamError, Error: stripErrorChunk(v)})
	}
}

func robjGet(v any, key string) (any, bool) {
	o := robj(v)
	if o == nil {
		return nil, false
	}
	return o.Get(key)
}

func itoa(n int) string { return jsStringify(float64(n)) }

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
