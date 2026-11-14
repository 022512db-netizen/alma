package turns

import (
	"context"
	"encoding/json"
	"iter"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// B5: electron/tools/hostedProviderTools.ts. getAIModel wraps every non-ACP
// chat model with it (outermost, after withUniversalMultimodalInput), so
// every Go turn model gets it too. Undeclared provider-executed calls become
// dynamic, unflagged server-side calls (xAI names, freeform custom calls)
// are flagged and closed, and a hosted image result's base64 is persisted
// (persistInlineDataUrlToCache, through Node) and replaced by its URL.

// hostedImagePersist writes decoded image bytes to the gallery cache and
// returns the URL Alma serves them from ("" = not persisted).
type hostedImagePersist func(base64, mediaType string) string

var base64ImageMagic = [][2]string{
	{"iVBORw0KGgo", "image/png"},
	{"/9j/", "image/jpeg"},
	{"R0lGODdh", "image/gif"},
	{"R0lGODlh", "image/gif"},
	{"UklGR", "image/webp"},
}

var imageResultKeys = []string{"result", "b64_json", "image_base64", "image", "data"}

const minImageBase64Length = 512

// sniffBase64ImageMediaType is sniffBase64ImageMediaType (lengths in UTF-16
// units, as JS counts them; base64 is ASCII, so bytes == units there).
func sniffBase64ImageMediaType(b64 string) string {
	if utf16Len(b64) < minImageBase64Length {
		return ""
	}
	for _, m := range base64ImageMagic {
		if strings.HasPrefix(b64, m[0]) {
			return m[1]
		}
	}
	return ""
}

// asJSObject returns a tool result as a JS-ordered object (nil when it is
// not a plain object).
func asJSObject(v any) *jsjson.Object {
	switch x := v.(type) {
	case nil:
		return nil
	case *jsjson.Object:
		return x
	case []any, string, bool, float64, json.Number, int, int64:
		return nil
	}
	b, err := jsjson.Marshal(v)
	if err != nil {
		return nil
	}
	d, err := jsjson.Decode(b)
	if err != nil {
		return nil
	}
	o, _ := d.(*jsjson.Object)
	return o
}

// rewriteHostedImageResult is rewriteHostedImageResult: nil when the result
// carries no image (leave it untouched).
func rewriteHostedImageResult(result any, persist hostedImagePersist) *jsjson.Object {
	rec := asJSObject(result)
	if rec == nil {
		return nil
	}
	for _, key := range imageResultKeys {
		raw, _ := rec.Get(key)
		value, ok := raw.(string)
		if !ok {
			continue
		}
		b64 := value
		if strings.HasPrefix(value, "data:") {
			// value.slice(value.indexOf(',') + 1): no comma slices from 0.
			b64 = value[strings.Index(value, ",")+1:]
		}
		mediaType := sniffBase64ImageMediaType(b64)
		if mediaType == "" {
			continue
		}
		url := persist(b64, mediaType)
		if url == "" {
			return nil
		}
		rest := rec.Clone()
		rest.Delete(key)
		rest.Set("image_url", url)
		rest.Set("mime_type", mediaType)
		rest.Set("bytes", int(math.Floor(float64(utf16Len(b64))*3/4)))
		return rest
	}
	return nil
}

func declaredToolNames(params provider.CallOptions) map[string]bool {
	names := map[string]bool{}
	for _, t := range params.Tools {
		if t.Name != "" {
			names[t.Name] = true
		}
	}
	return names
}

var xaiServerToolNames = map[string]bool{
	"x_search": true, "x_keyword_search": true, "x_semantic_search": true, "x_user_search": true,
	"x_thread_fetch": true, "view_x_video": true, "browse_page": true, "web_search_with_snippets": true,
	"code_execution": true,
}

// freeformInner returns the string a JSON string-literal input holds.
func freeformInner(input string) (string, bool) {
	text := jsonx.TrimJS(input)
	if !strings.HasPrefix(text, `"`) {
		return "", false
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func isTrue(b *bool) bool { return b != nil && *b }

func isUnflaggedServerToolCall(p provider.StreamPart, declared map[string]bool) bool {
	if isTrue(p.ProviderExecuted) || declared[p.ToolName] {
		return false
	}
	if xaiServerToolNames[p.ToolName] {
		return true
	}
	_, ok := freeformInner(p.Input)
	return ok
}

func unwrapFreeformInput(input string) string {
	inner, ok := freeformInner(input)
	if !ok {
		return input
	}
	if v, err := jsonx.Parse([]byte(inner)); err == nil {
		if _, isObj := jsonx.AsObject(v); isObj {
			return inner
		}
	}
	o := jsonx.NewObject()
	o.Set("input", inner)
	return jsonx.MarshalString(o)
}

func ptrTrue() *bool { t := true; return &t }

func asServerToolCall(p provider.StreamPart) provider.StreamPart {
	p.Input = unwrapFreeformInput(p.Input)
	p.ProviderExecuted = ptrTrue()
	p.Dynamic = ptrTrue()
	return p
}

func serverToolResult(call provider.StreamPart) provider.StreamPart {
	return provider.StreamPart{
		Type:       provider.StreamToolResult,
		ToolCallID: call.ToolCallID,
		ToolName:   call.ToolName,
		Result:     jsjson.Obj("status", "completed"),
		Dynamic:    ptrTrue(),
	}
}

func settledFinishReason(fr *provider.FinishReason) *provider.FinishReason {
	if fr != nil && fr.Unified == provider.FinishToolCalls {
		n := *fr
		n.Unified = provider.FinishStop
		return &n
	}
	return fr
}

func needsDynamicPassthrough(p provider.StreamPart, declared map[string]bool) bool {
	return isTrue(p.ProviderExecuted) && !isTrue(p.Dynamic) && !declared[p.ToolName]
}

func normalizeToolCall(p provider.StreamPart, declared map[string]bool) provider.StreamPart {
	if needsDynamicPassthrough(p, declared) {
		p.Dynamic = ptrTrue()
	}
	return p
}

func normalizeToolResult(p provider.StreamPart, declared map[string]bool, persist hostedImagePersist) provider.StreamPart {
	next := p
	if !isTrue(p.Dynamic) && !declared[p.ToolName] {
		next.Dynamic = ptrTrue()
	}
	if !isTrue(p.IsError) {
		if rewritten := rewriteHostedImageResult(p.Result, persist); rewritten != nil {
			next.Result = rewritten
		}
	}
	return next
}

// withHostedProviderTools wraps m with the hosted-tool middleware.
func withHostedProviderTools(m provider.LanguageModel, persist hostedImagePersist) provider.LanguageModel {
	return ai.WrapLanguageModel(ai.WrapLanguageModelOptions{Model: m, Middleware: []ai.LanguageModelMiddleware{{
		WrapGenerate: func(_ context.Context, w ai.WrapCall) (*provider.GenerateResult, error) {
			res, err := w.DoGenerate()
			if err != nil || res == nil {
				return res, err
			}
			declared := declaredToolNames(w.Params)
			var serverCalls []provider.StreamPart
			clientCalls := 0
			content := make([]provider.Content, 0, len(res.Content))
			for _, part := range res.Content {
				switch part.Type {
				case provider.StreamToolCall:
					if isUnflaggedServerToolCall(part, declared) {
						call := asServerToolCall(part)
						serverCalls = append(serverCalls, call)
						content = append(content, call)
						continue
					}
					call := normalizeToolCall(part, declared)
					if !isTrue(call.ProviderExecuted) {
						clientCalls++
					}
					content = append(content, call)
				case provider.StreamToolResult:
					content = append(content, normalizeToolResult(part, declared, persist))
				default:
					content = append(content, part)
				}
			}
			out := *res
			out.Content = content
			if len(serverCalls) == 0 {
				return &out, nil
			}
			answered := map[string]bool{}
			for _, p := range content {
				if p.Type == provider.StreamToolResult {
					answered[p.ToolCallID] = true
				}
			}
			for _, call := range serverCalls {
				if !answered[call.ToolCallID] {
					out.Content = append(out.Content, serverToolResult(call))
				}
			}
			if clientCalls == 0 {
				out.FinishReason = *settledFinishReason(&out.FinishReason)
			}
			return &out, nil
		},
		WrapStream: func(_ context.Context, w ai.WrapCall) (*provider.StreamResult, error) {
			res, err := w.DoStream()
			if err != nil || res == nil {
				return res, err
			}
			out := *res
			out.Stream = hostedToolStream(res.Stream, declaredToolNames(w.Params), persist)
			return &out, nil
		},
	}}})
}

// hostedToolStream is wrapStream's TransformStream.
func hostedToolStream(src iter.Seq[provider.StreamPart], declared map[string]bool, persist hostedImagePersist) iter.Seq[provider.StreamPart] {
	return func(yield func(provider.StreamPart) bool) {
		// Held input chunks per tool id, in first-seen order (a JS Map).
		held := map[string][]provider.StreamPart{}
		var heldOrder []string
		// Server-side calls still without a result, in insertion order.
		unanswered := map[string]provider.StreamPart{}
		var unansweredOrder []string
		serverCalls, clientCalls := 0, 0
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
		release := func(id string, serverSide bool) {
			chunks, ok := held[id]
			if !ok {
				return
			}
			delete(held, id)
			for i, h := range heldOrder {
				if h == id {
					heldOrder = append(heldOrder[:i], heldOrder[i+1:]...)
					break
				}
			}
			for _, c := range chunks {
				if serverSide && c.Type == provider.StreamToolInputStart {
					c.ProviderExecuted = ptrTrue()
					c.Dynamic = ptrTrue()
				}
				if !emit(c) {
					return
				}
			}
		}
		settle := func() {
			for _, id := range append([]string(nil), heldOrder...) {
				release(id, false)
			}
			for _, id := range unansweredOrder {
				if call, ok := unanswered[id]; ok {
					emit(serverToolResult(call))
				}
			}
			unanswered = map[string]provider.StreamPart{}
			unansweredOrder = nil
		}
		for chunk := range src {
			if stopped {
				return
			}
			switch chunk.Type {
			case provider.StreamToolInputStart:
				if !isTrue(chunk.ProviderExecuted) && !declared[chunk.ToolName] {
					if _, ok := held[chunk.ID]; !ok {
						heldOrder = append(heldOrder, chunk.ID)
					}
					held[chunk.ID] = []provider.StreamPart{chunk}
					continue
				}
			case provider.StreamToolInputDelta, provider.StreamToolInputEnd:
				if chunks, ok := held[chunk.ID]; ok {
					held[chunk.ID] = append(chunks, chunk)
					continue
				}
			case provider.StreamToolCall:
				if isUnflaggedServerToolCall(chunk, declared) {
					release(chunk.ToolCallID, true)
					call := asServerToolCall(chunk)
					if _, ok := unanswered[call.ToolCallID]; !ok {
						unansweredOrder = append(unansweredOrder, call.ToolCallID)
					}
					unanswered[call.ToolCallID] = call
					serverCalls++
					emit(call)
					continue
				}
				release(chunk.ToolCallID, false)
				call := normalizeToolCall(chunk, declared)
				if !isTrue(call.ProviderExecuted) {
					clientCalls++
				}
				emit(call)
				continue
			case provider.StreamToolResult:
				if _, ok := unanswered[chunk.ToolCallID]; ok {
					delete(unanswered, chunk.ToolCallID)
					for i, id := range unansweredOrder {
						if id == chunk.ToolCallID {
							unansweredOrder = append(unansweredOrder[:i], unansweredOrder[i+1:]...)
							break
						}
					}
				}
				emit(normalizeToolResult(chunk, declared, persist))
				continue
			case provider.StreamFinish:
				settle()
				if serverCalls > 0 && clientCalls == 0 {
					chunk.FinishReason = settledFinishReason(chunk.FinishReason)
				}
				emit(chunk)
				continue
			}
			emit(chunk)
		}
		if !stopped {
			settle()
		}
	}
}
