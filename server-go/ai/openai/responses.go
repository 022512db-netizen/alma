package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// responsesTopLogprobsMax is TOP_LOGPROBS_MAX.
const responsesTopLogprobsMax = 20

// ResponsesModel ports OpenAIResponsesLanguageModel. Declaring a
// provider-defined tool (web_search, computer, ...) is not ported
// (UnsupportedFunctionality), so toolNameMapping is the identity; every
// hosted output item the API can return without them (web/file/tool search,
// code interpreter, image generation, MCP, computer, shell, local shell,
// apply_patch, custom tools) is mapped in DoGenerate and DoStream as in TS.
type ResponsesModel struct {
	modelID string
	cfg     Config
}

// NewResponsesModel returns the Responses API model.
func NewResponsesModel(modelID string, cfg Config) provider.LanguageModel {
	return &ResponsesModel{modelID: modelID, cfg: cfg}
}

func (m *ResponsesModel) Provider() string { return m.cfg.Provider }
func (m *ResponsesModel) ModelID() string  { return m.modelID }

var responsesHTTPURL = regexp.MustCompile(`^https?://.*$`)

func (m *ResponsesModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return map[string][]*regexp.Regexp{
		"image/*":         {responsesHTTPURL},
		"application/pdf": {responsesHTTPURL},
	}
}

func (m *ResponsesModel) generateID() string {
	if m.cfg.GenerateID != nil {
		return m.cfg.GenerateID()
	}
	return providerutils.GenerateID()
}

// responsesArgs is the result of getArgs.
type responsesArgs struct {
	body     *jsjson.Object
	warnings []provider.Warning
	store    any // openaiOptions.store as given (Undefined when absent)
	name     string
}

func unsupported(feature, details string) provider.Warning {
	return provider.Warning{Type: "unsupported", Feature: feature, Details: details}
}

func (m *ResponsesModel) getArgs(o provider.CallOptions) (*responsesArgs, error) {
	var warnings []provider.Warning
	caps := chatModelCapabilities(m.modelID)
	if o.TopK != nil {
		warnings = append(warnings, unsupported("topK", ""))
	}
	if o.Seed != nil {
		warnings = append(warnings, unsupported("seed", ""))
	}
	if o.PresencePenalty != nil {
		warnings = append(warnings, unsupported("presencePenalty", ""))
	}
	if o.FrequencyPenalty != nil {
		warnings = append(warnings, unsupported("frequencyPenalty", ""))
	}
	if o.StopSequences != nil {
		warnings = append(warnings, unsupported("stopSequences", ""))
	}
	name := "openai"
	if strings.Contains(m.cfg.Provider, "azure") {
		name = "azure"
	}
	opts, err := parseResponsesOptions(o.ProviderOptions, name)
	if err != nil {
		return nil, err
	}
	if opts == nil && name != "openai" {
		if opts, err = parseResponsesOptions(o.ProviderOptions, "openai"); err != nil {
			return nil, err
		}
	}
	opt := func(k string) any { return oVal(opts, k) }
	notNull := func(k string) bool { return !isNullish(opt(k)) }

	var effort any = jsjson.Undefined
	if notNull("reasoningEffort") {
		effort = opt("reasoningEffort")
	} else if providerutils.IsCustomReasoning(o.Reasoning) {
		effort = o.Reasoning
	}
	var summary any = jsjson.Undefined
	if opts != nil && opts.Has("reasoningSummary") {
		summary = opt("reasoningSummary")
	} else if !isNullish(effort) && effort != "none" {
		summary = "detailed"
	}
	isReasoning := caps.isReasoning
	if b, ok := opt("forceReasoning").(bool); ok {
		isReasoning = b
	}
	if truthy(opt("conversation")) && truthy(opt("previousResponseId")) {
		warnings = append(warnings, unsupported("conversation", "conversation and previousResponseId cannot be used together"))
	}

	allowed, _ := opt("allowedTools").(*jsjson.Object)
	tools, toolChoice, toolWarnings, err := prepareResponsesTools(o.Tools, o.ToolChoice, allowed)
	if err != nil {
		return nil, err
	}

	systemMode := "system"
	if s, ok := opt("systemMessageMode").(string); ok {
		systemMode = s
	} else if isReasoning || caps.isReasoning {
		systemMode = "developer"
	}
	passThrough, _ := opt("passThroughUnsupportedFiles").(bool)
	storeFlag := true
	if b, ok := opt("store").(bool); ok {
		storeFlag = b
	}
	input, inputWarnings, err := convertToResponsesInput(o.Prompt, responsesInputOptions{
		systemMessageMode: systemMode,
		name:              name,
		fileIDPrefixes:    m.cfg.FileIDPrefixes,
		passThrough:       passThrough,
		store:             storeFlag,
		hasConversation:   notNull("conversation"),
		hasPrevResponseID: notNull("previousResponseId"),
	})
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, inputWarnings...)

	strict := any(true)
	if notNull("strictJsonSchema") {
		strict = opt("strictJsonSchema")
	}
	include := opt("include")
	addInclude := func(key string) {
		list, ok := include.([]any)
		if !ok {
			include = []any{key}
			return
		}
		for _, v := range list {
			if v == key {
				return
			}
		}
		include = append(append([]any{}, list...), key)
	}
	var topLogprobs any = jsjson.Undefined
	switch lp := opt("logprobs").(type) {
	case float64:
		topLogprobs = lp
	case bool:
		if lp {
			topLogprobs = float64(responsesTopLogprobsMax)
		}
	}
	if truthy(topLogprobs) {
		addInclude("message.output_text.logprobs")
	}
	store := opt("store")
	if store == false && isReasoning {
		addInclude("reasoning.encrypted_content")
	}

	body := jsjson.NewObject()
	body.Set("model", m.modelID)
	body.Set("input", input)
	body.Set("temperature", providerutils.OrUndef(o.Temperature))
	body.Set("top_p", providerutils.OrUndef(o.TopP))
	body.Set("max_output_tokens", providerutils.OrUndef(o.MaxOutputTokens))
	isJSON := o.ResponseFormat != nil && o.ResponseFormat.Type == "json"
	if isJSON || truthy(opt("textVerbosity")) {
		text := jsjson.NewObject()
		if isJSON {
			rf := o.ResponseFormat
			if rf.Schema != nil {
				rname := rf.Name
				if rname == "" {
					rname = "response"
				}
				f := jsjson.NewObject()
				f.Set("type", "json_schema")
				f.Set("strict", strict)
				f.Set("name", rname)
				f.Set("description", providerutils.StrOrUndef(rf.Description))
				f.Set("schema", rf.Schema)
				text.Set("format", f)
			} else {
				text.Set("format", jsjson.Obj("type", "json_object"))
			}
		}
		if truthy(opt("textVerbosity")) {
			text.Set("verbosity", opt("textVerbosity"))
		}
		body.Set("text", text)
	}
	body.Set("conversation", opt("conversation"))
	body.Set("max_tool_calls", opt("maxToolCalls"))
	body.Set("metadata", opt("metadata"))
	body.Set("parallel_tool_calls", opt("parallelToolCalls"))
	body.Set("previous_response_id", opt("previousResponseId"))
	body.Set("store", store)
	body.Set("user", opt("user"))
	body.Set("instructions", opt("instructions"))
	body.Set("service_tier", opt("serviceTier"))
	body.Set("include", include)
	body.Set("prompt_cache_key", opt("promptCacheKey"))
	body.Set("prompt_cache_options", opt("promptCacheOptions"))
	body.Set("prompt_cache_retention", opt("promptCacheRetention"))
	body.Set("safety_identifier", opt("safetyIdentifier"))
	body.Set("top_logprobs", topLogprobs)
	body.Set("truncation", opt("truncation"))
	if cm, ok := opt("contextManagement").([]any); ok {
		out := make([]any, 0, len(cm))
		for _, c := range cm {
			co, _ := c.(*jsjson.Object)
			e := jsjson.NewObject()
			e.Set("type", oVal(co, "type"))
			e.Set("compact_threshold", oVal(co, "compactThreshold"))
			out = append(out, e)
		}
		body.Set("context_management", out)
	}
	if isReasoning && (!isNullish(effort) || !isNullish(summary) || notNull("reasoningMode") || notNull("reasoningContext")) {
		r := jsjson.NewObject()
		if !isNullish(effort) {
			r.Set("effort", effort)
		}
		if !isNullish(summary) {
			r.Set("summary", summary)
		}
		if notNull("reasoningMode") {
			r.Set("mode", opt("reasoningMode"))
		}
		if notNull("reasoningContext") {
			r.Set("context", opt("reasoningContext"))
		}
		body.Set("reasoning", r)
	}

	if isReasoning {
		if !(effort == "none" && caps.nonReasoningParams) {
			if o.Temperature != nil {
				body.Set("temperature", jsjson.Undefined)
				warnings = append(warnings, unsupported("temperature", "temperature is not supported for reasoning models"))
			}
			if o.TopP != nil {
				body.Set("top_p", jsjson.Undefined)
				warnings = append(warnings, unsupported("topP", "topP is not supported for reasoning models"))
			}
		}
	} else {
		for _, k := range []string{"reasoningEffort", "reasoningSummary", "reasoningMode", "reasoningContext"} {
			if notNull(k) {
				warnings = append(warnings, unsupported(k, k+" is not supported for non-reasoning models"))
			}
		}
	}
	if opt("serviceTier") == "flex" && !caps.flex {
		warnings = append(warnings, unsupported("serviceTier", "flex processing is only available for o3, o4-mini, and gpt-5 models"))
		body.Delete("service_tier")
	}
	if opt("serviceTier") == "priority" && !caps.priority {
		warnings = append(warnings, unsupported("serviceTier", "priority processing is only available for supported models (gpt-4, gpt-5, gpt-5-mini, o3, o4-mini) and requires Enterprise access. gpt-5-nano is not supported"))
		body.Delete("service_tier")
	}
	body.Set("tools", tools)
	body.Set("tool_choice", toolChoice)
	return &responsesArgs{body: body, warnings: append(warnings, toolWarnings...), store: store, name: name}, nil
}

func (m *ResponsesModel) post(ctx context.Context, o provider.CallOptions, body any) (string, *chatHTTPResult, error) {
	url, err := ResolveURL(m.cfg, m.modelID, "/responses")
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

func numPtr(v any) *int {
	if f, ok := v.(float64); ok {
		n := int(f)
		return &n
	}
	return nil
}

// responsesUsage is convertOpenAIResponsesUsage.
func responsesUsage(u any) provider.Usage {
	uo, ok := u.(*jsjson.Object)
	if !ok {
		return provider.Usage{}
	}
	in, _ := oNum(uo, "input_tokens")
	out, _ := oNum(uo, "output_tokens")
	inDetails := oObj(uo, "input_tokens_details")
	outDetails := oObj(uo, "output_tokens_details")
	cached, _ := oNum(inDetails, "cached_tokens")
	cacheWrite := numPtr(oGet(inDetails, "cache_write_tokens"))
	reasoning, _ := oNum(outDetails, "reasoning_tokens")
	cw := 0
	if cacheWrite != nil {
		cw = *cacheWrite
	}
	return provider.Usage{
		InputTokens: provider.InputTokens{
			Total:      provider.Int(int(in)),
			NoCache:    provider.Int(int(in) - int(cached) - cw),
			CacheRead:  provider.Int(int(cached)),
			CacheWrite: cacheWrite,
		},
		OutputTokens: provider.OutputTokens{
			Total:     provider.Int(int(out)),
			Text:      provider.Int(int(out) - int(reasoning)),
			Reasoning: provider.Int(int(reasoning)),
		},
		Raw: uo,
	}
}

// responsesFinishReason is mapOpenAIResponseFinishReason.
func responsesFinishReason(reason any, hasFunctionCall bool) string {
	switch reason {
	case nil, jsjson.Undefined:
		if hasFunctionCall {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	case "max_output_tokens":
		return provider.FinishLength
	case "content_filter":
		return provider.FinishContentFilter
	}
	if hasFunctionCall {
		return provider.FinishToolCalls
	}
	return provider.FinishOther
}

// sourcePart maps an output_text annotation to a source part (nil for an
// unknown annotation type).
func (m *ResponsesModel) sourcePart(a *jsjson.Object, name string) *provider.StreamPart {
	pm := func(kv ...any) provider.ProviderMetadata {
		return provider.ProviderMetadata{name: jsjson.Obj(kv...)}
	}
	switch oStr(a, "type") {
	case "url_citation":
		return &provider.StreamPart{Type: provider.StreamSource, SourceType: "url", ID: m.generateID(), URL: oStr(a, "url"), Title: oStr(a, "title")}
	case "file_citation":
		return &provider.StreamPart{Type: provider.StreamSource, SourceType: "document", ID: m.generateID(), MediaType: "text/plain",
			Title: oStr(a, "filename"), Filename: oStr(a, "filename"),
			ProviderMetadata: pm("type", "file_citation", "fileId", oGet(a, "file_id"), "index", oGet(a, "index"))}
	case "container_file_citation":
		return &provider.StreamPart{Type: provider.StreamSource, SourceType: "document", ID: m.generateID(), MediaType: "text/plain",
			Title: oStr(a, "filename"), Filename: oStr(a, "filename"),
			ProviderMetadata: pm("type", "container_file_citation", "fileId", oGet(a, "file_id"), "containerId", oGet(a, "container_id"))}
	case "file_path":
		return &provider.StreamPart{Type: provider.StreamSource, SourceType: "document", ID: m.generateID(), MediaType: "application/octet-stream",
			Title: oStr(a, "file_id"), Filename: oStr(a, "file_id"),
			ProviderMetadata: pm("type", "file_path", "fileId", oGet(a, "file_id"), "index", oGet(a, "index"))}
	}
	return nil
}

func nullIfNullish(v any) any {
	if isNullish(v) {
		return nil
	}
	return v
}

// responseMetadataObject builds the {responseId, logprobs?, serviceTier?,
// reasoningContext?} provider metadata.
func responseMetadataObject(responseID any, logprobs []any, serviceTier, reasoningContext any) *jsjson.Object {
	md := jsjson.Obj("responseId", responseID)
	if len(logprobs) > 0 {
		md.Set("logprobs", logprobs)
	}
	if s, ok := serviceTier.(string); ok {
		md.Set("serviceTier", s)
	}
	if !isNullish(reasoningContext) {
		md.Set("reasoningContext", reasoningContext)
	}
	return md
}

func secondsToTime(v any) *time.Time {
	f, ok := v.(float64)
	if !ok {
		return nil
	}
	t := time.UnixMilli(int64(f * 1000)).UTC()
	return &t
}

// DoGenerate implements provider.LanguageModel.
func (m *ResponsesModel) DoGenerate(ctx context.Context, o provider.CallOptions) (*provider.GenerateResult, error) {
	a, err := m.getArgs(o)
	if err != nil {
		return nil, err
	}
	body, name := a.body, a.name
	url, r, err := m.post(ctx, o, body)
	if err != nil {
		return nil, err
	}
	defer r.resp.Body.Close()
	data, err := io.ReadAll(r.resp.Body)
	if err != nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Failed to process successful response", Cause: err, StatusCode: r.resp.StatusCode,
			URL: url, ResponseHeaders: r.headers, RequestBodyValues: body,
		}, nil)
	}
	rawText := string(data)
	invalid := func(cause error) error {
		return provider.NewAPICallError(provider.APICallError{
			Message: "Invalid JSON response", Cause: cause, StatusCode: r.resp.StatusCode,
			ResponseHeaders: r.headers, ResponseBody: rawText, URL: url, RequestBodyValues: body,
		}, nil)
	}
	raw, perr := jsjson.Decode(data)
	if perr != nil {
		return nil, invalid(&provider.JSONParseError{Text: rawText, Cause: perr})
	}
	parsed, ok := zParse(zResponse, raw, true)
	if !ok {
		return nil, invalid(&provider.TypeValidationError{Value: raw, Cause: errors.New("Invalid input")})
	}
	resp := parsed.(*jsjson.Object)
	if e := oObj(resp, "error"); e != nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: oStr(e, "message"), URL: url, RequestBodyValues: body, StatusCode: 400,
			ResponseHeaders: r.headers, ResponseBody: rawText,
		}, provider.Bool(false))
	}

	content := []provider.Content{}
	var logprobs []any
	hasFunctionCall := false
	wantLogprobs := truthy(oGet(o.ProviderOptions.Get(name), "logprobs"))
	output, _ := oGet(resp, "output").([]any)
	promptApprovals := approvalMappingFromPrompt(o.Prompt)
	var hostedToolSearchCallIDs []string
	md := func(part *jsjson.Object) provider.ProviderMetadata { return itemMD(name, part) }
	for _, it := range output {
		part := it.(*jsjson.Object)
		switch oStr(part, "type") {
		case "image_generation_call":
			id := oStr(part, "id")
			content = append(content, hostedCall(id, "image_generation", "{}"),
				toolResult(id, "image_generation", jsjson.Obj("result", oVal(part, "result")), nil))
		case "tool_search_call":
			toolCallID := oStr(part, "id")
			if c, ok := oGet(part, "call_id").(string); ok {
				toolCallID = c
			}
			hosted := oStr(part, "execution") == "server"
			if hosted {
				hostedToolSearchCallIDs = append(hostedToolSearchCallIDs, toolCallID)
			}
			c := provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: toolCallID, ToolName: "tool_search",
				Input: toolSearchInput(oVal(part, "arguments"), oVal(part, "call_id")), ProviderMetadata: md(part)}
			if hosted {
				c.ProviderExecuted = boolPtr(true)
			}
			content = append(content, c)
		case "tool_search_output":
			toolCallID := ""
			if c, ok := oGet(part, "call_id").(string); ok {
				toolCallID = c
			} else if len(hostedToolSearchCallIDs) > 0 {
				toolCallID, hostedToolSearchCallIDs = hostedToolSearchCallIDs[0], hostedToolSearchCallIDs[1:]
			} else {
				toolCallID = oStr(part, "id")
			}
			content = append(content, toolResult(toolCallID, "tool_search", jsjson.Obj("tools", oVal(part, "tools")), md(part)))
		case "local_shell_call":
			content = append(content, provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(part, "call_id"),
				ToolName: "local_shell", Input: jsStringify(jsjson.Obj("action", oVal(part, "action"))), ProviderMetadata: md(part)})
		case "shell_call":
			content = append(content, provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(part, "call_id"),
				ToolName: "shell", Input: jsStringify(jsjson.Obj("action", jsjson.Obj("commands", oVal(oObj(part, "action"), "commands")))),
				ProviderMetadata: md(part)})
		case "shell_call_output":
			content = append(content, toolResult(oStr(part, "call_id"), "shell", shellOutputResult(part), nil))
		case "custom_tool_call":
			hasFunctionCall = true
			content = append(content, provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(part, "call_id"),
				ToolName: oStr(part, "name"), Input: jsStringify(oVal(part, "input")), ProviderMetadata: md(part)})
		case "web_search_call":
			id := oStr(part, "id")
			content = append(content, hostedCall(id, "web_search", "{}"),
				toolResult(id, "web_search", mapWebSearchOutput(oGet(part, "action")), nil))
		case "mcp_call":
			toolCallID := oStr(part, "id")
			if ar, ok := oGet(part, "approval_request_id").(string); ok {
				if mapped, ok := promptApprovals[ar]; ok {
					toolCallID = mapped
				}
			}
			toolName := "mcp." + oStr(part, "name")
			c := hostedCall(toolCallID, toolName, oStr(part, "arguments"))
			c.Dynamic = boolPtr(true)
			content = append(content, c, toolResult(toolCallID, toolName, mcpCallResult(part), md(part)))
		case "mcp_list_tools":
		case "mcp_approval_request":
			approvalID := oStr(part, "id")
			if ar, ok := oGet(part, "approval_request_id").(string); ok {
				approvalID = ar
			}
			dummy := m.generateID()
			c := hostedCall(dummy, "mcp."+oStr(part, "name"), oStr(part, "arguments"))
			c.Dynamic = boolPtr(true)
			content = append(content, c,
				provider.StreamPart{Type: provider.StreamToolApprovalRequest, ApprovalID: approvalID, ToolCallID: dummy})
		case "computer_call":
			if oNullish(part, "call_id") {
				id := oStr(part, "id")
				content = append(content, hostedCall(id, "computer_use", ""),
					toolResult(id, "computer_use", jsjson.Obj("type", "computer_use_tool_result", "status", oVal(part, "status")), nil))
				break
			}
			hasFunctionCall = true
			content = append(content, provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(part, "call_id"),
				ToolName: "computer", Input: computerCallInput(part), ProviderMetadata: md(part)})
		case "file_search_call":
			id := oStr(part, "id")
			content = append(content, hostedCall(id, "file_search", "{}"),
				toolResult(id, "file_search", fileSearchResult(part), nil))
		case "code_interpreter_call":
			id := oStr(part, "id")
			content = append(content,
				hostedCall(id, "code_interpreter", jsStringify(jsjson.Obj("code", oVal(part, "code"), "containerId", oVal(part, "container_id")))),
				toolResult(id, "code_interpreter", jsjson.Obj("outputs", oVal(part, "outputs")), nil))
		case "apply_patch_call":
			content = append(content, provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(part, "call_id"),
				ToolName: "apply_patch", Input: applyPatchInput(oVal(part, "call_id"), oVal(part, "operation")), ProviderMetadata: md(part)})
		case "reasoning":
			summary, _ := oGet(part, "summary").([]any)
			if len(summary) == 0 {
				summary = []any{jsjson.Obj("type", "summary_text", "text", "")}
			}
			for _, s := range summary {
				content = append(content, provider.Content{
					Type: provider.ContentReasoning, Text: oStr(s.(*jsjson.Object), "text"),
					ProviderMetadata: provider.ProviderMetadata{name: jsjson.Obj(
						"itemId", oGet(part, "id"),
						"reasoningEncryptedContent", nullIfNullish(oVal(part, "encrypted_content")))},
				})
			}
		case "message":
			cps, _ := oGet(part, "content").([]any)
			for _, c := range cps {
				cp := c.(*jsjson.Object)
				if wantLogprobs && truthy(oGet(cp, "logprobs")) {
					logprobs = append(logprobs, oGet(cp, "logprobs"))
				}
				annotations, _ := oGet(cp, "annotations").([]any)
				md := jsjson.Obj("itemId", oGet(part, "id"))
				if !oNullish(part, "phase") {
					md.Set("phase", oGet(part, "phase"))
				}
				if len(annotations) > 0 {
					md.Set("annotations", annotations)
				}
				content = append(content, provider.Content{Type: provider.ContentText, Text: oStr(cp, "text"),
					ProviderMetadata: provider.ProviderMetadata{name: md}})
				for _, an := range annotations {
					if sp := m.sourcePart(an.(*jsjson.Object), name); sp != nil {
						content = append(content, *sp)
					}
				}
			}
		case "function_call":
			hasFunctionCall = true
			md := jsjson.Obj("itemId", oGet(part, "id"))
			if !oNullish(part, "namespace") {
				md.Set("namespace", oGet(part, "namespace"))
			}
			content = append(content, provider.Content{Type: provider.StreamToolCall,
				ToolCallID: oStr(part, "call_id"), ToolName: oStr(part, "name"), Input: oStr(part, "arguments"),
				ProviderMetadata: provider.ProviderMetadata{name: md}})
		case "compaction":
			content = append(content, provider.Content{Type: provider.StreamCustom, Kind: "openai.compaction",
				ProviderMetadata: provider.ProviderMetadata{name: jsjson.Obj(
					"type", "compaction", "itemId", oGet(part, "id"), "encryptedContent", oGet(part, "encrypted_content"))}})
		}
	}
	reason := oGet(oObj(resp, "incomplete_details"), "reason")
	rawReason, _ := reason.(string)
	return &provider.GenerateResult{
		Content:      content,
		FinishReason: provider.FinishReason{Unified: responsesFinishReason(nullIfNullish(reason), hasFunctionCall), Raw: rawReason},
		Usage:        responsesUsage(oGet(resp, "usage")),
		ProviderMetadata: provider.ProviderMetadata{name: responseMetadataObject(
			oGet(resp, "id"), logprobs, oGet(resp, "service_tier"), oGet(oObj(resp, "reasoning"), "context"))},
		Request: &provider.RequestInfo{Body: body},
		Response: &provider.ResponseInfo{ID: oStr(resp, "id"), Timestamp: secondsToTime(oGet(resp, "created_at")),
			ModelID: oStr(resp, "model"), Headers: r.headers, Body: raw},
		Warnings: a.warnings,
	}, nil
}

// responsesEvent is one parsed SSE payload (ParseResult).
type responsesEvent struct {
	raw   any
	value *jsjson.Object
	err   error
}

func parseResponsesEvent(ev providerutils.JSONEvent[json.RawMessage]) responsesEvent {
	if ev.Err != nil {
		var tv *provider.TypeValidationError
		if !errors.As(ev.Err, &tv) {
			return responsesEvent{raw: ev.RawValue, err: ev.Err}
		}
	}
	v, ok := parseChunk(ev.RawValue)
	if !ok {
		return responsesEvent{raw: ev.RawValue, err: &provider.TypeValidationError{Value: ev.RawValue, Cause: errors.New("Invalid input")}}
	}
	return responsesEvent{raw: ev.RawValue, value: v}
}

func isResponsesOutputChunk(t string) bool {
	return !(t == "response.created" || t == "response.failed" || t == "error" || t == "unknown_chunk")
}

// ongoingToolCall is an entry of doStream's ongoingToolCalls.
type ongoingToolCall struct {
	toolName            string
	toolCallID          string
	containerID         *string // codeInterpreter.containerId
	applyPatch          *applyPatchState
	toolSearchExecution string
}

type applyPatchState struct {
	hasDiff, endEmitted bool
}

const chatCompletionsMismatchMessage = "Received a Chat Completions stream while using the OpenAI Responses API. The default OpenAI provider model uses the Responses API. If your custom baseURL targets a Chat Completions-compatible endpoint, use openai.chat('model-id') or createOpenAI(...).chat('model-id') instead. You can also use @ai-sdk/openai-compatible for OpenAI-compatible providers."

// isChatCompletionChunk is isOpenAIChatCompletionChunk: an object with a
// choices array and no string type.
func isChatCompletionChunk(v any) bool {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return false
	}
	if _, isArr := oGet(o, "choices").([]any); !isArr {
		return false
	}
	_, isStr := oGet(o, "type").(string)
	return !isStr
}

type reasoningState struct {
	encrypted any
	order     []string
	parts     map[string]string // summary index -> active | can-conclude | concluded
}

func (s *reasoningState) set(idx, status string) {
	if _, ok := s.parts[idx]; !ok {
		s.order = append(s.order, idx)
	}
	s.parts[idx] = status
}

// keys returns the summary indices in JS object key order (integer keys
// ascending).
func (s *reasoningState) keys() []string {
	out := append([]string{}, s.order...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			a, _ := strconv.Atoi(out[j-1])
			b, _ := strconv.Atoi(out[j])
			if a <= b {
				break
			}
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

func idxString(v any) string {
	f, _ := v.(float64)
	return jsjson.FormatNumber(f)
}

// DoStream implements provider.LanguageModel.
func (m *ResponsesModel) DoStream(ctx context.Context, o provider.CallOptions) (*provider.StreamResult, error) {
	a, err := m.getArgs(o)
	if err != nil {
		return nil, err
	}
	argsBody, name, warnings := a.body, a.name, a.warnings
	body := argsBody.Clone()
	body.Set("stream", true)
	url, r, err := m.post(ctx, o, body)
	if err != nil {
		return nil, err
	}
	next, stop := iter.Pull(providerutils.ParseJSONEventStream[json.RawMessage](r.resp.Body))
	closeAll := func() {
		stop()
		r.resp.Body.Close()
	}
	// throwIfOpenAIStreamErrorBeforeOutput.
	var buffered []responsesEvent
	for {
		ev, ok := next()
		if !ok {
			break
		}
		pe := parseResponsesEvent(ev)
		buffered = append(buffered, pe)
		if pe.err != nil {
			break
		}
		t := oStr(pe.value, "type")
		if t == "error" || (t == "response.failed" && !oNullish(oObj(pe.value, "response"), "error")) {
			closeAll()
			return nil, NewStreamError(pe.value, url, argsBody, r.headers)
		}
		if isResponsesOutputChunk(t) {
			break
		}
	}

	stream := func(yield func(provider.StreamPart) bool) {
		defer closeAll()
		if !yield(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: warnings}) {
			return
		}
		finish := provider.FinishReason{Unified: provider.FinishOther}
		var usage any
		var logprobs []any
		var responseID any
		var serviceTier, reasoningContext any = jsjson.Undefined, jsjson.Undefined
		ongoingToolCalls := map[string]*ongoingToolCall{} // by output index
		promptApprovals := approvalMappingFromPrompt(o.Prompt)
		streamApprovals := map[string]string{}
		var hostedToolSearchCallIDs []string
		var ongoingAnnotations []any
		var activePhase any
		hasFunctionCall, encounteredStreamError := false, false
		activeReasoning := map[string]*reasoningState{}
		wantLogprobs := truthy(oGet(o.ProviderOptions.Get(name), "logprobs"))
		pm := func(md *jsjson.Object) provider.ProviderMetadata { return provider.ProviderMetadata{name: md} }

		handle := func(ev responsesEvent) bool {
			if o.IncludeRawChunks {
				if !yield(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.raw}) {
					return false
				}
			}
			if ev.err != nil {
				var err error = ev.err
				if isChatCompletionChunk(ev.raw) {
					err = provider.NewAPICallError(provider.APICallError{
						Message:           chatCompletionsMismatchMessage,
						URL:               url,
						RequestBodyValues: argsBody,
						ResponseHeaders:   r.headers,
						ResponseBody:      jsStringify(ev.raw),
						Cause:             ev.err,
						Data:              ev.raw,
					}, provider.Bool(false))
				}
				finish = provider.FinishReason{Unified: provider.FinishError}
				return yield(provider.StreamPart{Type: provider.StreamError, Error: err})
			}
			v := ev.value
			item := oObj(v, "item")
			outIdx := idxString(oGet(v, "output_index"))
			switch oStr(v, "type") {
			case "response.output_item.added":
				switch oStr(item, "type") {
				case "function_call":
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: oStr(item, "name"), toolCallID: oStr(item, "call_id")}
					return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: oStr(item, "call_id"), ToolName: oStr(item, "name")})
				case "custom_tool_call":
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: oStr(item, "name"), toolCallID: oStr(item, "call_id")}
					return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: oStr(item, "call_id"), ToolName: oStr(item, "name")})
				case "web_search_call":
					id := oStr(item, "id")
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "web_search", toolCallID: id}
					return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: "web_search", ProviderExecuted: boolPtr(true)}) &&
						yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: id}) &&
						yield(hostedCall(id, "web_search", "{}"))
				case "computer_call":
					id := oStr(item, "id")
					if c, ok := oGet(item, "call_id").(string); ok {
						id = c
					}
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "computer", toolCallID: id}
					return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: "computer"})
				case "code_interpreter_call":
					id, cid := oStr(item, "id"), oStr(item, "container_id")
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "code_interpreter", toolCallID: id, containerID: &cid}
					return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: "code_interpreter", ProviderExecuted: boolPtr(true)}) &&
						yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: id, Delta: `{"containerId":"` + cid + `","code":"`})
				case "file_search_call":
					return yield(hostedCall(oStr(item, "id"), "file_search", "{}"))
				case "image_generation_call":
					return yield(hostedCall(oStr(item, "id"), "image_generation", "{}"))
				case "tool_search_call":
					id := oStr(item, "id")
					exec := oStr(item, "execution")
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "tool_search", toolCallID: id, toolSearchExecution: exec}
					if exec == "server" {
						return yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: "tool_search", ProviderExecuted: boolPtr(true)})
					}
				case "apply_patch_call":
					callID := oStr(item, "call_id")
					op := oObj(item, "operation")
					isDelete := oStr(op, "type") == "delete_file"
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "apply_patch", toolCallID: callID,
						applyPatch: &applyPatchState{hasDiff: isDelete, endEmitted: isDelete}}
					if !yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: callID, ToolName: "apply_patch"}) {
						return false
					}
					if isDelete {
						return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: callID, Delta: applyPatchInput(callID, op)}) &&
							yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: callID})
					}
					return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: callID,
						Delta: `{"callId":"` + escapeJSONDelta(callID) + `","operation":{"type":"` + escapeJSONDelta(oStr(op, "type")) +
							`","path":"` + escapeJSONDelta(oStr(op, "path")) + `","diff":"`})
				case "shell_call":
					ongoingToolCalls[outIdx] = &ongoingToolCall{toolName: "shell", toolCallID: oStr(item, "call_id")}
				case "message":
					ongoingAnnotations = nil
					activePhase = nullIfNullish(oVal(item, "phase"))
					md := jsjson.Obj("itemId", oGet(item, "id"))
					if activePhase != nil {
						md.Set("phase", activePhase)
					}
					return yield(provider.StreamPart{Type: provider.StreamTextStart, ID: oStr(item, "id"), ProviderMetadata: pm(md)})
				case "reasoning":
					id := oStr(item, "id")
					st := &reasoningState{encrypted: oVal(item, "encrypted_content"), parts: map[string]string{}}
					st.set("0", "active")
					activeReasoning[id] = st
					return yield(provider.StreamPart{Type: provider.StreamReasoningStart, ID: id + ":0",
						ProviderMetadata: pm(jsjson.Obj("itemId", id, "reasoningEncryptedContent", nullIfNullish(st.encrypted)))})
				}
			case "response.output_item.done":
				switch oStr(item, "type") {
				case "message":
					phase := nullIfNullish(oVal(item, "phase"))
					if phase == nil {
						phase = activePhase
					}
					activePhase = nil
					md := jsjson.Obj("itemId", oGet(item, "id"))
					if phase != nil {
						md.Set("phase", phase)
					}
					if len(ongoingAnnotations) > 0 {
						md.Set("annotations", ongoingAnnotations)
					}
					return yield(provider.StreamPart{Type: provider.StreamTextEnd, ID: oStr(item, "id"), ProviderMetadata: pm(md)})
				case "custom_tool_call":
					delete(ongoingToolCalls, outIdx)
					hasFunctionCall = true
					return yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: oStr(item, "call_id")}) &&
						yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(item, "call_id"), ToolName: oStr(item, "name"),
							Input: jsStringify(oVal(item, "input")), ProviderMetadata: itemMD(name, item)})
				case "web_search_call":
					delete(ongoingToolCalls, outIdx)
					return yield(toolResult(oStr(item, "id"), "web_search", mapWebSearchOutput(oGet(item, "action")), nil))
				case "computer_call":
					delete(ongoingToolCalls, outIdx)
					if oNullish(item, "call_id") {
						id := oStr(item, "id")
						return yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: id}) &&
							yield(hostedCall(id, "computer_use", "")) &&
							yield(toolResult(id, "computer_use", jsjson.Obj("type", "computer_use_tool_result", "status", oVal(item, "status")), nil))
					}
					hasFunctionCall = true
					callID := oStr(item, "call_id")
					input := computerCallInput(item)
					return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: callID, Delta: input}) &&
						yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: callID}) &&
						yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: callID, ToolName: "computer", Input: input,
							ProviderMetadata: itemMD(name, item)})
				case "file_search_call":
					delete(ongoingToolCalls, outIdx)
					return yield(toolResult(oStr(item, "id"), "file_search", fileSearchResult(item), nil))
				case "code_interpreter_call":
					delete(ongoingToolCalls, outIdx)
					return yield(toolResult(oStr(item, "id"), "code_interpreter", jsjson.Obj("outputs", oVal(item, "outputs")), nil))
				case "image_generation_call":
					return yield(toolResult(oStr(item, "id"), "image_generation", jsjson.Obj("result", oVal(item, "result")), nil))
				case "tool_search_call":
					tc := ongoingToolCalls[outIdx]
					delete(ongoingToolCalls, outIdx)
					if tc == nil {
						return true
					}
					hosted := oStr(item, "execution") == "server"
					toolCallID := tc.toolCallID
					var callID any
					if !hosted {
						toolCallID = oStr(item, "id")
						if c, ok := oGet(item, "call_id").(string); ok {
							toolCallID = c
						}
						callID = toolCallID
					}
					if hosted {
						hostedToolSearchCallIDs = append(hostedToolSearchCallIDs, toolCallID)
					} else if !yield(provider.StreamPart{Type: provider.StreamToolInputStart, ID: toolCallID, ToolName: tc.toolName}) {
						return false
					}
					c := provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: toolCallID, ToolName: tc.toolName,
						Input: toolSearchInput(oVal(item, "arguments"), callID), ProviderMetadata: itemMD(name, item)}
					if hosted {
						c.ProviderExecuted = boolPtr(true)
					}
					return yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: toolCallID}) && yield(c)
				case "tool_search_output":
					toolCallID := ""
					if c, ok := oGet(item, "call_id").(string); ok {
						toolCallID = c
					} else if len(hostedToolSearchCallIDs) > 0 {
						toolCallID, hostedToolSearchCallIDs = hostedToolSearchCallIDs[0], hostedToolSearchCallIDs[1:]
					} else {
						toolCallID = oStr(item, "id")
					}
					return yield(toolResult(toolCallID, "tool_search", jsjson.Obj("tools", oVal(item, "tools")), itemMD(name, item)))
				case "mcp_call":
					delete(ongoingToolCalls, outIdx)
					toolCallID := oStr(item, "id")
					if ar, ok := oGet(item, "approval_request_id").(string); ok {
						if mapped, ok := streamApprovals[ar]; ok {
							toolCallID = mapped
						} else if mapped, ok := promptApprovals[ar]; ok {
							toolCallID = mapped
						}
					}
					toolName := "mcp." + oStr(item, "name")
					c := hostedCall(toolCallID, toolName, oStr(item, "arguments"))
					c.Dynamic = boolPtr(true)
					return yield(c) && yield(toolResult(toolCallID, toolName, mcpCallResult(item), itemMD(name, item)))
				case "mcp_list_tools":
					delete(ongoingToolCalls, outIdx)
				case "apply_patch_call":
					tc := ongoingToolCalls[outIdx]
					delete(ongoingToolCalls, outIdx)
					op := oObj(item, "operation")
					if tc != nil && tc.applyPatch != nil && !tc.applyPatch.endEmitted && oStr(op, "type") != "delete_file" {
						if !tc.applyPatch.hasDiff {
							if !yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: escapeJSONDelta(oStr(op, "diff"))}) {
								return false
							}
						}
						if !yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: `"}}`}) ||
							!yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.toolCallID}) {
							return false
						}
						tc.applyPatch.endEmitted = true
					}
					if tc != nil && oStr(item, "status") == "completed" {
						return yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: tc.toolCallID, ToolName: "apply_patch",
							Input: applyPatchInput(oVal(item, "call_id"), op), ProviderMetadata: itemMD(name, item)})
					}
				case "mcp_approval_request":
					delete(ongoingToolCalls, outIdx)
					dummy := m.generateID()
					approvalID := oStr(item, "id")
					if ar, ok := oGet(item, "approval_request_id").(string); ok {
						approvalID = ar
					}
					streamApprovals[approvalID] = dummy
					c := hostedCall(dummy, "mcp."+oStr(item, "name"), oStr(item, "arguments"))
					c.Dynamic = boolPtr(true)
					return yield(c) && yield(provider.StreamPart{Type: provider.StreamToolApprovalRequest, ApprovalID: approvalID, ToolCallID: dummy})
				case "local_shell_call":
					delete(ongoingToolCalls, outIdx)
					act := oObj(item, "action")
					input := jsStringify(jsjson.Obj("action", jsjson.Obj(
						"type", "exec",
						"command", oVal(act, "command"),
						"timeoutMs", oVal(act, "timeout_ms"),
						"user", oVal(act, "user"),
						"workingDirectory", oVal(act, "working_directory"),
						"env", oVal(act, "env"))))
					return yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(item, "call_id"), ToolName: "local_shell",
						Input: input, ProviderMetadata: itemMD(name, item)})
				case "shell_call":
					delete(ongoingToolCalls, outIdx)
					return yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(item, "call_id"), ToolName: "shell",
						Input:            jsStringify(jsjson.Obj("action", jsjson.Obj("commands", oVal(oObj(item, "action"), "commands")))),
						ProviderMetadata: itemMD(name, item)})
				case "shell_call_output":
					return yield(toolResult(oStr(item, "call_id"), "shell", shellOutputResult(item), nil))
				case "function_call":
					delete(ongoingToolCalls, outIdx)
					hasFunctionCall = true
					end := provider.StreamPart{Type: provider.StreamToolInputEnd, ID: oStr(item, "call_id")}
					md := jsjson.Obj("itemId", oGet(item, "id"))
					if !oNullish(item, "namespace") {
						end.ProviderMetadata = pm(jsjson.Obj("namespace", oGet(item, "namespace")))
						md.Set("namespace", oGet(item, "namespace"))
					}
					if !yield(end) {
						return false
					}
					return yield(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: oStr(item, "call_id"),
						ToolName: oStr(item, "name"), Input: oStr(item, "arguments"), ProviderMetadata: pm(md)})
				case "reasoning":
					id := oStr(item, "id")
					st := activeReasoning[id]
					if st != nil {
						for _, k := range st.keys() {
							if s := st.parts[k]; s == "active" || s == "can-conclude" {
								if !yield(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: id + ":" + k,
									ProviderMetadata: pm(jsjson.Obj("itemId", id, "reasoningEncryptedContent", nullIfNullish(oVal(item, "encrypted_content"))))}) {
									return false
								}
							}
						}
					}
					delete(activeReasoning, id)
				case "compaction":
					return yield(provider.StreamPart{Type: provider.StreamCustom, Kind: "openai.compaction",
						ProviderMetadata: pm(jsjson.Obj("type", "compaction", "itemId", oGet(item, "id"), "encryptedContent", oGet(item, "encrypted_content")))})
				}
			case "response.function_call_arguments.delta", "response.custom_tool_call_input.delta":
				if tc := ongoingToolCalls[outIdx]; tc != nil {
					return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: oStr(v, "delta")})
				}
			case "response.apply_patch_call_operation_diff.delta":
				if tc := ongoingToolCalls[outIdx]; tc != nil && tc.applyPatch != nil {
					if !yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: escapeJSONDelta(oStr(v, "delta"))}) {
						return false
					}
					tc.applyPatch.hasDiff = true
				}
			case "response.apply_patch_call_operation_diff.done":
				if tc := ongoingToolCalls[outIdx]; tc != nil && tc.applyPatch != nil && !tc.applyPatch.endEmitted {
					if !tc.applyPatch.hasDiff {
						if !yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: escapeJSONDelta(oStr(v, "diff"))}) {
							return false
						}
						tc.applyPatch.hasDiff = true
					}
					if !yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: `"}}`}) ||
						!yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.toolCallID}) {
						return false
					}
					tc.applyPatch.endEmitted = true
				}
			case "response.image_generation_call.partial_image":
				p := toolResult(oStr(v, "item_id"), "image_generation", jsjson.Obj("result", oVal(v, "partial_image_b64")), nil)
				p.Preliminary = boolPtr(true)
				return yield(p)
			case "response.code_interpreter_call_code.delta":
				if tc := ongoingToolCalls[outIdx]; tc != nil {
					return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: escapeJSONDelta(oStr(v, "delta"))})
				}
			case "response.code_interpreter_call_code.done":
				if tc := ongoingToolCalls[outIdx]; tc != nil {
					var containerID any = jsjson.Undefined
					if tc.containerID != nil {
						containerID = *tc.containerID
					}
					return yield(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.toolCallID, Delta: `"}`}) &&
						yield(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.toolCallID}) &&
						yield(hostedCall(tc.toolCallID, "code_interpreter", jsStringify(jsjson.Obj("code", oVal(v, "code"), "containerId", containerID))))
				}
			case "response.created":
				resp := oObj(v, "response")
				responseID = oGet(resp, "id")
				return yield(provider.StreamPart{Type: provider.StreamResponseMetadata, ID: oStr(resp, "id"),
					Timestamp: secondsToTime(oGet(resp, "created_at")), ModelID: oStr(resp, "model")})
			case "response.output_text.delta":
				if !yield(provider.StreamPart{Type: provider.StreamTextDelta, ID: oStr(v, "item_id"), Delta: oStr(v, "delta")}) {
					return false
				}
				if wantLogprobs && truthy(oGet(v, "logprobs")) {
					logprobs = append(logprobs, oGet(v, "logprobs"))
				}
			case "response.reasoning_summary_part.added":
				idx, _ := oNum(v, "summary_index")
				if idx > 0 {
					id := oStr(v, "item_id")
					st := activeReasoning[id]
					if st == nil {
						return yield(provider.StreamPart{Type: provider.StreamError, Error: errors.New("reasoning summary part for unknown item " + id)})
					}
					st.set(idxString(idx), "active")
					for _, k := range st.keys() {
						if st.parts[k] == "can-conclude" {
							if !yield(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: id + ":" + k, ProviderMetadata: pm(jsjson.Obj("itemId", id))}) {
								return false
							}
							st.parts[k] = "concluded"
						}
					}
					return yield(provider.StreamPart{Type: provider.StreamReasoningStart, ID: id + ":" + idxString(idx),
						ProviderMetadata: pm(jsjson.Obj("itemId", id, "reasoningEncryptedContent", nullIfNullish(st.encrypted)))})
				}
			case "response.reasoning_summary_text.delta":
				id := oStr(v, "item_id")
				return yield(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: id + ":" + idxString(oGet(v, "summary_index")),
					Delta: oStr(v, "delta"), ProviderMetadata: pm(jsjson.Obj("itemId", id))})
			case "response.reasoning_summary_part.done":
				id := oStr(v, "item_id")
				k := idxString(oGet(v, "summary_index"))
				st := activeReasoning[id]
				if truthy(a.store) {
					if !yield(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: id + ":" + k, ProviderMetadata: pm(jsjson.Obj("itemId", id))}) {
						return false
					}
					if st != nil {
						st.set(k, "concluded")
					}
				} else if st != nil {
					st.set(k, "can-conclude")
				}
			case "response.completed", "response.incomplete":
				resp := oObj(v, "response")
				reason := nullIfNullish(oGet(oObj(resp, "incomplete_details"), "reason"))
				raw, _ := reason.(string)
				finish = provider.FinishReason{Unified: responsesFinishReason(reason, hasFunctionCall), Raw: raw}
				usage = oGet(resp, "usage")
				if s, ok := oGet(resp, "service_tier").(string); ok {
					serviceTier = s
				}
				if c := oGet(oObj(resp, "reasoning"), "context"); !isNullish(c) {
					reasoningContext = c
				}
			case "response.failed":
				resp := oObj(v, "response")
				reason, _ := oGet(oObj(resp, "incomplete_details"), "reason").(string)
				if reason != "" {
					finish = provider.FinishReason{Unified: responsesFinishReason(reason, hasFunctionCall), Raw: reason}
				} else {
					finish = provider.FinishReason{Unified: provider.FinishError, Raw: "error"}
					if s, ok := oGet(oObj(resp, "incomplete_details"), "reason").(string); ok {
						finish.Raw = s
					}
				}
				usage = nullIfNullish(oGet(resp, "usage"))
				if c := oGet(oObj(resp, "reasoning"), "context"); !isNullish(c) {
					reasoningContext = c
				}
				if !encounteredStreamError && !oNullish(resp, "error") {
					encounteredStreamError = true
					errResp := jsjson.Obj(
						"error", oVal(resp, "error"),
						"incomplete_details", oVal(resp, "incomplete_details"),
						"service_tier", oVal(resp, "service_tier"))
					return yield(provider.StreamPart{Type: provider.StreamError, Error: jsjson.Obj(
						"type", "response.failed", "sequence_number", oGet(v, "sequence_number"), "response", errResp)})
				}
			case "response.output_text.annotation.added":
				an := oObj(v, "annotation")
				ongoingAnnotations = append(ongoingAnnotations, an)
				if sp := m.sourcePart(an, name); sp != nil {
					return yield(*sp)
				}
			case "error":
				encounteredStreamError = true
				finish = provider.FinishReason{Unified: provider.FinishError, Raw: "error"}
				return yield(provider.StreamPart{Type: provider.StreamError, Error: v})
			}
			return true
		}

		for _, ev := range buffered {
			if !handle(ev) {
				return
			}
		}
		for {
			ev, ok := next()
			if !ok {
				break
			}
			if !handle(parseResponsesEvent(ev)) {
				return
			}
		}
		u := responsesUsage(usage)
		yield(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &finish, Usage: &u,
			ProviderMetadata: pm(responseMetadataObject(responseID, logprobs, serviceTier, reasoningContext))})
	}
	return &provider.StreamResult{
		Stream:   stream,
		Request:  &provider.RequestInfo{Body: argsBody},
		Response: &provider.ResponseInfo{Headers: r.headers},
	}, nil
}
