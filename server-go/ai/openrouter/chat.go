package openrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// ChatModel is OpenRouterChatLanguageModel.
type ChatModel struct {
	modelID  string
	settings ChatSettings
	p        *Provider
}

var _ provider.LanguageModel = (*ChatModel)(nil)

// Provider implements provider.LanguageModel.
func (m *ChatModel) Provider() string { return "openrouter" }

// ModelID implements provider.LanguageModel.
func (m *ChatModel) ModelID() string { return m.modelID }

var supportedURLs = map[string][]*regexp.Regexp{
	"image/*": {
		regexp.MustCompile(`^data:image/[a-zA-Z]+;base64,`),
		regexp.MustCompile(`(?i)^https?://.+\.(jpg|jpeg|png|gif|webp)(?:[?#].*)?$`),
	},
	"application/*": {regexp.MustCompile(`^data:application/`), regexp.MustCompile(`^https?://.+$`)},
}

// SupportedURLs implements provider.LanguageModel.
func (m *ChatModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return supportedURLs
}

func orAny(v any) any {
	if v == nil {
		return jsjson.Undefined
	}
	return v
}

func firstF(a, b *float64) any {
	if a != nil {
		return *a
	}
	return providerutils.OrUndef(b)
}

func camelToSnake(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *ChatModel) getArgs(opts provider.CallOptions) (*jsjson.Object, error) {
	s := m.settings
	var logprobs, topLogprobs any = jsjson.Undefined, jsjson.Undefined
	switch lp := s.Logprobs.(type) {
	case bool:
		if lp {
			logprobs, topLogprobs = true, 0
		}
	case float64:
		logprobs, topLogprobs = true, lp
	}
	var models any = jsjson.Undefined
	if s.Models != nil {
		models = s.Models
	}
	var maxTokens any = providerutils.OrUndef(opts.MaxOutputTokens)
	if opts.MaxOutputTokens == nil {
		maxTokens = providerutils.OrUndef(s.MaxTokens)
	}
	var rf any = jsjson.Undefined
	if r := opts.ResponseFormat; r != nil && r.Type == "json" {
		if r.Schema != nil {
			strict := true
			if s.StructuredOutputsStrict != nil {
				strict = *s.StructuredOutputsStrict
			}
			name := r.Name
			if name == "" {
				name = "response"
			}
			js := jsjson.Obj("schema", r.Schema, "strict", strict, "name", name)
			if r.Description != "" {
				js.Set("description", r.Description)
			}
			rf = jsjson.Obj("type", "json_schema", "json_schema", js)
		} else {
			rf = jsjson.Obj("type", "json_object")
		}
	}
	var stop any = jsjson.Undefined
	if opts.StopSequences != nil {
		stop = opts.StopSequences
	}
	msgs, err := convertMessages(opts.Prompt)
	if err != nil {
		return nil, err
	}
	args := providerutils.ObjU(
		"model", m.modelID,
		"models", models,
		"logit_bias", orAny(s.LogitBias),
		"logprobs", logprobs,
		"top_logprobs", topLogprobs,
		"user", providerutils.OrUndef(s.User),
		"parallel_tool_calls", providerutils.OrUndef(s.ParallelToolCalls),
		"max_tokens", maxTokens,
		"temperature", firstF(opts.Temperature, s.Temperature),
		"top_p", firstF(opts.TopP, s.TopP),
		"frequency_penalty", firstF(opts.FrequencyPenalty, s.FrequencyPenalty),
		"presence_penalty", firstF(opts.PresencePenalty, s.PresencePenalty),
		"seed", providerutils.OrUndef(opts.Seed),
		"stop", stop,
		"response_format", rf,
		"top_k", firstF(opts.TopK, s.TopK),
		"messages", msgs,
		"include_reasoning", providerutils.OrUndef(s.IncludeReasoning),
		"reasoning", orAny(s.Reasoning),
		"usage", orAny(s.Usage),
		"plugins", orAny(s.Plugins),
		"web_search_options", orAny(s.WebSearchOptions),
		"provider", orAny(s.Provider),
		"debug", orAny(s.Debug),
		"cache_control", orAny(s.CacheControl),
	)
	providerutils.Spread(args, m.p.s.ExtraBody)
	providerutils.Spread(args, s.ExtraBody)
	if len(opts.Tools) > 0 {
		tools := []any{}
		for _, t := range opts.Tools {
			switch t.Type {
			case "function":
				var desc any = jsjson.Undefined
				if t.Description != nil {
					desc = *t.Description
				}
				var params any = jsjson.Undefined
				if t.InputSchema != nil {
					params = t.InputSchema
				}
				o := jsjson.Obj("type", "function", "function", providerutils.ObjU("name", t.Name, "description", desc, "parameters", params))
				if e := get(t.ProviderOptions.Get("openrouter"), "eager_input_streaming"); !isNullish(e) {
					o.Set("eager_input_streaming", e)
				}
				tools = append(tools, o)
			case "provider":
				parts := strings.Split(t.ID, ".")
				name := ""
				if len(parts) > 1 {
					name = parts[1]
				} else {
					name = "undefined"
				}
				o := jsjson.Obj("type", parts[0]+":"+name)
				if t.Args != nil {
					for _, k := range t.Args.Keys() {
						v, _ := t.Args.Get(k)
						if !jsjson.IsUndefined(v) {
							o.Set(camelToSnake(k), v)
						}
					}
				}
				tools = append(tools, o)
			}
		}
		var choice any = jsjson.Undefined
		if tc := opts.ToolChoice; tc != nil {
			switch tc.Type {
			case "auto", "none", "required":
				choice = tc.Type
			case "tool":
				choice = jsjson.Obj("type", "function", "function", jsjson.Obj("name", tc.ToolName))
			default:
				return nil, provider.InvalidArgumentError("toolChoice", "Invalid tool choice type: "+jsjson.MarshalString(tc))
			}
		}
		args.Set("tools", tools)
		args.Set("tool_choice", choice)
	}
	return args, nil
}

// callArgs adds providerOptions.openrouter (minus cacheControl, which becomes
// cache_control unless that key is given explicitly).
func (m *ChatModel) callArgs(opts provider.CallOptions) (*jsjson.Object, error) {
	args, err := m.getArgs(opts)
	if err != nil {
		return nil, err
	}
	or := opts.ProviderOptions.Get("openrouter")
	if or == nil {
		return args, nil
	}
	var cc any = jsjson.Undefined
	for _, k := range or.Keys() {
		v, _ := or.Get(k)
		if k == "cacheControl" {
			cc = v
			continue
		}
		args.Set(k, v)
	}
	if !isNullish(cc) && !or.Has("cache_control") {
		args.Set("cache_control", cc)
	}
	return args, nil
}

// ---- errors ----

func extractRawMessage(raw any) (string, bool) {
	if s, ok := raw.(string); ok {
		if v, err := jsjson.DecodeString(s); err == nil {
			switch v.(type) {
			case *jsjson.Object, []any:
				return extractRawMessage(v)
			}
		}
		return s, true
	}
	o, ok := raw.(*jsjson.Object)
	if !ok || o == nil {
		// Arrays are objects in JS but have none of the fields.
		return "", false
	}
	for _, f := range []string{"message", "error", "detail", "details", "msg"} {
		v := get(o, f)
		if s, ok := v.(string); ok && s != "" {
			return s, true
		}
		if _, ok := v.(*jsjson.Object); ok {
			if n, ok := extractRawMessage(v); ok && n != "" {
				return n, true
			}
		}
	}
	return "", false
}

// parseErrorBody applies OpenRouterErrorResponseSchema and extractErrorMessage.
func parseErrorBody(v any) (*jsjson.Object, string, bool) {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil, "", false
	}
	e, ok := get(o, "error").(*jsjson.Object)
	if !ok || e == nil {
		return nil, "", false
	}
	msg, ok := get(e, "message").(string)
	if !ok {
		return nil, "", false
	}
	code := get(e, "code")
	switch code.(type) {
	case string, float64, nil:
	default:
		if !jsjson.IsUndefined(code) {
			return nil, "", false
		}
	}
	typ := get(e, "type")
	switch typ.(type) {
	case string, nil:
	default:
		if !jsjson.IsUndefined(typ) {
			return nil, "", false
		}
	}
	def := func(x any) any {
		if jsjson.IsUndefined(x) {
			return nil
		}
		return x
	}
	ne := jsjson.Obj("code", def(code), "message", msg, "type", def(typ), "param", def(get(e, "param")))
	providerutils.Spread(ne, e)
	no := o.Clone()
	no.Set("error", ne)
	text := msg
	if md := get(e, "metadata"); truthy(md) {
		parts := []string{}
		if pn, ok := get(md, "provider_name").(string); ok && pn != "" {
			parts = append(parts, "["+pn+"]")
		}
		if rm, ok := extractRawMessage(get(md, "raw")); ok && rm != "" && rm != msg {
			parts = append(parts, rm)
		} else {
			parts = append(parts, msg)
		}
		text = strings.Join(parts, " ")
	}
	return no, text, true
}

var errorHandler = providerutils.JSONErrorHandler(func(body []byte) (any, string, bool) {
	v, err := jsjson.Decode(body)
	if err != nil {
		return nil, "", false
	}
	return parseErrorBody(v)
}, nil)

func (m *ChatModel) post(ctx context.Context, opts provider.CallOptions, body *jsjson.Object) (*http.Response, map[string]string, string, error) {
	h, err := m.p.headers()
	if err != nil {
		return nil, nil, "", err
	}
	url := m.p.baseURL + "/chat/completions"
	resp, headers, err := providerutils.PostJSONVersioned(ctx, providerutils.PostJSONOptions{
		URL: url, Headers: providerutils.CombineHeaders(h, opts.Headers), Body: body, Fetch: m.p.s.Fetch, OnError: errorHandler,
	}, providerUtilsVersion)
	return resp, headers, url, err
}

// ---- usage / finish ----

func num(v any) (float64, bool) { f, ok := v.(float64); return f, ok }

func intOr(v any, def int) int {
	if f, ok := num(v); ok {
		return int(f)
	}
	return def
}

func computeTokenUsage(u any) provider.Usage {
	prompt := intOr(get(u, "prompt_tokens"), 0)
	completion := intOr(get(u, "completion_tokens"), 0)
	cacheRead := intOr(get(get(u, "prompt_tokens_details"), "cached_tokens"), 0)
	reasoning := intOr(get(get(u, "completion_tokens_details"), "reasoning_tokens"), 0)
	usage := provider.Usage{
		InputTokens:  provider.InputTokens{Total: provider.Int(prompt), NoCache: provider.Int(prompt - cacheRead), CacheRead: provider.Int(cacheRead)},
		OutputTokens: provider.OutputTokens{Total: provider.Int(completion), Text: provider.Int(completion - reasoning), Reasoning: provider.Int(reasoning)},
		Raw:          u,
	}
	if f, ok := num(get(get(u, "prompt_tokens_details"), "cache_write_tokens")); ok {
		usage.InputTokens.CacheWrite = provider.Int(int(f))
	}
	return usage
}

func mapFinish(raw any) provider.FinishReason {
	r, _ := raw.(string)
	u := provider.FinishOther
	switch r {
	case "stop":
		u = provider.FinishStop
	case "length":
		u = provider.FinishLength
	case "content_filter":
		u = provider.FinishContentFilter
	case "function_call", "tool_calls":
		u = provider.FinishToolCalls
	}
	return provider.FinishReason{Unified: u, Raw: r}
}

func hasEncrypted(details []*jsjson.Object) bool {
	for _, d := range details {
		if get(d, "type") == detailEncrypted && truthy(get(d, "data")) {
			return true
		}
	}
	return false
}

// imageParts parses ImageResponseArraySchema entries into file parts.
func imageParts(v any) []provider.StreamPart {
	arr, _ := v.([]any)
	var out []provider.StreamPart
	for _, im := range arr {
		if get(im, "type") != "image_url" {
			continue
		}
		u, ok := get(get(im, "image_url"), "url").(string)
		if !ok {
			continue
		}
		out = append(out, provider.StreamPart{Type: provider.StreamFile, MediaType: getMediaType(u, "image/jpeg"),
			Data: &provider.FileData{Type: "data", Data: getBase64(u)}})
	}
	return out
}

func citation(a any) provider.StreamPart {
	c := get(a, "url_citation")
	u, _ := get(c, "url").(string)
	title, _ := nn(get(c, "title"), "").(string)
	return provider.StreamPart{Type: provider.StreamSource, SourceType: "url", ID: u, URL: u, Title: title,
		ProviderMetadata: provider.ProviderMetadata{"openrouter": jsjson.Obj(
			"content", nn(get(c, "content"), ""), "startIndex", nn(get(c, "start_index"), 0.0), "endIndex", nn(get(c, "end_index"), 0.0))}}
}

func detailsAny(d []*jsjson.Object) []any {
	out := make([]any, len(d))
	for i, x := range d {
		out[i] = x
	}
	return out
}

// ---- generate ----

// DoGenerate implements provider.LanguageModel.
func (m *ChatModel) DoGenerate(ctx context.Context, opts provider.CallOptions) (*provider.GenerateResult, error) {
	args, err := m.callArgs(opts)
	if err != nil {
		return nil, err
	}
	resp, headers, url, err := m.post(ctx, opts, args)
	if err != nil {
		return nil, err
	}
	var discard json.RawMessage
	raw, err := providerutils.ReadJSONResponse(resp, url, args, &discard)
	if err != nil {
		return nil, err
	}
	if o, _ := raw.(*jsjson.Object); o != nil && o.Has("error") {
		if data, _, ok := parseErrorBody(raw); ok {
			e := get(data, "error").(*jsjson.Object)
			return nil, provider.NewAPICallError(provider.APICallError{
				Message: e.GetString("message"), URL: url, RequestBodyValues: args, StatusCode: 200,
				ResponseHeaders: headers, Data: e,
			}, nil)
		}
	}
	choices, _ := get(raw, "choices").([]any)
	if len(choices) == 0 {
		return nil, provider.NewError("AI_NoContentGeneratedError", "No choice in response", nil)
	}
	choice := choices[0]
	msg := get(choice, "message")
	usageRaw := get(raw, "usage")
	var usage provider.Usage
	if !isNullish(usageRaw) {
		usage = computeTokenUsage(usageRaw)
	} else {
		usage = provider.Usage{InputTokens: provider.InputTokens{Total: provider.Int(0)}, OutputTokens: provider.OutputTokens{Total: provider.Int(0)}}
	}
	details, _ := parseDetailArray(get(msg, "reasoning_details"))
	if details == nil {
		details = []*jsjson.Object{}
	}
	content := []provider.Content{}
	if len(details) > 0 {
		for _, d := range details {
			var t any
			switch get(d, "type") {
			case detailText:
				t = get(d, "text")
			case detailSummary:
				t = get(d, "summary")
			}
			if s, ok := t.(string); ok && s != "" {
				content = append(content, provider.Content{Type: provider.ContentReasoning, Text: s,
					ProviderMetadata: provider.ProviderMetadata{"openrouter": jsjson.Obj("reasoning_details", []any{d})}})
			}
		}
	} else if r, ok := get(msg, "reasoning").(string); ok && r != "" {
		content = append(content, provider.Content{Type: provider.ContentReasoning, Text: r})
	}
	if t, ok := get(msg, "content").(string); ok && t != "" {
		content = append(content, provider.Content{Type: provider.ContentText, Text: t})
	}
	toolCalls, _ := get(msg, "tool_calls").([]any)
	seen := map[string]bool{}
	for i, tc := range toolCalls {
		id, _ := get(tc, "id").(string)
		if id == "" || seen[id] {
			id = m.p.s.GenerateID()
		}
		seen[id] = true
		name, _ := get(get(tc, "function"), "name").(string)
		input, _ := nn(get(get(tc, "function"), "arguments"), "{}").(string)
		c := provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: name, Input: input}
		if i == 0 {
			c.ProviderMetadata = provider.ProviderMetadata{"openrouter": jsjson.Obj("reasoning_details", detailsAny(details))}
		}
		content = append(content, c)
	}
	content = append(content, imageParts(get(msg, "images"))...)
	annotations, _ := get(msg, "annotations").([]any)
	var fileAnn []any
	for _, a := range annotations {
		switch get(a, "type") {
		case "url_citation":
			content = append(content, citation(a))
		case "file":
			if fa, ok := parseFileAnnotation(a); ok {
				fileAnn = append(fileAnn, fa)
			}
		}
	}
	finishRaw := get(choice, "finish_reason")
	var finish provider.FinishReason
	if len(toolCalls) > 0 && hasEncrypted(details) && finishRaw == "stop" {
		finish = provider.FinishReason{Unified: provider.FinishToolCalls, Raw: "stop"}
	} else {
		finish = mapFinish(finishRaw)
	}
	if len(toolCalls) > 0 && finish.Unified == provider.FinishOther {
		finish.Unified = provider.FinishToolCalls
	}
	in, out := 0, 0
	if usage.InputTokens.Total != nil {
		in = *usage.InputTokens.Total
	}
	if usage.OutputTokens.Total != nil {
		out = *usage.OutputTokens.Total
	}
	ou := jsjson.Obj("promptTokens", in)
	if f, ok := num(get(get(usageRaw, "prompt_tokens_details"), "cached_tokens")); ok {
		ou.Set("promptTokensDetails", jsjson.Obj("cachedTokens", f))
	}
	ou.Set("completionTokens", out)
	if f, ok := num(get(get(usageRaw, "completion_tokens_details"), "reasoning_tokens")); ok {
		ou.Set("completionTokensDetails", jsjson.Obj("reasoningTokens", f))
	}
	ou.Set("totalTokens", in+out)
	if f, ok := num(get(usageRaw, "cost")); ok {
		ou.Set("cost", f)
	}
	if f, ok := num(get(get(usageRaw, "cost_details"), "upstream_inference_cost")); ok {
		ou.Set("costDetails", jsjson.Obj("upstreamInferenceCost", f))
	}
	md := jsjson.Obj("provider", nn(get(raw, "provider"), ""), "reasoning_details", detailsAny(details))
	if len(fileAnn) > 0 {
		md.Set("annotations", fileAnn)
	}
	md.Set("usage", ou)
	id, _ := get(raw, "id").(string)
	model, _ := get(raw, "model").(string)
	return &provider.GenerateResult{
		Content:          content,
		FinishReason:     finish,
		Usage:            usage,
		ProviderMetadata: provider.ProviderMetadata{"openrouter": md},
		Request:          &provider.RequestInfo{Body: args},
		Response:         &provider.ResponseInfo{ID: id, ModelID: model, Headers: headers, Body: raw},
		Warnings:         []provider.Warning{},
	}, nil
}

// ---- stream ----

// liveDetails is the accumulated reasoning_details array the TS stream shares
// by reference between reasoning-end, the first tool-call and finish: it
// serialises its contents at marshal time.
type liveDetails struct{ items []*jsjson.Object }

func (l *liveDetails) MarshalJSON() ([]byte, error) {
	return jsjson.Marshal(detailsAny(l.items))
}

type streamToolCall struct {
	id, name, args string
	inputStarted   bool
	sent           bool
}

// DoStream implements provider.LanguageModel.
func (m *ChatModel) DoStream(ctx context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	args, err := m.callArgs(opts)
	if err != nil {
		return nil, err
	}
	body := args.Clone()
	body.Set("stream", true)
	if m.p.s.Compatibility == "strict" {
		body.Set("stream_options", jsjson.Obj("include_usage", true))
	} else {
		body.Set("stream_options", jsjson.Undefined)
	}
	resp, headers, _, err := m.post(ctx, opts, body)
	if err != nil {
		return nil, err
	}
	gen := m.p.s.GenerateID
	seq := func(yield func(provider.StreamPart) bool) {
		defer resp.Body.Close()
		var buf []provider.StreamPart
		emit := func(p provider.StreamPart) { buf = append(buf, p) }
		drain := func() bool {
			for _, p := range buf {
				if !yield(p) {
					return false
				}
			}
			buf = buf[:0]
			return true
		}
		var toolCalls []*streamToolCall
		seenIDs := map[string]bool{}
		finish := provider.FinishReason{Unified: provider.FinishOther}
		usage := provider.Usage{}
		orUsage := jsjson.NewObject()
		var rawUsage any
		live := &liveDetails{}
		attached := false
		var fileAnn []any
		textStarted, reasoningStarted := false, false
		textID, reasoningID, responseID := "", "", ""
		var prov any = jsjson.Undefined
		liveMeta := func() provider.ProviderMetadata {
			return provider.ProviderMetadata{"openrouter": jsjson.Obj("reasoning_details", live)}
		}
		toolCallMeta := func() provider.ProviderMetadata {
			if attached {
				return nil
			}
			attached = true
			return liveMeta()
		}
		emitToolCall := func(tc *streamToolCall, input string) {
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.id})
			emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: tc.id, ToolName: tc.name, Input: input, ProviderMetadata: toolCallMeta()})
			tc.sent = true
		}
		emitReasoning := func(text string) {
			if !reasoningStarted {
				reasoningID = gen()
				emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: reasoningID})
				reasoningStarted = true
			}
			emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: reasoningID, Delta: text})
		}
		emit(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: []provider.Warning{}})
		for ev := range providerutils.ParseJSONEventStream[json.RawMessage](resp.Body) {
			if opts.IncludeRawChunks {
				emit(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.RawValue})
			}
			if ev.Err != nil {
				finish = provider.FinishReason{Unified: provider.FinishError}
				emit(provider.StreamPart{Type: provider.StreamError, Error: ev.Err})
				if !drain() {
					return
				}
				continue
			}
			v := ev.RawValue
			if o, _ := v.(*jsjson.Object); o != nil && o.Has("error") {
				e := get(v, "error")
				if _, ok := get(v, "choices").([]any); !ok {
					if data, _, ok := parseErrorBody(v); ok {
						e = get(data, "error")
					}
				}
				finish = provider.FinishReason{Unified: provider.FinishError}
				emit(provider.StreamPart{Type: provider.StreamError, Error: e})
				if !drain() {
					return
				}
				continue
			}
			if p, ok := get(v, "provider").(string); ok && p != "" {
				prov = p
			}
			if id, ok := get(v, "id").(string); ok && id != "" {
				responseID = id
				emit(provider.StreamPart{Type: provider.StreamResponseMetadata, ID: id})
			}
			if model, ok := get(v, "model").(string); ok && model != "" {
				emit(provider.StreamPart{Type: provider.StreamResponseMetadata, ModelID: model})
			}
			if u := get(v, "usage"); !isNullish(u) {
				usage = computeTokenUsage(u)
				usage.Raw = nil
				rawUsage = u
				orUsage.Set("promptTokens", float64(intOr(get(u, "prompt_tokens"), 0)))
				if d := get(u, "prompt_tokens_details"); truthy(d) {
					orUsage.Set("promptTokensDetails", jsjson.Obj("cachedTokens", nn(get(d, "cached_tokens"), 0.0)))
				}
				orUsage.Set("completionTokens", float64(intOr(get(u, "completion_tokens"), 0)))
				if d := get(u, "completion_tokens_details"); truthy(d) {
					orUsage.Set("completionTokensDetails", jsjson.Obj("reasoningTokens", nn(get(d, "reasoning_tokens"), 0.0)))
				}
				if c := get(u, "cost"); !isNullish(c) {
					orUsage.Set("cost", c)
				}
				orUsage.Set("totalTokens", get(u, "total_tokens"))
				if c := get(get(u, "cost_details"), "upstream_inference_cost"); !isNullish(c) {
					orUsage.Set("costDetails", jsjson.Obj("upstreamInferenceCost", c))
				}
			}
			choices, _ := get(v, "choices").([]any)
			if len(choices) == 0 {
				if !drain() {
					return
				}
				continue
			}
			choice := choices[0]
			if fr := get(choice, "finish_reason"); !isNullish(fr) {
				finish = mapFinish(fr)
			}
			delta := get(choice, "delta")
			if isNullish(delta) {
				if !drain() {
					return
				}
				continue
			}
			details, _ := parseDetailArray(get(delta, "reasoning_details"))
			if len(details) > 0 {
				for _, d := range details {
					if get(d, "type") == detailText {
						if n := len(live.items); n > 0 && get(live.items[n-1], "type") == detailText {
							last := live.items[n-1]
							a, _ := nn(orFalsy(get(last, "text")), "").(string)
							b, _ := nn(orFalsy(get(d, "text")), "").(string)
							last.Set("text", a+b)
							last.Set("signature", jsOr(get(last, "signature"), get(d, "signature")))
							last.Set("format", jsOr(get(last, "format"), get(d, "format")))
						} else {
							live.items = append(live.items, d.Clone())
						}
					} else {
						live.items = append(live.items, d)
					}
				}
				if !textStarted {
					for _, d := range details {
						switch get(d, "type") {
						case detailText:
							t, _ := get(d, "text").(string)
							emitReasoning(t)
						case detailSummary:
							if s, _ := get(d, "summary").(string); s != "" {
								emitReasoning(s)
							}
						}
					}
				}
			} else if r, ok := get(delta, "reasoning").(string); ok && r != "" && !textStarted {
				emitReasoning(r)
			}
			if c, ok := get(delta, "content").(string); ok && c != "" {
				if reasoningStarted && !textStarted {
					emit(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: reasoningID, ProviderMetadata: liveMeta()})
					reasoningStarted = false
				}
				if !textStarted {
					textID = responseID
					if textID == "" {
						textID = gen()
					}
					emit(provider.StreamPart{Type: provider.StreamTextStart, ID: textID})
					textStarted = true
				}
				emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: textID, Delta: c})
			}
			anns, _ := get(delta, "annotations").([]any)
			for _, a := range anns {
				switch get(a, "type") {
				case "url_citation":
					emit(citation(a))
				case "file":
					if fa, ok := parseFileAnnotation(a); ok {
						fileAnn = append(fileAnn, fa)
					}
				}
			}
			tcs, _ := get(delta, "tool_calls").([]any)
			for _, d := range tcs {
				index := len(toolCalls) - 1
				if f, ok := num(get(d, "index")); ok {
					index = int(f)
				}
				fn := get(d, "function")
				if index < 0 || index >= len(toolCalls) || toolCalls[index] == nil {
					name, ok := get(fn, "name").(string)
					if get(d, "type") != "function" || !ok {
						msg := "Expected 'function' type."
						if get(d, "type") == "function" {
							msg = "Expected 'function.name' to be a string."
						}
						// TS throws here, which errors the stream.
						emit(provider.StreamPart{Type: provider.StreamError, Error: provider.NewInvalidResponseDataError(d, msg)})
						drain()
						return
					}
					id, _ := get(d, "id").(string)
					if id == "" || seenIDs[id] {
						id = gen()
					}
					seenIDs[id] = true
					a, _ := nn(get(fn, "arguments"), "").(string)
					tc := &streamToolCall{id: id, name: name, args: a}
					if index < 0 {
						index = 0
					}
					for len(toolCalls) <= index {
						toolCalls = append(toolCalls, nil)
					}
					toolCalls[index] = tc
					if providerutils.IsParsableJSON(tc.args) {
						tc.inputStarted = true
						emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: tc.id, ToolName: tc.name})
						emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: tc.args})
						emitToolCall(tc, tc.args)
					}
					continue
				}
				tc := toolCalls[index]
				if !tc.inputStarted {
					tc.inputStarted = true
					emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: tc.id, ToolName: tc.name})
					if tc.args != "" {
						emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: tc.args})
					}
				}
				a, _ := get(fn, "arguments").(string)
				tc.args += a
				emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: a})
				if !tc.sent && providerutils.IsParsableJSON(tc.args) {
					emitToolCall(tc, tc.args)
				}
			}
			for _, p := range imageParts(get(delta, "images")) {
				emit(p)
			}
			if !drain() {
				return
			}
		}
		hasToolCalls := len(toolCalls) > 0
		if hasToolCalls && hasEncrypted(live.items) && finish.Unified == provider.FinishStop {
			finish.Unified = provider.FinishToolCalls
		}
		if hasToolCalls && finish.Unified == provider.FinishOther {
			finish.Unified = provider.FinishToolCalls
		}
		if finish.Unified == provider.FinishToolCalls {
			for _, tc := range toolCalls {
				if tc == nil || tc.sent {
					continue
				}
				input := tc.args
				if !providerutils.IsParsableJSON(input) {
					input = "{}"
				}
				if !tc.inputStarted {
					emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: tc.id, ToolName: tc.name})
					emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: input})
				}
				emitToolCall(tc, input)
			}
		}
		if reasoningStarted {
			emit(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: reasoningID, ProviderMetadata: liveMeta()})
		}
		if textStarted {
			emit(provider.StreamPart{Type: provider.StreamTextEnd, ID: textID})
		}
		md := jsjson.Obj("usage", orUsage)
		if !jsjson.IsUndefined(prov) {
			md.Set("provider", prov)
		}
		md.Set("reasoning_details", live)
		if len(fileAnn) > 0 {
			md.Set("annotations", fileAnn)
		}
		if usage.InputTokens.Total == nil && orUsage.Has("promptTokens") {
			usage.InputTokens.Total = provider.Int(intOr(get(orUsage, "promptTokens"), 0))
		}
		if usage.OutputTokens.Total == nil && orUsage.Has("completionTokens") {
			usage.OutputTokens.Total = provider.Int(intOr(get(orUsage, "completionTokens"), 0))
		}
		usage.Raw = rawUsage
		emit(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &finish, Usage: &usage,
			ProviderMetadata: provider.ProviderMetadata{"openrouter": md}})
		drain()
	}
	return &provider.StreamResult{Stream: seq, Request: &provider.RequestInfo{Body: body}, Response: &provider.ResponseInfo{Headers: headers}}, nil
}

// jsOr is `a || b`.
func jsOr(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}

// orFalsy maps falsy values to Undefined (for `x || ""`).
func orFalsy(v any) any {
	if truthy(v) {
		return v
	}
	return jsjson.Undefined
}
