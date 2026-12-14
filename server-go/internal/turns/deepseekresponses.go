package turns

// DeepSeek's Responses transport, ported from electron/deepseek-language-model.ts
// (createDeepSeekLanguageModel's Responses branch): createOpenAI(...).responses
// with a fetch that reorders the request input and translates DeepSeek's
// reasoning_text wire format to OpenAI's reasoning_summary_text, wrapped so
// every call carries the DeepSeek reasoning options and store=false.

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/openai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

const deepSeekDefaultResponsesBaseURL = "https://api.deepseek.com"

// newDeepSeekResponsesModel is createDeepSeekLanguageModel's Responses branch.
func newDeepSeekResponsesModel(apiKey *string, baseURL, modelID string, fetch providerutils.FetchFunc) provider.LanguageModel {
	if baseURL == "" {
		baseURL = deepSeekDefaultResponsesBaseURL
	}
	m := openai.New(openai.Settings{APIKey: apiKey, BaseURL: baseURL, Fetch: deepSeekResponsesFetch(fetch)}).Responses(modelID)
	return deepSeekResponsesModel{m}
}

// mapDeepSeekReasoningEffort is deepseek-language-model.ts's
// mapDeepSeekReasoningEffort ("" = undefined).
func mapDeepSeekReasoningEffort(effort string) string {
	switch effort {
	case "off", "none":
		return "none"
	case "minimal", "low":
		return "low"
	case "medium", "high", "xhigh":
		return "high"
	case "max", "ultra", "persistent":
		return "max"
	}
	return ""
}

// deepSeekResponsesModel is makeDeepSeekResponsesStateless.
type deepSeekResponsesModel struct{ provider.LanguageModel }

func (m deepSeekResponsesModel) DoGenerate(ctx context.Context, opts provider.CallOptions) (*provider.GenerateResult, error) {
	return m.LanguageModel.DoGenerate(ctx, withDeepSeekResponsesOptions(opts))
}

func (m deepSeekResponsesModel) DoStream(ctx context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	return m.LanguageModel.DoStream(ctx, withDeepSeekResponsesOptions(opts))
}

// withDeepSeekResponsesOptions: providerOptions.openai becomes
// {...reasoning, ...openai, store: false}, where reasoning comes from the
// transport-neutral providerOptions.deepseek.
func withDeepSeekResponsesOptions(opts provider.CallOptions) provider.CallOptions {
	po := provider.ProviderOptions{}
	for k, v := range opts.ProviderOptions {
		po[k] = v
	}
	out := jsjson.NewObject()
	if ds := po["deepseek"]; ds != nil {
		var thinking *jsjson.Object
		if t, ok := ds.Get("thinking"); ok {
			thinking, _ = t.(*jsjson.Object)
		}
		effort := ""
		if tt, _ := thinking.Get("type"); tt == "disabled" {
			effort = "none"
		} else {
			re, _ := ds.Get("reasoningEffort")
			s, _ := re.(string)
			effort = mapDeepSeekReasoningEffort(s)
		}
		if effort != "" {
			out.Set("reasoningEffort", effort)
			out.Set("forceReasoning", true)
			out.Set("systemMessageMode", "system")
			out.Set("reasoningSummary", nil)
		}
	}
	if oa := po["openai"]; oa != nil {
		for _, k := range oa.Keys() {
			v, _ := oa.Get(k)
			out.Set(k, v)
		}
	}
	out.Set("store", false)
	po["openai"] = out
	opts.ProviderOptions = po
	return opts
}

const deepSeekReasoningSummaryIndex = 0.0

// normalizeDeepSeekReasoningItem: a reasoning item with content and no
// summary gets its reasoning_text parts as summary_text.
func normalizeDeepSeekReasoningItem(item any) any {
	o, ok := item.(*jsjson.Object)
	if !ok {
		return item
	}
	if t, _ := o.Get("type"); t != "reasoning" {
		return item
	}
	c, _ := o.Get("content")
	content, ok := c.([]any)
	if !ok {
		return item
	}
	if s, _ := o.Get("summary"); s != nil {
		if arr, ok := s.([]any); ok && len(arr) > 0 {
			return item
		}
	}
	summary := []any{}
	for _, p := range content {
		po, ok := p.(*jsjson.Object)
		if !ok {
			continue
		}
		if t, _ := po.Get("type"); t != "reasoning_text" {
			continue
		}
		text, ok := po.Get("text")
		if s, isStr := text.(string); ok && isStr {
			summary = append(summary, jsjson.Obj("type", "summary_text", "text", s))
		}
	}
	n := o.Clone()
	n.Set("summary", summary)
	return n
}

// translateDeepSeekResponsesChunk returns chunk itself when unchanged.
func translateDeepSeekResponsesChunk(chunk any) any {
	o, ok := chunk.(*jsjson.Object)
	if !ok {
		return chunk
	}
	t, ok := o.Get("type")
	ts, isStr := t.(string)
	if !ok || !isStr {
		return chunk
	}
	switch ts {
	case "response.reasoning_text.delta":
		n := o.Clone()
		n.Set("type", "response.reasoning_summary_text.delta")
		n.Set("summary_index", deepSeekReasoningSummaryIndex)
		return n
	case "response.reasoning_text.done":
		n := o.Clone()
		n.Set("type", "response.reasoning_summary_part.done")
		n.Set("summary_index", deepSeekReasoningSummaryIndex)
		return n
	case "response.output_item.done":
		item, _ := o.Get("item")
		n := o.Clone()
		n.Set("item", normalizeDeepSeekReasoningItem(item))
		return n
	}
	return chunk
}

// translateDeepSeekResponsesBody returns body itself when it has no output array.
func translateDeepSeekResponsesBody(body any) any {
	o, ok := body.(*jsjson.Object)
	if !ok {
		return body
	}
	ov, _ := o.Get("output")
	output, ok := ov.([]any)
	if !ok {
		return body
	}
	mapped := make([]any, len(output))
	for i, it := range output {
		mapped[i] = normalizeDeepSeekReasoningItem(it)
	}
	n := o.Clone()
	n.Set("output", mapped)
	return n
}

func translateDeepSeekSseLine(line string) string {
	if strings.HasPrefix(line, "event: response.reasoning_text.delta") {
		return "event: response.reasoning_summary_text.delta"
	}
	if strings.HasPrefix(line, "event: response.reasoning_text.done") {
		return "event: response.reasoning_summary_part.done"
	}
	if !strings.HasPrefix(line, "data: ") {
		return line
	}
	payload := line[len("data: "):]
	if !strings.HasPrefix(payload, "{") {
		return line
	}
	parsed, err := jsjson.DecodeString(payload)
	if err != nil {
		return line
	}
	translated := translateDeepSeekResponsesChunk(parsed)
	if translated == parsed {
		return line
	}
	b, err := jsjson.Marshal(translated)
	if err != nil {
		return line
	}
	return "data: " + string(b)
}

// deepSeekSseTranslator is createDeepSeekSseTranslator: line by line, a
// trailing \r dropped, the unterminated tail translated as is.
func deepSeekSseTranslator(body io.ReadCloser) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		r := bufio.NewReader(body)
		var err error
		for {
			var line string
			line, err = r.ReadString('\n')
			if strings.HasSuffix(line, "\n") {
				l := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
				if _, werr := io.WriteString(pw, translateDeepSeekSseLine(l)+"\n"); werr != nil {
					err = werr
					break
				}
			} else if line != "" {
				if _, werr := io.WriteString(pw, translateDeepSeekSseLine(line)); werr != nil {
					err = werr
					break
				}
			}
			if err != nil {
				break
			}
		}
		if err == io.EOF {
			err = nil
		}
		pw.CloseWithError(err)
	}()
	return readCloser{Reader: pr, close: func() error {
		pr.Close()
		return body.Close()
	}}
}

type readCloser struct {
	io.Reader
	close func() error
}

func (r readCloser) Close() error { return r.close() }

// reorderDeepSeekResponsesInput moves a message item that interrupts a
// pending function_call batch to just before that batch (DeepSeek requires
// each call's output to follow the batch directly). Reports whether anything
// moved; input is returned unchanged otherwise.
func reorderDeepSeekResponsesInput(input []any) ([]any, bool) {
	out := make([]any, 0, len(input))
	pending := map[string]bool{}
	batchStart := -1
	moved := false
	for _, item := range input {
		rec, _ := item.(*jsjson.Object)
		typ, _ := rec.Get("type")
		callID, _ := rec.Get("call_id")
		cid, hasCID := callID.(string)
		role, _ := rec.Get("role")
		_, roleIsStr := role.(string)
		switch {
		case rec != nil && typ == "function_call" && hasCID:
			if len(pending) == 0 {
				batchStart = len(out)
			}
			pending[cid] = true
			out = append(out, item)
		case rec != nil && typ == "function_call_output" && hasCID:
			delete(pending, cid)
			out = append(out, item)
		case len(pending) > 0 && rec != nil && (typ == "message" || typ == "reasoning" || roleIsStr):
			out = append(out, nil)
			copy(out[batchStart+1:], out[batchStart:])
			out[batchStart] = item
			batchStart++
			moved = true
		default:
			out = append(out, item)
		}
	}
	if !moved {
		return input, false
	}
	return out, true
}

// reorderDeepSeekRequestBody is withReorderedRequestBody: the body re-encoded
// only when an item moved.
func reorderDeepSeekRequestBody(body []byte) ([]byte, bool) {
	parsed, err := jsjson.Decode(body)
	if err != nil {
		return body, false
	}
	o, ok := parsed.(*jsjson.Object)
	if !ok {
		return body, false
	}
	iv, _ := o.Get("input")
	input, ok := iv.([]any)
	if !ok {
		return body, false
	}
	next, moved := reorderDeepSeekResponsesInput(input)
	if !moved {
		return body, false
	}
	n := o.Clone()
	n.Set("input", next)
	b, err := jsjson.Marshal(n)
	if err != nil {
		return body, false
	}
	return b, true
}

// deepSeekResponsesFetch is createDeepSeekResponsesFetch.
func deepSeekResponsesFetch(base providerutils.FetchFunc) providerutils.FetchFunc {
	if base == nil {
		base = providerutils.DefaultFetch
	}
	return func(req *http.Request) (*http.Response, error) {
		if req.Body != nil && req.Body != http.NoBody {
			raw, err := io.ReadAll(req.Body)
			req.Body.Close()
			if err != nil {
				return nil, err
			}
			if next, ok := reorderDeepSeekRequestBody(raw); ok {
				raw = next
			}
			body := raw
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
			req.ContentLength = int64(len(body))
			if req.Header.Get("Content-Length") != "" {
				req.Header.Set("Content-Length", strconv.Itoa(len(body)))
			}
		}
		resp, err := base(req)
		if err != nil || resp == nil || resp.StatusCode < 200 || resp.StatusCode > 299 || resp.Body == nil || resp.Body == http.NoBody {
			return resp, err
		}
		ct := resp.Header.Get("Content-Type")
		switch {
		case strings.Contains(ct, "text/event-stream"):
			resp.Body = deepSeekSseTranslator(resp.Body)
		case strings.Contains(ct, "application/json"):
			text, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if rerr != nil {
				return nil, rerr
			}
			if parsed, derr := jsjson.Decode(text); derr == nil {
				if b, merr := jsjson.Marshal(translateDeepSeekResponsesBody(parsed)); merr == nil {
					text = b
				}
			}
			resp.Body = io.NopCloser(bytes.NewReader(text))
		default:
			return resp, nil
		}
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
		return resp, nil
	}
}
