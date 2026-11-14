package anthropic

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Config is AnthropicLanguageModelConfig (without buildRequestUrl /
// transformRequestBody, which Alma does not use).
type Config struct {
	Provider      string
	BaseURL       string
	Headers       func() (map[string]string, error)
	Fetch         providerutils.FetchFunc
	GenerateID    providerutils.IDGenerator
	SupportedURLs func() map[string][]*regexp.Regexp
}

// Model is AnthropicLanguageModel.
type Model struct {
	modelID string
	cfg     Config
}

// NewModel builds a Messages model from an explicit config.
func NewModel(modelID string, cfg Config) *Model { return &Model{modelID: modelID, cfg: cfg} }

func (m *Model) Provider() string { return m.cfg.Provider }
func (m *Model) ModelID() string  { return m.modelID }

func (m *Model) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	if m.cfg.SupportedURLs == nil {
		return map[string][]*regexp.Regexp{}
	}
	return m.cfg.SupportedURLs()
}

func (m *Model) providerOptionsName() string {
	if i := strings.Index(m.cfg.Provider, "."); i >= 0 {
		return m.cfg.Provider[:i]
	}
	return m.cfg.Provider
}

type capabilities struct {
	maxOutputTokens          int
	supportsStructuredOutput bool
	supportsAdaptiveThinking bool
	rejectsSampling          bool
	supportsXhighEffort      bool
	isKnownModel             bool
}

func getModelCapabilities(id string) capabilities {
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(id, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("claude-opus-4-8", "claude-opus-4-7", "claude-fable-5", "claude-sonnet-5"):
		return capabilities{128000, true, true, true, true, true}
	case has("claude-sonnet-4-6", "claude-opus-4-6"):
		return capabilities{128000, true, true, false, false, true}
	case has("claude-sonnet-4-5", "claude-opus-4-5", "claude-haiku-4-5"):
		return capabilities{64000, true, false, false, false, true}
	case has("claude-opus-4-1"):
		return capabilities{32000, true, false, false, false, true}
	case has("claude-sonnet-4-"):
		return capabilities{64000, false, false, false, false, true}
	case has("claude-opus-4-"):
		return capabilities{32000, false, false, false, false, true}
	case has("claude-3-haiku"):
		return capabilities{4096, false, false, false, false, true}
	}
	return capabilities{4096, false, false, false, false, false}
}

func num(f float64) string { return jsjson.FormatNumber(f) }

// getv returns o[k] or Undefined.
func getv(o *jsjson.Object, k string) any {
	if o == nil {
		return jsjson.Undefined
	}
	v, ok := o.Get(k)
	if !ok {
		return jsjson.Undefined
	}
	return v
}

func getObj(o *jsjson.Object, k string) *jsjson.Object {
	v, _ := getv(o, k).(*jsjson.Object)
	return v
}

func getNum(o *jsjson.Object, k string) (float64, bool) {
	v, ok := getv(o, k).(float64)
	return v, ok
}

// typeValue rebuilds a zod {type, value} object in schema key order.
func typeValue(v any) any {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return v
	}
	return jsjson.Obj("type", getv(o, "type"), "value", getv(o, "value"))
}

type callArgs struct {
	body         *jsjson.Object
	warnings     []provider.Warning
	betas        *orderedSet
	usesJSONTool bool
	names        toolNameMapping
	optionsName  string
	usedCustom   bool
}

func (m *Model) userSuppliedBetas(cfgHeaders, reqHeaders map[string]string) *orderedSet {
	s := &orderedSet{}
	var all []string
	all = append(all, strings.Split(strings.ToLower(cfgHeaders["anthropic-beta"]), ",")...)
	all = append(all, strings.Split(strings.ToLower(reqHeaders["anthropic-beta"]), ",")...)
	for _, b := range all {
		if b = strings.TrimSpace(b); b != "" {
			s.add(b)
		}
	}
	return s
}

func (m *Model) getArgs(opts provider.CallOptions, stream bool, userBetas *orderedSet) (*callArgs, error) {
	var warnings []provider.Warning
	unsupported := func(feature, details string) {
		warnings = append(warnings, provider.Warning{Type: "unsupported", Feature: feature, Details: details})
	}
	if opts.FrequencyPenalty != nil {
		unsupported("frequencyPenalty", "")
	}
	if opts.PresencePenalty != nil {
		unsupported("presencePenalty", "")
	}
	if opts.Seed != nil {
		unsupported("seed", "")
	}
	temperature, topP, topK := opts.Temperature, opts.TopP, opts.TopK
	if temperature != nil && *temperature > 1 {
		unsupported("temperature", num(*temperature)+" exceeds anthropic maximum of 1.0. clamped to 1.0")
		temperature = provider.Float(1)
	} else if temperature != nil && *temperature < 0 {
		unsupported("temperature", num(*temperature)+" is below anthropic minimum of 0. clamped to 0")
		temperature = provider.Float(0)
	}
	rf := opts.ResponseFormat
	isJSON := rf != nil && rf.Type == "json"
	hasSchema := isJSON && rf.Schema != nil
	if isJSON && !hasSchema {
		unsupported("responseFormat", "JSON response format requires a schema. The response format is ignored.")
	}
	optionsName := m.providerOptionsName()
	ao, usedCustom, err := parseOptions(opts.ProviderOptions, optionsName)
	if err != nil {
		return nil, err
	}
	caps := getModelCapabilities(m.modelID)
	if caps.rejectsSampling {
		if temperature != nil {
			unsupported("temperature", "temperature is not supported by "+m.modelID+" and will be ignored")
			temperature = nil
		}
		if topK != nil {
			unsupported("topK", "topK is not supported by "+m.modelID+" and will be ignored")
			topK = nil
		}
		if topP != nil {
			unsupported("topP", "topP is not supported by "+m.modelID+" and will be ignored")
			topP = nil
		}
	}
	isAnthropicModel := caps.isKnownModel || strings.HasPrefix(m.modelID, "claude-")
	supportsStructuredOutput := caps.supportsStructuredOutput
	supportsStrictTools := caps.supportsStructuredOutput
	mode := ao.StructuredOutputMode
	if mode == "" {
		mode = "auto"
	}
	useStructuredOutput := mode == "outputFormat" || (mode == "auto" && supportsStructuredOutput)
	var jsonTool *provider.Tool
	if hasSchema && !useStructuredOutput {
		jsonTool = &provider.Tool{Type: "function", Name: "json", Description: provider.Str("Respond with a JSON object."), InputSchema: rf.Schema}
	}
	validator := &cacheValidator{}
	names := newToolNameMapping(opts.Tools)
	sendReasoning := ao.SendReasoning == nil || *ao.SendReasoning
	prompt, betas, err := convertPrompt(opts.Prompt, sendReasoning, &warnings, validator, names)
	if err != nil {
		return nil, err
	}

	if providerutils.IsCustomReasoning(opts.Reasoning) && ao.Effort == "" {
		var thinking *thinkingOptions
		effort := ""
		apply := true
		switch {
		case opts.Reasoning == "none":
			thinking = &thinkingOptions{Type: "disabled"}
		case caps.supportsAdaptiveThinking:
			xhigh := "max"
			if caps.supportsXhighEffort {
				xhigh = "xhigh"
			}
			effort = providerutils.MapReasoningToProviderEffort(opts.Reasoning, map[string]string{
				"minimal": "low", "low": "low", "medium": "medium", "high": "high", "xhigh": xhigh,
			}, &warnings)
			thinking = &thinkingOptions{Type: "adaptive"}
		default:
			b, ok := providerutils.MapReasoningToProviderBudget(opts.Reasoning, caps.maxOutputTokens, caps.maxOutputTokens, 0, nil, &warnings)
			if ok {
				bf := float64(b)
				thinking = &thinkingOptions{Type: "enabled", BudgetTokens: &bf}
			} else {
				apply = false
			}
		}
		if apply {
			if ao.Thinking == nil {
				ao.Thinking = thinking
			}
			if effort != "" && (ao.Thinking == nil || ao.Thinking.Type != "disabled") {
				ao.Effort = effort
			}
		}
	}

	thinkingType := ""
	if ao.Thinking != nil {
		thinkingType = ao.Thinking.Type
	}
	isThinking := thinkingType == "enabled" || thinkingType == "adaptive"
	sendThinking := isThinking || thinkingType == "disabled"
	var thinkingBudget *float64
	if thinkingType == "enabled" {
		thinkingBudget = ao.Thinking.BudgetTokens
	}
	thinkingDisplay := ""
	if thinkingType == "adaptive" {
		thinkingDisplay = ao.Thinking.Display
	}
	maxTokens := float64(caps.maxOutputTokens)
	if opts.MaxOutputTokens != nil {
		maxTokens = float64(*opts.MaxOutputTokens)
	}
	optF := func(p *float64) any {
		if p == nil {
			return jsjson.Undefined
		}
		return *p
	}
	stopSeq := any(jsjson.Undefined)
	if opts.StopSequences != nil {
		stopSeq = opts.StopSequences
	}
	body := jsjson.Obj("model", m.modelID, "max_tokens", maxTokens,
		"temperature", optF(temperature), "top_k", optF(topK), "top_p", optF(topP), "stop_sequences", stopSeq)
	if sendThinking {
		t := jsjson.Obj("type", thinkingType)
		if thinkingBudget != nil {
			t.Set("budget_tokens", *thinkingBudget)
		}
		if thinkingDisplay != "" {
			t.Set("display", thinkingDisplay)
		}
		body.Set("thinking", t)
	}
	useFormat := useStructuredOutput && hasSchema
	if ao.Effort != "" || ao.TaskBudget != nil || useFormat {
		oc := jsjson.NewObject()
		if ao.Effort != "" {
			oc.Set("effort", ao.Effort)
		}
		if tb := ao.TaskBudget; tb != nil {
			t := jsjson.Obj("type", tb.Type, "total", tb.Total)
			if tb.Remaining != nil {
				t.Set("remaining", *tb.Remaining)
			}
			oc.Set("task_budget", t)
		}
		if useFormat {
			oc.Set("format", jsjson.Obj("type", "json_schema", "schema", sanitizeJSONSchema(rf.Schema)))
		}
		body.Set("output_config", oc)
	}
	if ao.Speed != "" {
		body.Set("speed", ao.Speed)
	}
	if ao.InferenceGeo != "" {
		body.Set("inference_geo", ao.InferenceGeo)
	}
	if len(ao.Fallbacks) > 0 {
		fbs := []any{}
		for _, f := range ao.Fallbacks {
			o := jsjson.Obj("model", f.Model)
			if f.MaxTokens != nil {
				o.Set("max_tokens", *f.MaxTokens)
			}
			if f.Thinking != nil {
				o.Set("thinking", f.Thinking)
			}
			if f.OutputConfig != nil {
				o.Set("output_config", f.OutputConfig)
			}
			if f.Speed != "" {
				o.Set("speed", f.Speed)
			}
			fbs = append(fbs, o)
		}
		body.Set("fallbacks", fbs)
	}
	if cc := ao.CacheControl; cc != nil {
		o := jsjson.Obj("type", cc.Type)
		if cc.TTL != nil {
			o.Set("ttl", *cc.TTL)
		}
		body.Set("cache_control", o)
	}
	if ao.Metadata != nil && ao.Metadata.UserID != nil {
		body.Set("metadata", jsjson.Obj("user_id", *ao.Metadata.UserID))
	}
	if len(ao.MCPServers) > 0 {
		rawServers, _ := getv(ao.raw, "mcpServers").([]any)
		servers := []any{}
		for _, r := range rawServers {
			s, _ := r.(*jsjson.Object)
			tc := any(jsjson.Undefined)
			if c := getObj(s, "toolConfiguration"); c != nil {
				tc = jsjson.Obj("allowed_tools", getv(c, "allowedTools"), "enabled", getv(c, "enabled"))
			}
			servers = append(servers, jsjson.Obj("type", getv(s, "type"), "name", getv(s, "name"), "url", getv(s, "url"),
				"authorization_token", getv(s, "authorizationToken"), "tool_configuration", tc))
		}
		body.Set("mcp_servers", servers)
	}
	if c := ao.Container; c != nil {
		if len(c.Skills) > 0 {
			skills := []any{}
			for _, s := range c.Skills {
				id := s.SkillID
				if s.Type == "custom" {
					id, err = providerutils.ResolveProviderReference(s.ProviderReference, "anthropic")
					if err != nil {
						return nil, err
					}
				}
				ver := any(jsjson.Undefined)
				if s.Version != nil {
					ver = *s.Version
				}
				skills = append(skills, jsjson.Obj("type", s.Type, "skill_id", id, "version", ver))
			}
			cid := any(jsjson.Undefined)
			if c.ID != nil {
				cid = *c.ID
			}
			body.Set("container", jsjson.Obj("id", cid, "skills", skills))
		} else if c.ID != nil {
			body.Set("container", *c.ID)
		}
	}
	body.Set("system", prompt.system)
	body.Set("messages", prompt.messages)
	if cm := ao.ContextManagement; cm != nil {
		edits := []any{}
		for _, e := range cm.Edits {
			typ := e.GetString("type")
			o := jsjson.Obj("type", typ)
			opt := func(src, dst string, f func(any) any) {
				if v, ok := e.Get(src); ok {
					if f != nil {
						v = f(v)
					}
					o.Set(dst, v)
				}
			}
			switch typ {
			case "clear_tool_uses_20250919":
				opt("trigger", "trigger", typeValue)
				opt("keep", "keep", typeValue)
				opt("clearAtLeast", "clear_at_least", typeValue)
				opt("clearToolInputs", "clear_tool_inputs", nil)
				opt("excludeTools", "exclude_tools", nil)
			case "clear_thinking_20251015":
				opt("keep", "keep", typeValue)
			case "compact_20260112":
				opt("trigger", "trigger", typeValue)
				opt("pauseAfterCompaction", "pause_after_compaction", nil)
				opt("instructions", "instructions", nil)
			default:
				warnings = append(warnings, provider.Warning{Type: "other", Message: "Unknown context management strategy: " + typ})
				continue
			}
			edits = append(edits, o)
		}
		body.Set("context_management", jsjson.Obj("edits", edits))
	}

	maxOut := maxTokens
	if isThinking {
		if thinkingType == "enabled" && thinkingBudget == nil {
			warnings = append(warnings, provider.Warning{Type: "compatibility", Feature: "extended thinking",
				Details: "thinking budget is required when thinking is enabled. using default budget of 1024 tokens."})
			body.Set("thinking", jsjson.Obj("type", "enabled", "budget_tokens", 1024))
			thinkingBudget = provider.Float(1024)
		}
		if temperature != nil {
			body.Set("temperature", jsjson.Undefined)
			unsupported("temperature", "temperature is not supported when thinking is enabled")
		}
		if topK != nil {
			body.Set("top_k", jsjson.Undefined)
			unsupported("topK", "topK is not supported when thinking is enabled")
		}
		if topP != nil {
			body.Set("top_p", jsjson.Undefined)
			unsupported("topP", "topP is not supported when thinking is enabled")
		}
		budget := 0.0
		if thinkingBudget != nil {
			budget = *thinkingBudget
		}
		maxOut = maxTokens + budget
		body.Set("max_tokens", maxOut)
	} else if isAnthropicModel && topP != nil && temperature != nil {
		unsupported("topP", "topP is not supported when temperature is set. topP is ignored.")
		body.Set("top_p", jsjson.Undefined)
	}
	if caps.isKnownModel && maxOut > float64(caps.maxOutputTokens) {
		if opts.MaxOutputTokens != nil {
			lim := strconv.Itoa(caps.maxOutputTokens)
			unsupported("maxOutputTokens", num(maxOut)+" (maxOutputTokens + thinkingBudget) is greater than "+m.modelID+" "+lim+
				" max output tokens. The max output tokens have been limited to "+lim+".")
		}
		body.Set("max_tokens", caps.maxOutputTokens)
	}

	if len(ao.MCPServers) > 0 {
		betas.add("mcp-client-2025-04-04")
	}
	if cm := ao.ContextManagement; cm != nil {
		betas.add("context-management-2025-06-27")
		for _, e := range cm.Edits {
			if e.GetString("type") == "compact_20260112" {
				betas.add("compact-2026-01-12")
				break
			}
		}
	}
	if ao.Container != nil && len(ao.Container.Skills) > 0 {
		betas.add("code-execution-2025-08-25")
		betas.add("skills-2025-10-02")
		betas.add("files-api-2025-04-14")
		found := false
		for _, t := range opts.Tools {
			if t.Type == "provider" && (t.ID == "anthropic.code_execution_20250825" || t.ID == "anthropic.code_execution_20260120") {
				found = true
			}
		}
		if !found {
			warnings = append(warnings, provider.Warning{Type: "other", Message: "code execution tool is required when using skills"})
		}
	}
	if ao.TaskBudget != nil {
		betas.add("task-budgets-2026-03-13")
	}
	if ao.Speed == "fast" {
		betas.add("fast-mode-2026-02-01")
	}
	if len(ao.Fallbacks) > 0 {
		betas.add("server-side-fallback-2026-06-01")
	}
	eager := stream && (ao.ToolStreaming == nil || *ao.ToolStreaming)
	pin := prepareToolsInput{
		tools: opts.Tools, toolChoice: opts.ToolChoice, disableParallelToolUse: ao.DisableParallelToolUse,
		validator: validator, supportsStructuredOutput: supportsStructuredOutput,
		supportsStrictTools: supportsStrictTools, defaultEagerInputStreaming: eager,
	}
	if jsonTool != nil {
		pin.tools = append(append([]provider.Tool{}, opts.Tools...), *jsonTool)
		pin.toolChoice = &provider.ToolChoice{Type: "required"}
		pin.disableParallelToolUse = provider.Bool(true)
		pin.supportsStructuredOutput = false
	}
	pt, err := prepareTools(pin)
	if err != nil {
		return nil, err
	}
	body.Set("tools", pt.tools)
	body.Set("tool_choice", pt.toolChoice)
	if stream {
		body.Set("stream", true)
	} else {
		body.Set("stream", jsjson.Undefined)
	}
	all := append(append(append([]provider.Warning{}, warnings...), pt.warnings...), validator.warnings...)
	final := &orderedSet{}
	for _, s := range [][]string{betas.items, pt.betas.items, userBetas.items, ao.AnthropicBeta} {
		for _, b := range s {
			final.add(b)
		}
	}
	return &callArgs{body: body, warnings: all, betas: final, usesJSONTool: jsonTool != nil,
		names: names, optionsName: optionsName, usedCustom: usedCustom}, nil
}

// prepare runs the shared header/args steps of doGenerate and doStream.
func (m *Model) prepare(opts provider.CallOptions, stream bool) (*callArgs, map[string]string, error) {
	cfgHeaders := map[string]string{}
	if m.cfg.Headers != nil {
		h, err := m.cfg.Headers()
		if err != nil {
			return nil, nil, err
		}
		cfgHeaders = h
	}
	a, err := m.getArgs(opts, stream, m.userSuppliedBetas(cfgHeaders, opts.Headers))
	if err != nil {
		return nil, nil, err
	}
	// getHeaders resolves config headers again (TS calls the getter twice).
	if m.cfg.Headers != nil {
		h, err := m.cfg.Headers()
		if err != nil {
			return nil, nil, err
		}
		cfgHeaders = h
	}
	var betaHeader map[string]string
	if len(a.betas.items) > 0 {
		betaHeader = map[string]string{"anthropic-beta": strings.Join(a.betas.items, ",")}
	}
	return a, providerutils.CombineHeaders(cfgHeaders, opts.Headers, betaHeader), nil
}

func (m *Model) url() string { return m.cfg.BaseURL + "/messages" }

func errorHandler() providerutils.ErrorHandler {
	return providerutils.JSONErrorHandler(func(body []byte) (any, string, bool) {
		raw, err := jsjson.Decode(body)
		if err != nil {
			return nil, "", false
		}
		o, ok := raw.(*jsjson.Object)
		if !ok || o.GetString("type") != "error" {
			return nil, "", false
		}
		e := getObj(o, "error")
		if e == nil {
			return nil, "", false
		}
		msg, ok1 := getv(e, "message").(string)
		_, ok2 := getv(e, "type").(string)
		if !ok1 || !ok2 {
			return nil, "", false
		}
		return o, msg, true
	}, nil)
}

func mapStopReason(reason any, isJSONFromTool bool) string {
	s, _ := reason.(string)
	switch s {
	case "pause_turn", "end_turn", "stop_sequence":
		return provider.FinishStop
	case "refusal":
		return provider.FinishContentFilter
	case "tool_use":
		if isJSONFromTool {
			return provider.FinishStop
		}
		return provider.FinishToolCalls
	case "max_tokens", "model_context_window_exceeded":
		return provider.FinishLength
	}
	return provider.FinishOther
}

func finishReason(reason any, isJSONFromTool bool) provider.FinishReason {
	raw, _ := reason.(string)
	return provider.FinishReason{Unified: mapStopReason(reason, isJSONFromTool), Raw: raw}
}

func toInt(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func nonNullNum(o *jsjson.Object, k string) (float64, bool) {
	v, ok := getNum(o, k)
	return v, ok
}

// convertUsage is convertAnthropicUsage.
func convertUsage(usage *jsjson.Object, raw any) provider.Usage {
	cc, _ := nonNullNum(usage, "cache_creation_input_tokens")
	cr, _ := nonNullNum(usage, "cache_read_input_tokens")
	in, _ := getNum(usage, "input_tokens")
	out, _ := getNum(usage, "output_tokens")
	iters, _ := getv(usage, "iterations").([]any)
	fallback := false
	for _, it := range iters {
		if asObj(it).GetString("type") == "fallback_message" {
			fallback = true
		}
	}
	if len(iters) > 0 && !fallback {
		var ti, to float64
		n := 0
		for _, it := range iters {
			o := asObj(it)
			if t := o.GetString("type"); t == "compaction" || t == "message" {
				a, _ := getNum(o, "input_tokens")
				b, _ := getNum(o, "output_tokens")
				ti += a
				to += b
				n++
			}
		}
		if n > 0 {
			in, out = ti, to
		}
	}
	if raw == nil {
		raw = usage
	}
	return provider.Usage{
		InputTokens: provider.InputTokens{
			Total: provider.Int(int(in + cc + cr)), NoCache: provider.Int(int(in)),
			CacheRead: provider.Int(int(cr)), CacheWrite: provider.Int(int(cc)),
		},
		OutputTokens: provider.OutputTokens{Total: provider.Int(int(out))},
		Raw:          raw,
	}
}

func asObj(v any) *jsjson.Object {
	if o, ok := v.(*jsjson.Object); ok && o != nil {
		return o
	}
	return jsjson.NewObject()
}

var iterationKeys = []string{"type", "model", "input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"}

// stripUsage mirrors zod parsing a usage looseObject whose iterations entries
// are strict objects (unknown keys inside iterations are dropped).
func stripUsage(u *jsjson.Object) *jsjson.Object {
	if u == nil {
		return nil
	}
	c := u.Clone()
	if iters, ok := getv(u, "iterations").([]any); ok {
		out := make([]any, len(iters))
		for i, it := range iters {
			src := asObj(it)
			o := jsjson.NewObject()
			for _, k := range iterationKeys {
				if v, ok := src.Get(k); ok {
					o.Set(k, v)
				}
			}
			out[i] = o
		}
		c.Set("iterations", out)
	}
	return c
}

func mapIterations(v any) any {
	iters, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]any, len(iters))
	for i, it := range iters {
		s := asObj(it)
		o := jsjson.Obj("type", getv(s, "type"))
		if mv := getv(s, "model"); mv != nil && !jsjson.IsUndefined(mv) {
			o.Set("model", mv)
		}
		o.Set("inputTokens", getv(s, "input_tokens"))
		o.Set("outputTokens", getv(s, "output_tokens"))
		if jsTruthy(getv(s, "cache_creation_input_tokens")) {
			o.Set("cacheCreationInputTokens", getv(s, "cache_creation_input_tokens"))
		}
		if jsTruthy(getv(s, "cache_read_input_tokens")) {
			o.Set("cacheReadInputTokens", getv(s, "cache_read_input_tokens"))
		}
		out[i] = o
	}
	return out
}

func mapContainer(v any, withSkills bool) any {
	c, ok := v.(*jsjson.Object)
	if !ok || c == nil {
		return nil
	}
	var skills any
	if withSkills {
		if arr, ok := getv(c, "skills").([]any); ok {
			out := make([]any, len(arr))
			for i, s := range arr {
				so := asObj(s)
				out[i] = jsjson.Obj("type", getv(so, "type"), "skillId", getv(so, "skill_id"), "version", getv(so, "version"))
			}
			skills = out
		}
	}
	return jsjson.Obj("expiresAt", getv(c, "expires_at"), "id", getv(c, "id"), "skills", skills)
}

func mapContextManagement(v any) any {
	c, ok := v.(*jsjson.Object)
	if !ok || c == nil {
		return nil
	}
	edits := []any{}
	arr, _ := getv(c, "applied_edits").([]any)
	for _, e := range arr {
		eo := asObj(e)
		switch t := eo.GetString("type"); t {
		case "clear_tool_uses_20250919":
			edits = append(edits, jsjson.Obj("type", t, "clearedToolUses", getv(eo, "cleared_tool_uses"), "clearedInputTokens", getv(eo, "cleared_input_tokens")))
		case "clear_thinking_20251015":
			edits = append(edits, jsjson.Obj("type", t, "clearedThinkingTurns", getv(eo, "cleared_thinking_turns"), "clearedInputTokens", getv(eo, "cleared_input_tokens")))
		case "compact_20260112":
			edits = append(edits, jsjson.Obj("type", t))
		}
	}
	return jsjson.Obj("appliedEdits", edits)
}

func mapStopDetails(v any) any {
	s, ok := v.(*jsjson.Object)
	if !ok || s == nil {
		return jsjson.Undefined
	}
	o := jsjson.Obj("type", getv(s, "type"))
	for _, kv := range [][2]string{{"category", "category"}, {"explanation", "explanation"}, {"recommended_model", "recommendedModel"}} {
		if x := getv(s, kv[0]); x != nil && !jsjson.IsUndefined(x) {
			o.Set(kv[1], x)
		}
	}
	return o
}

func nullish(v any) any {
	if jsjson.IsUndefined(v) {
		return nil
	}
	return v
}

func callerInfo(v any) *jsjson.Object {
	c, ok := v.(*jsjson.Object)
	if !ok || c == nil {
		return nil
	}
	return jsjson.Obj("type", getv(c, "type"), "toolId", getv(c, "tool_id"))
}

func (a *callArgs) metadata(meta *jsjson.Object) provider.ProviderMetadata {
	pm := provider.ProviderMetadata{"anthropic": meta}
	if a.usedCustom && a.optionsName != "anthropic" {
		pm[a.optionsName] = meta
	}
	return pm
}

// DoGenerate is doGenerate.
func (m *Model) DoGenerate(ctx context.Context, opts provider.CallOptions) (*provider.GenerateResult, error) {
	a, headers, err := m.prepare(opts, false)
	if err != nil {
		return nil, err
	}
	url := m.url()
	resp, respHeaders, err := providerutils.PostJSON(ctx, providerutils.PostJSONOptions{
		URL: url, Headers: headers, Body: a.body, Fetch: m.cfg.Fetch, OnError: errorHandler(),
	})
	if err != nil {
		return nil, err
	}
	var parsed jsjson.Object
	rawAny, err := providerutils.ReadJSONResponse(resp, url, a.body, &parsed)
	if err != nil {
		return nil, err
	}
	r := asObj(rawAny)
	content := []provider.Content{}
	isJSONFromTool := false
	blocks, _ := getv(r, "content").([]any)
	for _, b := range blocks {
		p := asObj(b)
		switch p.GetString("type") {
		case "text":
			if !a.usesJSONTool {
				content = append(content, provider.Content{Type: provider.ContentText, Text: p.GetString("text")})
			}
		case "thinking":
			content = append(content, provider.Content{Type: provider.ContentReasoning, Text: p.GetString("thinking"),
				ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("signature", getv(p, "signature"))}})
		case "redacted_thinking":
			content = append(content, provider.Content{Type: provider.ContentReasoning, Text: "",
				ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("redactedData", getv(p, "data"))}})
		case "compaction":
			content = append(content, provider.Content{Type: provider.ContentText, Text: p.GetString("content"),
				ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("type", "compaction")}})
		case "tool_use":
			input := jsjson.MarshalString(getv(p, "input"))
			if a.usesJSONTool && p.GetString("name") == "json" {
				isJSONFromTool = true
				content = append(content, provider.Content{Type: provider.ContentText, Text: input})
				break
			}
			c := provider.Content{Type: provider.StreamToolCall, ToolCallID: p.GetString("id"), ToolName: p.GetString("name"), Input: input}
			if ci := callerInfo(getv(p, "caller")); ci != nil {
				c.ProviderMetadata = provider.ProviderMetadata{"anthropic": jsjson.Obj("caller", ci)}
			}
			content = append(content, c)
		}
	}
	usage := stripUsage(getObj(r, "usage"))
	if usage == nil {
		usage = jsjson.NewObject()
	}
	meta := jsjson.Obj("usage", usage, "stopSequence", nullish(getv(r, "stop_sequence")),
		"stopDetails", mapStopDetails(getv(r, "stop_details")),
		"iterations", mapIterations(getv(usage, "iterations")),
		"container", mapContainer(getv(r, "container"), true),
		"contextManagement", mapContextManagement(getv(r, "context_management")))
	stop := getv(r, "stop_reason")
	return &provider.GenerateResult{
		Content:          content,
		FinishReason:     finishReason(stop, isJSONFromTool),
		Usage:            convertUsage(usage, nil),
		ProviderMetadata: a.metadata(meta),
		Request:          &provider.RequestInfo{Body: a.body},
		Response: &provider.ResponseInfo{
			ID: optString(getv(r, "id")), ModelID: optString(getv(r, "model")),
			Headers: respHeaders, Body: rawAny,
		},
		Warnings: a.warnings,
	}, nil
}

func optString(v any) string {
	s, _ := v.(string)
	return s
}
