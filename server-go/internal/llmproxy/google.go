package llmproxy

// google.go: the Anthropic route for a Google provider
// (electron/google-anthropic-proxy.ts, handleAnthropicApiViaGoogle): the
// Messages request becomes a Gemini generateContent call, sent with
// globalThis.fetch, and the answer is read back as a Messages answer.

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// GoogleInGo: ALMA_NODE_PROXY_GOOGLE=1 leaves a Google provider's
// Anthropic-route requests to Node, as before G277.
func GoogleInGo() bool { return os.Getenv("ALMA_NODE_PROXY_GOOGLE") != "1" }

const (
	googleDefaultBase = "https://generativelanguage.googleapis.com/v1beta"
	geminiTruncated   = "Upstream stream ended before a finish reason"
)

// googleBaseURL is resolveProxyRoute's base for a Google provider on the
// Anthropic route.
func googleBaseURL(v any) string {
	if b, _ := v.(string); b != "" {
		return b
	}
	return googleDefaultBase
}

// googleAnswer is serveViaGoogle up to its fetch: the converted request.
// nil when Go would build another URL or body than Node.
func (p *Preparer) googleAnswer(a *anthReq, baseURL, apiKey string) *jsonx.Object {
	gr, ok := geminiRequest(a)
	if !ok {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	if !simpleBaseURL(base + "/models/" + a.model) {
		return nil
	}
	endpoint := "generateContent"
	if a.stream {
		endpoint = "streamGenerateContent"
	}
	u := base + "/models/" + a.model + ":" + endpoint
	p.logf("[Google Anthropic Proxy] Model: %s, Stream: %t", a.model, a.stream)
	p.logf("[Google Anthropic Proxy] API URL: %s", u)
	if a.stream {
		u += "?alt=sse"
	}
	p.logf("[Anthropic API] Go serves the Google request (stream: %t)", a.stream)
	return obj("kind", "go", "route", "google", "stream", a.stream, "model", a.model, "request", obj(
		"url", u,
		"headers", []any{[]any{"Content-Type", "application/json"}, []any{"x-goog-api-key", apiKey}},
		"body", jsonx.MarshalString(gr),
	))
}

// geminiRequest is convertAnthropicToGemini.
func geminiRequest(a *anthReq) (*jsonx.Object, bool) {
	contents := []any{}
	names := map[string]string{}
	hasSys := a.sysOn
	sysText := a.sysText
	seenConv := false
	var pendingSys []string
	flushPendingSys := func() {
		if len(pendingSys) == 0 {
			return
		}
		sysParts := make([]any, 0, len(pendingSys))
		for _, text := range pendingSys {
			sysParts = append(sysParts, obj("text", text))
		}
		if len(contents) > 0 {
			if last, ok := contents[len(contents)-1].(*jsonx.Object); ok && last.Val("role") == "user" {
				if parts, ok := last.Val("parts").([]any); ok {
					last.Set("parts", append(parts, sysParts...))
					pendingSys = pendingSys[:0]
					return
				}
			}
		}
		contents = append(contents, obj("role", "user", "parts", sysParts))
		pendingSys = pendingSys[:0]
	}
	for _, m := range a.messages {
		if m.role == "system" {
			text := systemMsgText(m)
			if text == "" {
				continue
			}
			if !seenConv {
				if hasSys && sysText != "" {
					sysText = sysText + "\n\n" + text
				} else {
					sysText = text
				}
				hasSys = true
			} else {
				pendingSys = append(pendingSys, text)
			}
			continue
		}
		seenConv = true
		parts := []any{}
		hasFuncResp := false
		if m.isText {
			parts = append(parts, obj("text", m.text))
		} else {
			for _, b := range m.blocks {
				switch t := b.Val("type"); {
				case t == "text":
					parts = append(parts, obj("text", b.Val("text")))
				case m.role == "user" && t == "image":
					src := asObj(b.Val("source"))
					parts = append(parts, obj("inlineData", obj("mimeType", src.Val("media_type"), "data", src.Val("data"))))
				case m.role == "user" && t == "tool_result":
					useID, _ := b.Val("tool_use_id").(string)
					name := names[useID]
					if name == "" {
						name = "unknown_tool"
					}
					text, ok := toolResultText(b)
					if !ok {
						return nil, false
					}
					if b.Val("is_error") == true {
						// The chat conversion's prefix; Gemini's has none.
						text = strings.TrimPrefix(text, "Error: ")
					}
					hasFuncResp = true
					parts = append(parts, obj("functionResponse", obj("name", name, "response", obj("content", text))))
				case m.role == "assistant" && t == "tool_use":
					id, _ := b.Val("id").(string)
					names[id], _ = b.Val("name").(string)
					parts = append(parts, obj("functionCall", obj("name", b.Val("name"), "args", b.Val("input"))))
				}
			}
		}
		if len(parts) > 0 {
			if m.role == "user" {
				if len(pendingSys) > 0 {
					sysParts := make([]any, 0, len(pendingSys))
					for _, text := range pendingSys {
						sysParts = append(sysParts, obj("text", text))
					}
					if hasFuncResp {
						parts = append(parts, sysParts...)
					} else {
						parts = append(sysParts, parts...)
					}
					pendingSys = pendingSys[:0]
				}
				contents = append(contents, obj("role", "user", "parts", parts))
			} else {
				flushPendingSys()
				contents = append(contents, obj("role", "model", "parts", parts))
			}
		}
	}
	flushPendingSys()
	req := obj("contents", contents)
	if hasSys {
		req.Set("systemInstruction", obj("parts", []any{obj("text", sysText)}))
	}
	req.Set("generationConfig", obj("maxOutputTokens", a.maxTokens, "temperature", a.temp, "topP", a.topP,
		"topK", a.topK, "stopSequences", a.stop))
	if len(a.tools) > 0 {
		decls := make([]any, 0, len(a.tools))
		for _, t := range a.tools {
			desc, has := t.Get("description")
			if !has {
				desc = undefined
			}
			params, ok := geminiSchema(t.Val("input_schema"))
			if !ok {
				return nil, false
			}
			decls = append(decls, obj("name", t.Val("name"), "description", desc, "parameters", params))
		}
		req.Set("tools", []any{obj("functionDeclarations", decls)})
	}
	return req, true
}

func objectish(v any) bool {
	switch x := v.(type) {
	case *jsonx.Object:
		return x != nil
	case []any:
		return true
	}
	return false
}

// geminiSchema is transformSchemaForGemini; false when JS would build
// another object (a "__proto__" property sets the prototype instead).
func geminiSchema(v any) (*jsonx.Object, bool) {
	out := jsonx.NewObject()
	o, isObj := v.(*jsonx.Object)
	if !isObj || o == nil {
		// An array: none of the names are `in` it.
		return out, true
	}
	for _, k := range []string{"type", "description", "enum", "nullable", "format", "required"} {
		if x, ok := o.Get(k); ok {
			out.Set(k, x)
		}
	}
	if props, ok := o.Get("properties"); ok && objectish(props) {
		po := jsonx.NewObject()
		var keys []string
		var vals []any
		switch x := props.(type) {
		case *jsonx.Object:
			for _, k := range x.Keys() {
				keys, vals = append(keys, k), append(vals, x.Val(k))
			}
		case []any:
			for i, e := range x {
				keys, vals = append(keys, strconv.Itoa(i)), append(vals, e)
			}
		}
		for i, k := range keys {
			if !objectish(vals[i]) {
				continue
			}
			if k == "__proto__" {
				return nil, false
			}
			s, ok := geminiSchema(vals[i])
			if !ok {
				return nil, false
			}
			po.Set(k, s)
		}
		out.Set("properties", po)
	}
	if items, ok := o.Get("items"); ok && objectish(items) {
		s, ok := geminiSchema(items)
		if !ok {
			return nil, false
		}
		out.Set("items", s)
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		arr, ok := o.Val(k).([]any)
		if !ok {
			continue
		}
		mapped := make([]any, len(arr))
		for i, e := range arr {
			if !objectish(e) {
				mapped[i] = e
				continue
			}
			s, ok := geminiSchema(e)
			if !ok {
				return nil, false
			}
			mapped[i] = s
		}
		out.Set(k, mapped)
	}
	return out, true
}

// serveGoogle is serveViaGoogle past its conversion.
func (c *conv) serveGoogle(w http.ResponseWriter, r *http.Request, stream bool, model string, req providers.StreamRequest) {
	messageID := uniqueID("msg")
	if !stream {
		msg, err := c.googleNonStream(model, messageID, req)
		if err != nil {
			httpx.JSON(w, r, http.StatusInternalServerError, anthropicError(err))
			return
		}
		httpx.JSON(w, r, http.StatusOK, msg)
		return
	}
	out := startSSE(w)
	emit := func(ev *jsonx.Object) {
		t, _ := ev.Val("type").(string)
		out.write("event: " + t + "\n")
		out.write("data: " + string(jsonx.Marshal(ev)) + "\n\n")
	}
	if err := c.googleStream(model, messageID, req, emit); err != nil {
		emit(anthropicError(err))
	}
}

// bareFetch is fetchFn (globalThis.fetch) with the client's signal.
func (c *conv) bareFetch(req providers.StreamRequest) (*providers.StreamResponse, error) {
	res, err := c.svc.Fetch.Bare(c.ctx, req)
	if err == nil {
		return res, nil
	}
	if msg, ok := providers.FetchFailure(err); ok {
		return nil, newErr(msg)
	}
	if c.ctx.Err() != nil {
		return nil, newErr("This operation was aborted")
	}
	return nil, newErr(err.Error())
}

func (c *conv) googleAPIError(res *providers.StreamResponse) error {
	text, err := c.readText(res)
	if err != nil {
		return err
	}
	return newErr("API error: " + strconv.Itoa(res.Status) + " - " + text)
}

// googleStream is serveViaGoogle's streaming branch.
func (c *conv) googleStream(model, messageID string, req providers.StreamRequest, emit func(*jsonx.Object)) (err error) {
	defer recoverJS(&err)
	res, err := c.bareFetch(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if !res.OK() {
		return c.googleAPIError(res)
	}
	emit(messageStart(messageID, model))
	if res.Status == http.StatusNoContent || res.Status == http.StatusResetContent {
		return newErr("No response body")
	}

	index := 0
	inText := false
	var inputTokens, outputTokens any = 0, 0
	stop := "end_turn"
	finished := false
	chunk := func(ch any) {
		// Each line's own try: a throw drops the rest of the line only.
		defer func() {
			if p := recover(); p != nil {
				if _, ok := p.(jsThrow); !ok {
					panic(p)
				}
			}
		}()
		if um := get(ch, "usageMetadata"); truthy(um) {
			inputTokens = or(get(um, "promptTokenCount"), 0)
			outputTokens = or(get(um, "candidatesTokenCount"), 0)
		}
		cands := get(ch, "candidates")
		if !truthy(cands) || !(toNum(get(cands, "length")) > 0) {
			return
		}
		cand := get(cands, "0")
		if fr := get(cand, "finishReason"); truthy(fr) {
			finished = true
			switch fr {
			case "MAX_TOKENS":
				stop = "max_tokens"
			case "STOP":
				stop = "end_turn"
			}
		}
		parts := opt(get(cand, "content"), "parts")
		if !truthy(parts) {
			return
		}
		for _, part := range iterate(parts, "candidate.content.parts") {
			if text := get(part, "text"); truthy(text) {
				if !inText {
					emit(obj("type", "content_block_start", "index", index, "content_block", obj("type", "text", "text", "")))
					inText = true
				}
				emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "text_delta", "text", text)))
			} else if fc := get(part, "functionCall"); truthy(fc) {
				if inText {
					emit(obj("type", "content_block_stop", "index", index))
					index++
					inText = false
				}
				stop = "tool_use"
				emit(obj("type", "content_block_start", "index", index, "content_block",
					obj("type", "tool_use", "id", uniqueID("toolu"), "name", get(fc, "name"), "input", jsonx.NewObject())))
				input := jsonx.MarshalString(or(get(fc, "args"), jsonx.NewObject()))
				emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "input_json_delta", "partial_json", input)))
				emit(obj("type", "content_block_stop", "index", index))
				index++
			}
		}
	}

	cr := newChunkReader(res.Body)
	defer cr.stop()
	var dec textStream
	buffer := ""
read:
	for {
		var rr readResult
		select {
		case rr = <-cr.ch:
		case <-c.ctx.Done():
			break read
		}
		if rr.err != nil {
			if c.ctx.Err() != nil {
				break
			}
			if rr.err == io.EOF {
				break
			}
			return newErr(c.readError(rr.err))
		}
		buffer += dec.decode(rr.b, true)
		lines := strings.Split(buffer, "\n")
		buffer = lines[len(lines)-1]
		for _, line := range lines[:len(lines)-1] {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := line[len("data: "):]
			if data == "[DONE]" {
				continue
			}
			ch, perr := jsonx.Parse([]byte(data))
			if perr != nil {
				continue
			}
			chunk(ch)
		}
	}
	if c.ctx.Err() != nil {
		return newErr(abortedMessage)
	}
	if !finished {
		return newErr(geminiTruncated)
	}
	if inText {
		emit(obj("type", "content_block_stop", "index", index))
	}
	emit(obj("type", "message_delta", "delta", obj("type", "message_delta", "stop_reason", stop),
		"usage", obj("input_tokens", inputTokens, "output_tokens", outputTokens)))
	emit(obj("type", "message_stop"))
	return nil
}

// googleNonStream is serveViaGoogle's non-streaming branch.
func (c *conv) googleNonStream(model, messageID string, req providers.StreamRequest) (msg *jsonx.Object, err error) {
	defer recoverJS(&err)
	res, err := c.bareFetch(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if !res.OK() {
		return nil, c.googleAPIError(res)
	}
	text, err := c.readText(res)
	if err != nil {
		return nil, err
	}
	v, err := c.parseJSONText(text)
	if err != nil {
		return nil, err
	}
	return geminiToAnthropic(v, model, messageID), nil
}

// geminiToAnthropic is convertGeminiToAnthropic (it throws as JS does).
func geminiToAnthropic(v any, model, messageID string) *jsonx.Object {
	content := []any{}
	stop := "end_turn"
	if cands := get(v, "candidates"); truthy(cands) && toNum(get(cands, "length")) > 0 {
		cand := get(cands, "0")
		if get(cand, "finishReason") == "MAX_TOKENS" {
			stop = "max_tokens"
		}
		parts := opt(get(cand, "content"), "parts")
		if !nullish(parts) {
			arr, ok := parts.([]any)
			if !ok {
				throwType("candidate.content?.parts?.some is not a function")
			}
			for _, p := range arr {
				if truthy(get(p, "functionCall")) {
					stop = "tool_use"
					break
				}
			}
		}
		if truthy(parts) {
			for _, part := range parts.([]any) {
				if text := get(part, "text"); truthy(text) {
					content = append(content, obj("type", "text", "text", text))
				} else if fc := get(part, "functionCall"); truthy(fc) {
					content = append(content, obj("type", "tool_use", "id", uniqueID("toolu"), "name", get(fc, "name"),
						"input", or(get(fc, "args"), jsonx.NewObject())))
				}
			}
		}
	}
	um := get(v, "usageMetadata")
	return obj("id", messageID, "type", "message", "role", "assistant", "content", content, "model", model,
		"stop_reason", stop, "stop_sequence", nil,
		"usage", obj("input_tokens", or(opt(um, "promptTokenCount"), 0), "output_tokens", or(opt(um, "candidatesTokenCount"), 0)))
}
