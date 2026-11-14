package openai

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"regexp"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// ChatModel is OpenAIChatLanguageModel (Chat Completions API).
type ChatModel struct {
	modelID string
	cfg     Config
}

// NewChatModel returns the Chat Completions model.
func NewChatModel(modelID string, cfg Config) *ChatModel {
	return &ChatModel{modelID: modelID, cfg: cfg}
}

func (m *ChatModel) Provider() string { return m.cfg.Provider }
func (m *ChatModel) ModelID() string  { return m.modelID }

var chatImageURL = regexp.MustCompile(`^https?://.*$`)

func (m *ChatModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return map[string][]*regexp.Regexp{"image/*": {chatImageURL}}
}

func (m *ChatModel) generateID() string {
	if m.cfg.GenerateID != nil {
		return m.cfg.GenerateID()
	}
	return providerutils.GenerateID()
}

// chatCapabilities is getOpenAILanguageModelCapabilities.
type chatCapabilities struct {
	isReasoning, flex, priority, nonReasoningParams bool
}

func chatModelCapabilities(id string) chatCapabilities {
	p := func(s string) bool { return strings.HasPrefix(id, s) }
	gpt5 := p("gpt-5") && !p("gpt-5-chat")
	return chatCapabilities{
		isReasoning:        p("o1") || p("o3") || p("o4-mini") || gpt5,
		flex:               p("o3") || p("o4-mini") || gpt5,
		priority:           p("gpt-4") || (p("gpt-5") && !p("gpt-5-nano") && !p("gpt-5-chat") && !p("gpt-5.4-nano")) || p("o3") || p("o4-mini"),
		nonReasoningParams: p("gpt-5.1") || p("gpt-5.2") || p("gpt-5.3") || p("gpt-5.4") || p("gpt-5.5") || p("gpt-5.6"),
	}
}

func chatOptBool(o *jsjson.Object, k string) (bool, bool) {
	b, ok := chatOpt(o, k).(bool)
	return b, ok
}

// getArgs builds the request body (without stream fields) and warnings.
func (m *ChatModel) getArgs(o provider.CallOptions, stream bool) (*jsjson.Object, []provider.Warning, error) {
	warnings := []provider.Warning{}
	opts := o.ProviderOptions.Get("openai")
	if opts == nil {
		opts = jsjson.NewObject()
	}
	caps := chatModelCapabilities(m.modelID)

	var effort any = chatOpt(opts, "reasoningEffort")
	if jsjson.IsUndefined(effort) && providerutils.IsCustomReasoning(o.Reasoning) {
		effort = o.Reasoning
	}
	isReasoning := caps.isReasoning
	if b, ok := chatOptBool(opts, "forceReasoning"); ok {
		isReasoning = b
	}
	if o.TopK != nil {
		warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "topK"})
	}
	mode := "system"
	if s, ok := chatOpt(opts, "systemMessageMode").(string); ok {
		mode = s
	} else if isReasoning {
		mode = "developer"
	}
	messages, msgWarnings, err := convertToChatMessages(o.Prompt, mode)
	if err != nil {
		return nil, nil, err
	}
	warnings = append(warnings, msgWarnings...)

	strict := true
	if b, ok := chatOptBool(opts, "strictJsonSchema"); ok {
		strict = b
	}

	und := jsjson.Undefined
	logitBias := chatOpt(opts, "logitBias")
	var logprobs, topLogprobs any = und, und
	switch lp := chatOpt(opts, "logprobs").(type) {
	case bool:
		if lp {
			logprobs, topLogprobs = true, 0
		}
	case float64:
		logprobs, topLogprobs = true, lp
	}
	var maxTokens, temperature, topP, freq, pres, seed, stop, respFormat any = und, und, und, und, und, und, und, und
	if o.MaxOutputTokens != nil {
		maxTokens = *o.MaxOutputTokens
	}
	if o.Temperature != nil {
		temperature = *o.Temperature
	}
	if o.TopP != nil {
		topP = *o.TopP
	}
	if o.FrequencyPenalty != nil {
		freq = *o.FrequencyPenalty
	}
	if o.PresencePenalty != nil {
		pres = *o.PresencePenalty
	}
	if o.Seed != nil {
		seed = *o.Seed
	}
	if o.StopSequences != nil {
		stop = o.StopSequences
	}
	if rf := o.ResponseFormat; rf != nil && rf.Type == "json" {
		if rf.Schema != nil {
			name := rf.Name
			if name == "" {
				name = "response"
			}
			var desc any = und
			if rf.Description != "" {
				desc = rf.Description
			}
			respFormat = jsjson.Obj("type", "json_schema", "json_schema", jsjson.Obj(
				"schema", rf.Schema, "strict", strict, "name", name, "description", desc))
		} else {
			respFormat = jsjson.Obj("type", "json_object")
		}
	}
	maxCompletion := chatOpt(opts, "maxCompletionTokens")
	serviceTier := chatOpt(opts, "serviceTier")
	promptCacheOptions := chatOpt(opts, "promptCacheOptions")
	if !jsjson.IsUndefined(promptCacheOptions) {
		promptCacheOptions = chatPick(promptCacheOptions, []chatField{{Key: "mode"}, {Key: "ttl"}})
	}

	if isReasoning {
		if effort != "none" || !caps.nonReasoningParams {
			if !jsjson.IsUndefined(temperature) {
				temperature = und
				warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "temperature", Details: "temperature is not supported for reasoning models"})
			}
			if !jsjson.IsUndefined(topP) {
				topP = und
				warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "topP", Details: "topP is not supported for reasoning models"})
			}
			if !jsjson.IsUndefined(logprobs) {
				logprobs = und
				warnings = append(warnings, provider.Warning{Type: "other", Message: "logprobs is not supported for reasoning models"})
			}
		}
		if !jsjson.IsUndefined(freq) {
			freq = und
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "frequencyPenalty", Details: "frequencyPenalty is not supported for reasoning models"})
		}
		if !jsjson.IsUndefined(pres) {
			pres = und
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "presencePenalty", Details: "presencePenalty is not supported for reasoning models"})
		}
		if !jsjson.IsUndefined(logitBias) {
			logitBias = und
			warnings = append(warnings, provider.Warning{Type: "other", Message: "logitBias is not supported for reasoning models"})
		}
		if !jsjson.IsUndefined(topLogprobs) {
			topLogprobs = und
			warnings = append(warnings, provider.Warning{Type: "other", Message: "topLogprobs is not supported for reasoning models"})
		}
		if !jsjson.IsUndefined(maxTokens) {
			if jsjson.IsUndefined(maxCompletion) {
				maxCompletion = maxTokens
			}
			maxTokens = und
		}
	} else if strings.HasPrefix(m.modelID, "gpt-4o-search-preview") || strings.HasPrefix(m.modelID, "gpt-4o-mini-search-preview") {
		if !jsjson.IsUndefined(temperature) {
			temperature = und
			warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "temperature", Details: "temperature is not supported for the search preview models and has been removed."})
		}
	}
	if serviceTier == "flex" && !caps.flex {
		warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "serviceTier", Details: "flex processing is only available for o3, o4-mini, and gpt-5 models"})
		serviceTier = und
	}
	if serviceTier == "priority" && !caps.priority {
		warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: "serviceTier", Details: "priority processing is only available for supported models (gpt-4, gpt-5, gpt-5-mini, o3, o4-mini) and requires Enterprise access. gpt-5-nano is not supported"})
		serviceTier = und
	}
	tools, toolChoice, toolWarnings, err := prepareChatTools(o.Tools, o.ToolChoice)
	if err != nil {
		return nil, nil, err
	}
	body := jsjson.Obj(
		"model", m.modelID,
		"logit_bias", logitBias,
		"logprobs", logprobs,
		"top_logprobs", topLogprobs,
		"user", chatOpt(opts, "user"),
		"parallel_tool_calls", chatOpt(opts, "parallelToolCalls"),
		"max_tokens", maxTokens,
		"temperature", temperature,
		"top_p", topP,
		"frequency_penalty", freq,
		"presence_penalty", pres,
		"response_format", respFormat,
		"stop", stop,
		"seed", seed,
		"verbosity", chatOpt(opts, "textVerbosity"),
		"max_completion_tokens", maxCompletion,
		"store", chatOpt(opts, "store"),
		"metadata", chatOpt(opts, "metadata"),
		"prediction", chatOpt(opts, "prediction"),
		"reasoning_effort", effort,
		"service_tier", serviceTier,
		"prompt_cache_key", chatOpt(opts, "promptCacheKey"),
		"prompt_cache_options", promptCacheOptions,
		"prompt_cache_retention", chatOpt(opts, "promptCacheRetention"),
		"safety_identifier", chatOpt(opts, "safetyIdentifier"),
		"messages", messages,
		"tools", tools,
		"tool_choice", toolChoice,
	)
	if stream {
		body.Set("stream", true)
		body.Set("stream_options", jsjson.Obj("include_usage", true))
	}
	return body, append(warnings, toolWarnings...), nil
}

// request resolves the URL and headers (url first, as in TS) and posts.
func (m *ChatModel) post(ctx context.Context, o provider.CallOptions, body any) (string, *chatHTTPResult, error) {
	url, err := ResolveURL(m.cfg, m.modelID, "/chat/completions")
	if err != nil {
		return "", nil, err
	}
	headers, err := ResolveHeaders(m.cfg)
	if err != nil {
		return url, nil, err
	}
	resp, respHeaders, err := providerutils.PostJSON(ctx, providerutils.PostJSONOptions{
		URL: url, Headers: combineCallHeaders(headers, o.Headers), Body: body,
		Fetch: m.cfg.Fetch, OnError: FailedResponseHandler,
	})
	if err != nil {
		return url, nil, err
	}
	return url, &chatHTTPResult{resp: resp, headers: respHeaders}, nil
}

// chatResponseMetadata is getResponseMetadata.
func chatResponseMetadata(v any) (id, model string, ts *time.Time) {
	id, _ = chatGet(v, "id").(string)
	model, _ = chatGet(v, "model").(string)
	if c, ok := chatGet(v, "created").(float64); ok && c != 0 {
		t := time.UnixMilli(int64(c * 1000)).UTC()
		ts = &t
	}
	return
}

// chatUsage is convertOpenAIChatUsage (usage is the zod-stripped value).
func chatUsage(usage any) provider.Usage {
	if usage == nil {
		return provider.Usage{}
	}
	num := func(keys ...string) (int, bool) { return chatInt(chatPath(usage, keys...)) }
	prompt, _ := num("prompt_tokens")
	completion, _ := num("completion_tokens")
	cached, _ := num("prompt_tokens_details", "cached_tokens")
	cacheWrite, hasCacheWrite := num("prompt_tokens_details", "cache_write_tokens")
	reasoning, _ := num("completion_tokens_details", "reasoning_tokens")
	u := provider.Usage{
		InputTokens: provider.InputTokens{
			Total: provider.Int(prompt), NoCache: provider.Int(prompt - cached - cacheWrite), CacheRead: provider.Int(cached),
		},
		OutputTokens: provider.OutputTokens{
			Total: provider.Int(completion), Text: provider.Int(completion - reasoning), Reasoning: provider.Int(reasoning),
		},
		Raw: usage,
	}
	if hasCacheWrite {
		u.InputTokens.CacheWrite = provider.Int(cacheWrite)
	}
	return u
}

// mapFinishReason is mapOpenAIFinishReason.
func chatMapFinishReason(r string) string {
	switch r {
	case "stop":
		return provider.FinishStop
	case "length":
		return provider.FinishLength
	case "content_filter":
		return provider.FinishContentFilter
	case "function_call", "tool_calls":
		return provider.FinishToolCalls
	}
	return provider.FinishOther
}

// chatPredictionMetadata copies accepted/rejected prediction tokens.
func chatPredictionMetadata(md *jsjson.Object, usage any) {
	if v := chatPath(usage, "completion_tokens_details", "accepted_prediction_tokens"); v != nil {
		md.Set("acceptedPredictionTokens", v)
	}
	if v := chatPath(usage, "completion_tokens_details", "rejected_prediction_tokens"); v != nil {
		md.Set("rejectedPredictionTokens", v)
	}
}

func (m *ChatModel) sourcePart(annotation any) provider.StreamPart {
	title, _ := chatPath(annotation, "url_citation", "title").(string)
	u, _ := chatPath(annotation, "url_citation", "url").(string)
	return provider.StreamPart{Type: provider.StreamSource, SourceType: "url", ID: m.generateID(), URL: u, Title: title}
}

// DoGenerate implements provider.LanguageModel.
func (m *ChatModel) DoGenerate(ctx context.Context, o provider.CallOptions) (*provider.GenerateResult, error) {
	body, warnings, err := m.getArgs(o, false)
	if err != nil {
		return nil, err
	}
	url, r, err := m.post(ctx, o, body)
	if err != nil {
		return nil, err
	}
	var discard json.RawMessage
	raw, err := providerutils.ReadJSONResponse(r.resp, url, body, &discard)
	if err != nil {
		return nil, err
	}
	choices := chatArr(chatGet(raw, "choices"))
	if choices == nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Invalid JSON response", URL: url, RequestBodyValues: body, StatusCode: r.resp.StatusCode,
			ResponseHeaders: r.headers, ResponseBody: jsjson.MarshalString(raw),
			Cause: &provider.TypeValidationError{Value: raw, Cause: errors.New("choices: expected array")},
		}, nil)
	}
	var choice any
	if len(choices) > 0 {
		choice = choices[0]
	}
	msg := chatGet(choice, "message")
	content := []provider.Content{}
	if text, ok := chatGet(msg, "content").(string); ok && text != "" {
		content = append(content, provider.Content{Type: provider.ContentText, Text: text})
	}
	for _, tc := range chatArr(chatGet(msg, "tool_calls")) {
		id, ok := chatGet(tc, "id").(string)
		if !ok {
			id = m.generateID()
		}
		name, _ := chatPath(tc, "function", "name").(string)
		args, _ := chatPath(tc, "function", "arguments").(string)
		content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: name, Input: args})
	}
	for _, a := range chatArr(chatGet(msg, "annotations")) {
		content = append(content, m.sourcePart(a))
	}
	var usage any
	if u := chatGet(raw, "usage"); u != nil {
		usage = chatPick(u, chatUsageSpec)
	}
	md := jsjson.NewObject()
	chatPredictionMetadata(md, usage)
	if lp := chatPath(choice, "logprobs", "content"); lp != nil {
		md.Set("logprobs", chatPick(lp, chatLogprobsSpec))
	}
	fr, _ := chatGet(choice, "finish_reason").(string)
	id, model, ts := chatResponseMetadata(raw)
	return &provider.GenerateResult{
		Content:          content,
		FinishReason:     provider.FinishReason{Unified: chatMapFinishReason(fr), Raw: fr},
		Usage:            chatUsage(usage),
		ProviderMetadata: provider.ProviderMetadata{"openai": md},
		Request:          &provider.RequestInfo{Body: body},
		Response:         &provider.ResponseInfo{ID: id, ModelID: model, Timestamp: ts, Headers: r.headers, Body: raw},
		Warnings:         warnings,
	}, nil
}

// chatChunk classifies a parsed SSE event: a chat chunk, an error chunk
// (returns the stripped error object), or a failed parse.
func chatChunk(ev providerutils.JSONEvent[json.RawMessage]) (value any, errFrame any, err error) {
	if ev.Err != nil {
		return nil, nil, ev.Err
	}
	v := ev.RawValue
	if chatArr(chatGet(v, "choices")) != nil {
		return v, nil, nil
	}
	if data, _, ok := ParseErrorData(v); ok {
		e, _ := data.Get("error")
		return v, e, nil
	}
	return nil, nil, &provider.TypeValidationError{Value: v, Cause: errors.New("Invalid input")}
}

func isChatOutputChunk(v any) bool {
	for _, c := range chatArr(chatGet(v, "choices")) {
		d := chatGet(c, "delta")
		if s, ok := chatGet(d, "content").(string); ok && s != "" {
			return true
		}
		if len(chatArr(chatGet(d, "tool_calls"))) > 0 || len(chatArr(chatGet(d, "annotations"))) > 0 {
			return true
		}
	}
	return false
}

// DoStream implements provider.LanguageModel.
func (m *ChatModel) DoStream(ctx context.Context, o provider.CallOptions) (*provider.StreamResult, error) {
	body, warnings, err := m.getArgs(o, true)
	if err != nil {
		return nil, err
	}
	url, r, err := m.post(ctx, o, body)
	if err != nil {
		return nil, err
	}
	next, stop := iter.Pull(providerutils.ParseJSONEventStream[json.RawMessage](r.resp.Body))
	closeAll := func() {
		stop()
		r.resp.Body.Close()
	}
	// throwIfOpenAIStreamErrorBeforeOutput: look ahead to the first output
	// chunk; an error frame before it fails the call.
	var buffered []providerutils.JSONEvent[json.RawMessage]
	for {
		ev, ok := next()
		if !ok {
			break
		}
		buffered = append(buffered, ev)
		v, errFrame, perr := chatChunk(ev)
		if perr != nil {
			break
		}
		if errFrame != nil {
			closeAll()
			return nil, NewStreamError(errFrame, url, body, r.headers)
		}
		if isChatOutputChunk(v) {
			break
		}
	}

	stream := func(yield func(provider.StreamPart) bool) {
		defer closeAll()
		if !yield(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: warnings}) {
			return
		}
		tracker := newChatToolCallTracker()
		finish := provider.FinishReason{Unified: provider.FinishOther}
		var usage any
		metadataExtracted, activeText := false, false
		md := jsjson.NewObject()

		emit := func(parts ...provider.StreamPart) bool {
			for _, p := range parts {
				if !yield(p) {
					return false
				}
			}
			return true
		}
		// handle returns false to stop (consumer gone or fatal error).
		handle := func(ev providerutils.JSONEvent[json.RawMessage]) bool {
			if o.IncludeRawChunks {
				if !yield(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.RawValue}) {
					return false
				}
			}
			v, errFrame, perr := chatChunk(ev)
			if perr != nil {
				finish = provider.FinishReason{Unified: provider.FinishError}
				return yield(provider.StreamPart{Type: provider.StreamError, Error: perr})
			}
			if errFrame != nil {
				finish = provider.FinishReason{Unified: provider.FinishError}
				return yield(provider.StreamPart{Type: provider.StreamError, Error: errFrame})
			}
			if !metadataExtracted {
				id, model, ts := chatResponseMetadata(v)
				if id != "" || model != "" || ts != nil {
					metadataExtracted = true
					if !yield(provider.StreamPart{Type: provider.StreamResponseMetadata, ID: id, ModelID: model, Timestamp: ts}) {
						return false
					}
				}
			}
			if u := chatGet(v, "usage"); u != nil {
				usage = chatPick(u, chatUsageSpec)
				chatPredictionMetadata(md, usage)
			}
			var choice any
			if cs := chatArr(chatGet(v, "choices")); len(cs) > 0 {
				choice = cs[0]
			}
			if fr, ok := chatGet(choice, "finish_reason").(string); ok {
				finish = provider.FinishReason{Unified: chatMapFinishReason(fr), Raw: fr}
			}
			if lp := chatPath(choice, "logprobs", "content"); lp != nil {
				md.Set("logprobs", chatPick(lp, chatLogprobsSpec))
			}
			delta := chatGet(choice, "delta")
			if delta == nil {
				return true
			}
			if text, ok := chatGet(delta, "content").(string); ok {
				if !activeText {
					activeText = true
					if !yield(provider.StreamPart{Type: provider.StreamTextStart, ID: "0"}) {
						return false
					}
				}
				if !yield(provider.StreamPart{Type: provider.StreamTextDelta, ID: "0", Delta: text}) {
					return false
				}
			}
			for _, tc := range chatArr(chatGet(delta, "tool_calls")) {
				parts, err := tracker.processDelta(tc)
				if err != nil {
					// TS errors the whole stream here; Go reports it as an
					// error part and ends the stream.
					yield(provider.StreamPart{Type: provider.StreamError, Error: err})
					return false
				}
				if !emit(parts...) {
					return false
				}
			}
			for _, a := range chatArr(chatGet(delta, "annotations")) {
				if !yield(m.sourcePart(a)) {
					return false
				}
			}
			return true
		}
		for _, ev := range buffered {
			if !handle(ev) {
				return
			}
		}
		buffered = nil
		for {
			ev, ok := next()
			if !ok {
				break
			}
			if !handle(ev) {
				return
			}
		}
		if activeText {
			if !yield(provider.StreamPart{Type: provider.StreamTextEnd, ID: "0"}) {
				return
			}
		}
		if !emit(tracker.flush()...) {
			return
		}
		u := chatUsage(usage)
		yield(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &finish, Usage: &u, ProviderMetadata: provider.ProviderMetadata{"openai": md}})
	}
	return &provider.StreamResult{
		Stream:   stream,
		Request:  &provider.RequestInfo{Body: body},
		Response: &provider.ResponseInfo{Headers: r.headers},
	}, nil
}
