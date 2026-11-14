package google

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

var safetyCategories = []string{
	"HARM_CATEGORY_HATE_SPEECH",
	"HARM_CATEGORY_DANGEROUS_CONTENT",
	"HARM_CATEGORY_HARASSMENT",
	"HARM_CATEGORY_SEXUALLY_EXPLICIT",
}

var (
	gemini3PrefixRe = regexp.MustCompile(`^gemini-3[.-]`)
	gemini3AnyRe    = regexp.MustCompile(`(?i)gemini-3[.-]`)
	gemini3EndRe    = regexp.MustCompile(`(?i)gemini-3$`)
	markdownRe      = regexp.MustCompile(`\.(md|markdown)$`)
)

func optF(p *float64) any {
	if p == nil {
		return jsjson.Undefined
	}
	return *p
}

func optI(p *int) any {
	if p == nil {
		return jsjson.Undefined
	}
	return *p
}

func get(o *jsjson.Object, k string) any {
	if o == nil {
		return jsjson.Undefined
	}
	v, ok := o.Get(k)
	if !ok {
		return jsjson.Undefined
	}
	return v
}

func (m *LanguageModel) wrap(payload *jsjson.Object) provider.ProviderMetadata {
	return provider.ProviderMetadata{"google": payload}
}

func resolveThinkingConfig(reasoning, modelID string, warnings *[]provider.Warning) *jsjson.Object {
	if !providerutils.IsCustomReasoning(reasoning) {
		return nil
	}
	if (gemini3AnyRe.MatchString(modelID) || gemini3EndRe.MatchString(modelID)) && !strings.Contains(modelID, "gemini-3-pro-image") {
		if reasoning == "none" {
			return jsjson.Obj("thinkingLevel", "minimal")
		}
		lvl := providerutils.MapReasoningToProviderEffort(reasoning, map[string]string{
			"minimal": "minimal", "low": "low", "medium": "medium", "high": "high", "xhigh": "high",
		}, warnings)
		if lvl == "" {
			return nil
		}
		return jsjson.Obj("thinkingLevel", lvl)
	}
	if reasoning == "none" {
		return jsjson.Obj("thinkingBudget", 0)
	}
	id := strings.ToLower(modelID)
	maxBudget := 24576
	if strings.Contains(id, "2.5-pro") || strings.Contains(id, "gemini-3-pro-image") {
		maxBudget = 32768
	}
	// The TS passes minReasoningBudget: 0; the Go helper treats 0 as "default
	// 1024", and a negative minimum never binds (budgets are >= 0).
	b, ok := providerutils.MapReasoningToProviderBudget(reasoning, 65536, maxBudget, -1, nil, warnings)
	if !ok {
		return nil
	}
	return jsjson.Obj("thinkingBudget", b)
}

// getArgs mirrors GoogleLanguageModel.getArgs for the Gemini API provider.
func (m *LanguageModel) getArgs(o provider.CallOptions) (*jsjson.Object, []provider.Warning, error) {
	warnings := []provider.Warning{}
	name := m.p.name
	var gopts *jsjson.Object
	if raw := o.ProviderOptions.Get("google"); raw != nil {
		v, err := validate(languageModelOptionsSchema, raw)
		if err != nil {
			return nil, nil, provider.InvalidArgumentError("providerOptions", "invalid google provider options")
		}
		gopts = v
	}
	for _, t := range o.Tools {
		if t.Type == "provider" && t.ID == ToolVertexRAGStore {
			warnings = append(warnings, provider.Warning{Type: "other", Message: "The 'vertex_rag_store' tool is only supported with the Google Vertex provider " +
				"and might not be supported or could behave unexpectedly with the current Google provider " +
				"(" + name + ")."})
			break
		}
	}
	if gopts != nil && isTrue(gopts, "streamFunctionCallArguments") {
		warnings = append(warnings, provider.Warning{Type: "other", Message: "'streamFunctionCallArguments' is only supported on the Vertex AI API " +
			"and will be ignored with the current Google provider " +
			"(" + name + "). See https://docs.cloud.google.com/vertex-ai/generative-ai/docs/multimodal/function-calling#streaming-fc"})
	}
	if gopts != nil && (truthy(get(gopts, "sharedRequestType")) || truthy(get(gopts, "requestType"))) {
		warnings = append(warnings, provider.Warning{Type: "other", Message: "'sharedRequestType' and 'requestType' are Vertex AI options and " +
			"are ignored with the current Google provider (" + name + ")."})
	}
	imageConfig := getObj0(gopts, "imageConfig")
	if imageConfig != nil {
		var dropped []string
		rest := jsjson.NewObject()
		for _, k := range imageConfig.Keys() {
			v, _ := imageConfig.Get(k)
			switch k {
			case "personGeneration", "prominentPeople", "imageOutputOptions":
				continue
			}
			rest.Set(k, v)
		}
		for _, k := range []string{"personGeneration", "prominentPeople", "imageOutputOptions"} {
			if notNull(imageConfig, k) {
				dropped = append(dropped, "'imageConfig."+k+"'")
			}
		}
		if len(dropped) > 0 {
			verb := "are Vertex AI options and are"
			if len(dropped) == 1 {
				verb = "is a Vertex AI option and is"
			}
			warnings = append(warnings, provider.Warning{Type: "other", Message: strings.Join(dropped, ", ") + " " + verb + " " +
				"ignored with the current Google provider (" + name + ")."})
			imageConfig = rest
		}
	}

	isGemma := strings.HasPrefix(strings.ToLower(m.modelID), "gemma-")
	isGemini3 := gemini3PrefixRe.MatchString(m.modelID)
	sys, contents, err := convertToGoogleMessages(o.Prompt, convertOptions{
		isGemmaModel:                  isGemma,
		isGemini3Model:                isGemini3,
		onWarning:                     func(w provider.Warning) { warnings = append(warnings, w) },
		providerOptionsNames:          []string{"google"},
		supportsFunctionResponseParts: isGemini3,
	})
	if err != nil {
		return nil, nil, err
	}
	gTools, gToolConfig, toolWarnings, err := prepareTools(o.Tools, o.ToolChoice, m.modelID, false)
	if err != nil {
		return nil, nil, err
	}
	resolved := resolveThinkingConfig(o.Reasoning, m.modelID, &warnings)
	var thinkingConfig any = jsjson.Undefined
	optTC := getObj0(gopts, "thinkingConfig")
	if optTC != nil || resolved != nil {
		tc := jsjson.NewObject()
		for _, src := range []*jsjson.Object{resolved, optTC} {
			if src == nil {
				continue
			}
			for _, k := range src.Keys() {
				v, _ := src.Get(k)
				tc.Set(k, v)
			}
		}
		thinkingConfig = tc
	}
	var safetySettings any = jsjson.Undefined
	if v := get(gopts, "safetySettings"); !jsjson.IsUndefined(v) && v != nil {
		safetySettings = v
	} else if th := get(gopts, "threshold"); !jsjson.IsUndefined(th) && th != nil {
		ss := make([]any, len(safetyCategories))
		for i, c := range safetyCategories {
			ss[i] = jsjson.Obj("category", c, "threshold", th)
		}
		safetySettings = ss
	}
	var toolConfig any = jsjson.Undefined
	retrieval := getObj0(gopts, "retrievalConfig")
	if !jsjson.IsUndefined(gToolConfig) || retrieval != nil {
		tc := jsjson.NewObject()
		if g, ok := gToolConfig.(*jsjson.Object); ok {
			for _, k := range g.Keys() {
				v, _ := g.Get(k)
				tc.Set(k, v)
			}
		}
		if retrieval != nil {
			tc.Set("retrievalConfig", retrieval)
		}
		toolConfig = tc
	}

	var responseMimeType, responseSchemaV any = jsjson.Undefined, jsjson.Undefined
	if rf := o.ResponseFormat; rf != nil && rf.Type == "json" {
		responseMimeType = "application/json"
		structured := true
		if v, ok := get(gopts, "structuredOutputs").(bool); ok {
			structured = v
		}
		if rf.Schema != nil && structured {
			responseSchemaV = convertJSONSchemaToOpenAPISchema(rf.Schema, true)
		}
	}
	var stop any = jsjson.Undefined
	if o.StopSequences != nil {
		ss := make([]any, len(o.StopSequences))
		for i, s := range o.StopSequences {
			ss[i] = s
		}
		stop = ss
	}
	gen := jsjson.Obj(
		"maxOutputTokens", optI(o.MaxOutputTokens),
		"temperature", optF(o.Temperature),
		"topK", optF(o.TopK),
		"topP", optF(o.TopP),
		"frequencyPenalty", optF(o.FrequencyPenalty),
		"presencePenalty", optF(o.PresencePenalty),
		"stopSequences", stop,
		"seed", optI(o.Seed),
		"responseMimeType", responseMimeType,
		"responseSchema", responseSchemaV,
	)
	if at := get(gopts, "audioTimestamp"); truthy(at) {
		gen.Set("audioTimestamp", at)
	}
	gen.Set("responseModalities", get(gopts, "responseModalities"))
	gen.Set("thinkingConfig", thinkingConfig)
	if mr := get(gopts, "mediaResolution"); truthy(mr) {
		gen.Set("mediaResolution", mr)
	}
	if imageConfig != nil {
		gen.Set("imageConfig", imageConfig)
	}
	if isGemma {
		sys = jsjson.Undefined
	}
	body := jsjson.Obj(
		"generationConfig", gen,
		"contents", contents,
		"systemInstruction", sys,
		"safetySettings", safetySettings,
		"tools", gTools,
		"toolConfig", toolConfig,
		"cachedContent", get(gopts, "cachedContent"),
		"labels", get(gopts, "labels"),
		"serviceTier", get(gopts, "serviceTier"),
	)
	return body, append(warnings, toolWarnings...), nil
}

// getObj0 is getObj tolerating a nil object.
func getObj0(o *jsjson.Object, k string) *jsjson.Object {
	if o == nil {
		return nil
	}
	return getObj(o, k)
}

func parseGoogleError(body []byte) (any, string, bool) {
	raw, err := jsjson.Decode(body)
	if err != nil {
		return nil, "", false
	}
	v, err := validate(errorDataSchema, raw)
	if err != nil {
		return nil, "", false
	}
	msg, _ := getStr(getObj(v, "error"), "message")
	return v, msg, true
}

var failedResponseHandler = providerutils.JSONErrorHandler(parseGoogleError, nil)

func (m *LanguageModel) post(ctx context.Context, o provider.CallOptions, body *jsjson.Object, suffix string) (*providerutilsResponse, error) {
	cfg, err := m.p.headers()
	if err != nil {
		return nil, err
	}
	url := m.p.baseURL + "/" + modelPath(m.modelID) + suffix
	resp, headers, err := providerutils.PostJSON(ctx, providerutils.PostJSONOptions{
		URL:     url,
		Headers: providerutils.CombineHeaders(cfg, o.Headers),
		Body:    body,
		Fetch:   m.p.s.Fetch,
		OnError: failedResponseHandler,
	})
	if err != nil {
		return nil, err
	}
	return &providerutilsResponse{resp: resp, headers: headers, url: url}, nil
}

func num(o *jsjson.Object, k string) int {
	if o == nil {
		return 0
	}
	v, _ := o.Get(k)
	f, _ := v.(float64)
	return int(f)
}

// convertUsage mirrors convertGoogleUsage.
func convertUsage(u *jsjson.Object) provider.Usage {
	if u == nil {
		return provider.Usage{}
	}
	prompt, cand, cached, thoughts := num(u, "promptTokenCount"), num(u, "candidatesTokenCount"), num(u, "cachedContentTokenCount"), num(u, "thoughtsTokenCount")
	return provider.Usage{
		InputTokens: provider.InputTokens{
			Total: provider.Int(prompt), NoCache: provider.Int(prompt - cached), CacheRead: provider.Int(cached),
		},
		OutputTokens: provider.OutputTokens{
			Total: provider.Int(cand + thoughts), Text: provider.Int(cand), Reasoning: provider.Int(thoughts),
		},
		Raw: u,
	}
}

// mapFinishReason mirrors mapGoogleFinishReason.
func mapFinishReason(raw string, hasToolCalls bool) string {
	switch raw {
	case "STOP":
		if hasToolCalls {
			return provider.FinishToolCalls
		}
		return provider.FinishStop
	case "MAX_TOKENS":
		return provider.FinishLength
	case "IMAGE_SAFETY", "RECITATION", "SAFETY", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
		return provider.FinishContentFilter
	case "MALFORMED_FUNCTION_CALL":
		return provider.FinishError
	}
	return provider.FinishOther
}

func lastSegment(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func strOr(o *jsjson.Object, k, def string) string {
	if s, ok := getStr(o, k); ok {
		return s
	}
	return def
}

// extractSources mirrors extractSources (nil when there are none).
func extractSources(gm *jsjson.Object, genID providerutils.IDGenerator) []provider.StreamPart {
	if gm == nil {
		return nil
	}
	chunks := getArr(gm, "groundingChunks")
	if chunks == nil {
		return nil
	}
	var out []provider.StreamPart
	urlSource := func(url string, o *jsjson.Object) {
		out = append(out, provider.StreamPart{Type: provider.StreamSource, SourceType: "url", ID: genID(), URL: url, Title: strOr(o, "title", "")})
	}
	for _, c := range chunks {
		ch, _ := c.(*jsjson.Object)
		if ch == nil {
			continue
		}
		if w := getObj(ch, "web"); w != nil {
			u, _ := getStr(w, "uri")
			urlSource(u, w)
		} else if im := getObj(ch, "image"); im != nil {
			u, _ := getStr(im, "sourceUri")
			urlSource(u, im)
		} else if rc := getObj(ch, "retrievedContext"); rc != nil {
			uri, _ := getStr(rc, "uri")
			store, _ := getStr(rc, "fileSearchStore")
			switch {
			case uri != "" && (strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://")):
				urlSource(uri, rc)
			case uri != "":
				mt := "application/octet-stream"
				switch {
				case strings.HasSuffix(uri, ".pdf"):
					mt = "application/pdf"
				case strings.HasSuffix(uri, ".txt"):
					mt = "text/plain"
				case strings.HasSuffix(uri, ".docx"):
					mt = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
				case strings.HasSuffix(uri, ".doc"):
					mt = "application/msword"
				case markdownRe.MatchString(uri):
					mt = "text/markdown"
				}
				out = append(out, provider.StreamPart{Type: provider.StreamSource, SourceType: "document", ID: genID(), MediaType: mt, Title: strOr(rc, "title", "Unknown Document"), Filename: lastSegment(uri)})
			case store != "":
				out = append(out, provider.StreamPart{Type: provider.StreamSource, SourceType: "document", ID: genID(), MediaType: "application/octet-stream", Title: strOr(rc, "title", "Unknown Document"), Filename: lastSegment(store)})
			}
		} else if mp := getObj(ch, "maps"); mp != nil {
			if u, _ := getStr(mp, "uri"); u != "" {
				urlSource(u, mp)
			}
		}
	}
	return out
}

func sigMeta(m *LanguageModel, part *jsjson.Object) provider.ProviderMetadata {
	if s, _ := getStr(part, "thoughtSignature"); s != "" {
		return m.wrap(jsjson.Obj("thoughtSignature", s))
	}
	return nil
}

func serverMeta(m *LanguageModel, part *jsjson.Object, id, toolType string) provider.ProviderMetadata {
	o := jsjson.NewObject()
	if s, _ := getStr(part, "thoughtSignature"); s != "" {
		o.Set("thoughtSignature", s)
	}
	o.Set("serverToolCallId", id)
	o.Set("serverToolType", toolType)
	return m.wrap(o)
}

func argsJSON(o *jsjson.Object, k string) string {
	v, ok := o.Get(k)
	if !ok || v == nil {
		return "{}"
	}
	return jsjson.MarshalString(v)
}

func orEmptyObject(o *jsjson.Object, k string) any {
	v, ok := o.Get(k)
	if !ok || v == nil {
		return jsjson.NewObject()
	}
	return v
}

func codeResult(cr *jsjson.Object) any {
	out, _ := getStr(cr, "output")
	return jsjson.Obj("outcome", get(cr, "outcome"), "output", out)
}

// DoGenerate mirrors doGenerate.
func (m *LanguageModel) DoGenerate(ctx context.Context, o provider.CallOptions) (*provider.GenerateResult, error) {
	body, warnings, err := m.getArgs(o)
	if err != nil {
		return nil, err
	}
	r, err := m.post(ctx, o, body, ":generateContent")
	if err != nil {
		return nil, err
	}
	var dummy any
	raw, err := providerutils.ReadJSONResponse(r.resp, r.url, body, &dummy)
	if err != nil {
		return nil, err
	}
	resp, err := validate(responseSchema, raw)
	if err != nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Invalid JSON response", Cause: &provider.TypeValidationError{Value: raw, Cause: err},
			StatusCode: r.resp.StatusCode, ResponseHeaders: r.headers, ResponseBody: jsjson.MarshalString(raw), URL: r.url, RequestBodyValues: body,
		}, nil)
	}
	cands := getArr(resp, "candidates")
	var cand *jsjson.Object
	if len(cands) > 0 {
		cand, _ = cands[0].(*jsjson.Object)
	}
	if cand == nil {
		// TS reads candidates[0] unguarded and throws a TypeError.
		return nil, provider.NewError("TypeError", "Cannot read properties of undefined (reading 'content')", nil)
	}
	genID := m.p.s.GenerateID
	content := []provider.Content{}
	var parts []any
	if c := getObj(cand, "content"); c != nil {
		parts = getArr(c, "parts")
	}
	usageMeta := getObj(resp, "usageMetadata")
	lastCodeID, lastServerID := "", ""
	hasLastServer := false
	for _, pv := range parts {
		part, _ := pv.(*jsjson.Object)
		if part == nil {
			continue
		}
		ec := getObj(part, "executableCode")
		if code, _ := getStr(ec0(ec), "code"); ec != nil && code != "" {
			id := genID()
			lastCodeID = id
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: "code_execution", Input: jsjson.MarshalString(ec), ProviderExecuted: provider.Bool(true)})
		} else if cr := getObj(part, "codeExecutionResult"); cr != nil {
			content = append(content, provider.Content{Type: provider.StreamToolResult, ToolCallID: lastCodeID, ToolName: "code_execution", Result: codeResult(cr)})
			lastCodeID = ""
		} else if text, ok := getStr(part, "text"); ok {
			meta := sigMeta(m, part)
			if text == "" {
				if meta != nil && len(content) > 0 {
					content[len(content)-1].ProviderMetadata = meta
				}
			} else {
				t := provider.ContentText
				if isTrue(part, "thought") {
					t = provider.ContentReasoning
				}
				content = append(content, provider.Content{Type: t, Text: text, ProviderMetadata: meta})
			}
		} else if fc := getObj(part, "functionCall"); fc != nil && notNull(fc, "name") {
			id, ok := getStr(fc, "id")
			if !ok {
				id = genID()
			}
			nm, _ := getStr(fc, "name")
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: nm, Input: argsJSON(fc, "args"), ProviderMetadata: sigMeta(m, part)})
		} else if id := getObj(part, "inlineData"); id != nil {
			t := provider.StreamFile
			if isTrue(part, "thought") {
				t = provider.StreamReasoningFile
			}
			data, _ := getStr(id, "data")
			mt, _ := getStr(id, "mimeType")
			content = append(content, provider.Content{Type: t, Data: &provider.FileData{Type: "data", Data: data}, MediaType: mt, ProviderMetadata: sigMeta(m, part)})
		} else if tc := getObj(part, "toolCall"); tc != nil {
			id, ok := getStr(tc, "id")
			if !ok {
				id = genID()
			}
			lastServerID, hasLastServer = id, true
			tt, _ := getStr(tc, "toolType")
			content = append(content, provider.Content{Type: provider.StreamToolCall, ToolCallID: id, ToolName: "server:" + tt, Input: argsJSON(tc, "args"),
				ProviderExecuted: provider.Bool(true), Dynamic: provider.Bool(true), ProviderMetadata: serverMeta(m, part, id, tt)})
		} else if tr := getObj(part, "toolResponse"); tr != nil {
			id := lastServerID
			if !hasLastServer {
				var ok bool
				if id, ok = getStr(tr, "id"); !ok {
					id = genID()
				}
			}
			tt, _ := getStr(tr, "toolType")
			content = append(content, provider.Content{Type: provider.StreamToolResult, ToolCallID: id, ToolName: "server:" + tt, Result: orEmptyObject(tr, "response"), ProviderMetadata: serverMeta(m, part, id, tt)})
			lastServerID, hasLastServer = "", false
		}
	}
	gm := getObj(cand, "groundingMetadata")
	content = append(content, extractSources(gm, genID)...)
	hasToolCalls := false
	for _, c := range content {
		if c.Type == provider.StreamToolCall && !provider.IsTrue(c.ProviderExecuted) {
			hasToolCalls = true
		}
	}
	rawFinish, _ := getStr(cand, "finishReason")
	var serviceTier any
	if usageMeta != nil {
		serviceTier = orNull(usageMeta, "serviceTier")
	}
	return &provider.GenerateResult{
		Content:      content,
		FinishReason: provider.FinishReason{Unified: mapFinishReason(rawFinish, hasToolCalls), Raw: rawFinish},
		Usage:        convertUsage(usageMeta),
		Warnings:     warnings,
		ProviderMetadata: m.wrap(jsjson.Obj(
			"promptFeedback", orNull(resp, "promptFeedback"),
			"groundingMetadata", orNull(cand, "groundingMetadata"),
			"urlContextMetadata", orNull(cand, "urlContextMetadata"),
			"safetyRatings", orNull(cand, "safetyRatings"),
			"usageMetadata", nullIfNil(usageMeta),
			"finishMessage", orNull(cand, "finishMessage"),
			"serviceTier", serviceTier,
		)),
		Request:  &provider.RequestInfo{Body: body},
		Response: &provider.ResponseInfo{Headers: r.headers, Body: raw},
	}, nil
}

func ec0(o *jsjson.Object) *jsjson.Object {
	if o == nil {
		return jsjson.NewObject()
	}
	return o
}

func nullIfNil(o *jsjson.Object) any {
	if o == nil {
		return nil
	}
	return o
}

type activeCall struct {
	id, name string
	acc      *jsonAccumulator
	meta     provider.ProviderMetadata
}

// DoStream mirrors doStream.
func (m *LanguageModel) DoStream(ctx context.Context, o provider.CallOptions) (*provider.StreamResult, error) {
	body, warnings, err := m.getArgs(o)
	if err != nil {
		return nil, err
	}
	r, err := m.post(ctx, o, body, ":streamGenerateContent?alt=sse")
	if err != nil {
		return nil, err
	}
	genID := m.p.s.GenerateID
	stream := func(yield func(provider.StreamPart) bool) {
		defer r.resp.Body.Close()
		if !yield(provider.StreamPart{Type: provider.StreamStreamStart, Warnings: warnings}) {
			return
		}
		finish := provider.FinishReason{Unified: provider.FinishOther}
		var usage *jsjson.Object
		var meta provider.ProviderMetadata
		var lastGrounding, lastURLContext any
		hasToolCalls := false
		textID, reasoningID := "", ""
		textOpen, reasoningOpen := false, false
		blockCounter := 0
		emitted := map[string]bool{}
		lastCodeID, lastServerID := "", ""
		hasLastServer := false
		var active []*activeCall
		stopped := false
		emit := func(p provider.StreamPart) bool {
			if stopped {
				return false
			}
			if !yield(p) {
				stopped = true
			}
			return !stopped
		}
		finishActive := func() {
			if len(active) == 0 {
				return
			}
			a := active[len(active)-1]
			active = active[:len(active)-1]
			finalJSON, closing := a.acc.finalize()
			if closing != "" {
				emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: a.id, Delta: closing, ProviderMetadata: a.meta})
			}
			emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: a.id, ProviderMetadata: a.meta})
			emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: a.id, ToolName: a.name, Input: finalJSON, ProviderMetadata: a.meta})
			hasToolCalls = true
		}
		closeText := func() {
			if textOpen {
				emit(provider.StreamPart{Type: provider.StreamTextEnd, ID: textID})
				textOpen = false
			}
		}
		closeReasoning := func() {
			if reasoningOpen {
				emit(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: reasoningID})
				reasoningOpen = false
			}
		}
		process := func(args []any, a *activeCall, partMeta provider.ProviderMetadata, fc *jsjson.Object) {
			pas := make([]partialArg, len(args))
			anyContinue := false
			for i, x := range args {
				pas[i] = parsePartialArg(x)
				if pas[i].willContinue {
					anyContinue = true
				}
			}
			if d := a.acc.processPartialArgs(pas); d != "" {
				emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: a.id, Delta: d, ProviderMetadata: partMeta})
			}
			if !isTrue(fc, "willContinue") && !anyContinue {
				finishActive()
			}
		}
		for ev := range providerutils.ParseJSONEventStream[any](r.resp.Body) {
			if stopped {
				return
			}
			if o.IncludeRawChunks {
				if !emit(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.RawValue}) {
					return
				}
			}
			if ev.Err != nil {
				emit(provider.StreamPart{Type: provider.StreamError, Error: ev.Err})
				continue
			}
			value, verr := validate(chunkSchema, ev.RawValue)
			if verr != nil {
				emit(provider.StreamPart{Type: provider.StreamError, Error: &provider.TypeValidationError{Value: ev.RawValue, Cause: verr}})
				continue
			}
			um := getObj(value, "usageMetadata")
			if um != nil {
				usage = um
			}
			cands := getArr(value, "candidates")
			if len(cands) == 0 {
				continue
			}
			cand, _ := cands[0].(*jsjson.Object)
			if cand == nil {
				continue
			}
			if gm := getObj(cand, "groundingMetadata"); gm != nil {
				lastGrounding = gm
			}
			if uc := getObj(cand, "urlContextMetadata"); uc != nil {
				lastURLContext = uc
			}
			for _, s := range extractSources(getObj(cand, "groundingMetadata"), genID) {
				if s.SourceType == "url" && !emitted[s.URL] {
					emitted[s.URL] = true
					emit(s)
				}
			}
			if c := getObj(cand, "content"); c != nil {
				parts := getArr(c, "parts")
				for _, pv := range parts {
					part, _ := pv.(*jsjson.Object)
					if part == nil {
						continue
					}
					ec := getObj(part, "executableCode")
					if code, _ := getStr(ec0(ec), "code"); ec != nil && code != "" {
						id := genID()
						lastCodeID = id
						emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: id, ToolName: "code_execution", Input: jsjson.MarshalString(ec), ProviderExecuted: provider.Bool(true)})
					} else if cr := getObj(part, "codeExecutionResult"); cr != nil {
						if lastCodeID != "" {
							emit(provider.StreamPart{Type: provider.StreamToolResult, ToolCallID: lastCodeID, ToolName: "code_execution", Result: codeResult(cr)})
							lastCodeID = ""
						}
					} else if text, ok := getStr(part, "text"); ok {
						pm := sigMeta(m, part)
						if text == "" {
							if pm != nil && textOpen {
								emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: textID, Delta: "", ProviderMetadata: pm})
							}
						} else if isTrue(part, "thought") {
							closeText()
							if !reasoningOpen {
								reasoningID = itoa(blockCounter)
								blockCounter++
								reasoningOpen = true
								emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: reasoningID, ProviderMetadata: pm})
							}
							emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: reasoningID, Delta: text, ProviderMetadata: pm})
						} else {
							closeReasoning()
							if !textOpen {
								textID = itoa(blockCounter)
								blockCounter++
								textOpen = true
								emit(provider.StreamPart{Type: provider.StreamTextStart, ID: textID, ProviderMetadata: pm})
							}
							emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: textID, Delta: text, ProviderMetadata: pm})
						}
					} else if inl := getObj(part, "inlineData"); inl != nil {
						closeText()
						closeReasoning()
						t := provider.StreamFile
						if isTrue(part, "thought") {
							t = provider.StreamReasoningFile
						}
						data, _ := getStr(inl, "data")
						mt, _ := getStr(inl, "mimeType")
						emit(provider.StreamPart{Type: t, MediaType: mt, Data: &provider.FileData{Type: "data", Data: data}, ProviderMetadata: sigMeta(m, part)})
					} else if tc := getObj(part, "toolCall"); tc != nil {
						id, ok := getStr(tc, "id")
						if !ok {
							id = genID()
						}
						lastServerID, hasLastServer = id, true
						tt, _ := getStr(tc, "toolType")
						emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: id, ToolName: "server:" + tt, Input: argsJSON(tc, "args"),
							ProviderExecuted: provider.Bool(true), Dynamic: provider.Bool(true), ProviderMetadata: serverMeta(m, part, id, tt)})
					} else if tr := getObj(part, "toolResponse"); tr != nil {
						id := lastServerID
						if !hasLastServer {
							var ok bool
							if id, ok = getStr(tr, "id"); !ok {
								id = genID()
							}
						}
						tt, _ := getStr(tr, "toolType")
						emit(provider.StreamPart{Type: provider.StreamToolResult, ToolCallID: id, ToolName: "server:" + tt, Result: orEmptyObject(tr, "response"), ProviderMetadata: serverMeta(m, part, id, tt)})
						lastServerID, hasLastServer = "", false
					}
				}
				for _, pv := range parts {
					part, _ := pv.(*jsjson.Object)
					if part == nil {
						continue
					}
					fc := getObj(part, "functionCall")
					if fc == nil {
						continue
					}
					pm := sigMeta(m, part)
					hasName := notNull(fc, "name")
					hasArgs := notNull(fc, "args")
					hasPartial := notNull(fc, "partialArgs")
					willCont := isTrue(fc, "willContinue")
					isStreaming := hasPartial || (hasName && willCont)
					isTerminal := !hasName && !hasArgs && !hasPartial && !notNull(fc, "willContinue")
					isComplete := hasName && hasArgs && !hasPartial
					isNoArgs := hasName && !hasArgs && !hasPartial && !willCont
					nm, _ := getStr(fc, "name")
					switch {
					case isStreaming:
						if hasName {
							id, ok := getStr(fc, "id")
							if !ok {
								id = genID()
							}
							a := &activeCall{id: id, name: nm, acc: newJSONAccumulator(), meta: pm}
							active = append(active, a)
							emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: nm, ProviderMetadata: pm})
							if hasPartial {
								process(getArr(fc, "partialArgs"), a, pm, fc)
							}
						} else if hasPartial && len(active) > 0 {
							process(getArr(fc, "partialArgs"), active[len(active)-1], pm, fc)
						}
					case isTerminal && len(active) > 0:
						finishActive()
					case isComplete:
						id, ok := getStr(fc, "id")
						if !ok {
							id = genID()
						}
						args, isStr := getStr(fc, "args")
						if !isStr {
							args = argsJSON(fc, "args")
						}
						emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: nm, ProviderMetadata: pm})
						emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: id, Delta: args, ProviderMetadata: pm})
						emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: id, ProviderMetadata: pm})
						emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: id, ToolName: nm, Input: args, ProviderMetadata: pm})
						hasToolCalls = true
					case isNoArgs:
						id, ok := getStr(fc, "id")
						if !ok {
							id = genID()
						}
						emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: nm, ProviderMetadata: pm})
						emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: id, ProviderMetadata: pm})
						emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: id, ToolName: nm, Input: "{}", ProviderMetadata: pm})
						hasToolCalls = true
					}
				}
			}
			if fr, ok := getStr(cand, "finishReason"); ok {
				finish = provider.FinishReason{Unified: mapFinishReason(fr, hasToolCalls), Raw: fr}
				var tier any
				if usage != nil {
					tier = orNull(usage, "serviceTier")
				}
				meta = m.wrap(jsjson.Obj(
					"promptFeedback", orNull(value, "promptFeedback"),
					"groundingMetadata", lastGrounding,
					"urlContextMetadata", lastURLContext,
					"safetyRatings", orNull(cand, "safetyRatings"),
					"usageMetadata", nullIfNil(um),
					"finishMessage", orNull(cand, "finishMessage"),
					"serviceTier", tier,
				))
			}
		}
		if stopped {
			return
		}
		closeText()
		closeReasoning()
		u := convertUsage(usage)
		emit(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &finish, Usage: &u, ProviderMetadata: meta})
	}
	return &provider.StreamResult{
		Stream:   iter.Seq[provider.StreamPart](stream),
		Request:  &provider.RequestInfo{Body: body},
		Response: &provider.ResponseInfo{Headers: r.headers},
	}, nil
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type providerutilsResponse struct {
	resp    *http.Response
	headers map[string]string
	url     string
}
