package openrouter

import (
	"encoding/base64"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// ---- JS value helpers ----

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	}
	return !jsjson.IsUndefined(v)
}

// isNullish reports null/undefined (also Go nil).
func isNullish(v any) bool { return v == nil || jsjson.IsUndefined(v) }

// get returns o[k] (Undefined when absent or o is not an object).
func get(v any, k string) any {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return jsjson.Undefined
	}
	x, ok := o.Get(k)
	if !ok {
		return jsjson.Undefined
	}
	return x
}

// nn is `a ?? b`.
func nn(a, b any) any {
	if isNullish(a) {
		return b
	}
	return a
}

func str(v any) (string, bool) { s, ok := v.(string); return s, ok }

// isHTTPURL approximates isUrl({url, protocols: {http:, https:}}).
func isHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return (strings.HasPrefix(l, "http:") || strings.HasPrefix(l, "https:")) && len(strings.TrimLeft(s[strings.IndexByte(s, ':')+1:], "/")) > 0
}

// ---- reasoning details (zod schemas) ----

var reasoningFormats = map[string]bool{
	"unknown": true, "openai-responses-v1": true, "azure-openai-responses-v1": true,
	"xai-responses-v1": true, "anthropic-claude-v1": true, "google-gemini-v1": true,
}

const (
	detailSummary   = "reasoning.summary"
	detailEncrypted = "reasoning.encrypted"
	detailText      = "reasoning.text"
)

// parseDetail applies ReasoningDetailUnionSchema; nil when it fails (the
// "unknown -> null" branch). Unknown keys are stripped; keys come out in the
// schema's shape order.
func parseDetail(v any) *jsjson.Object {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil {
		return nil
	}
	typ, _ := str(get(o, "type"))
	out := jsjson.Obj("type", typ)
	copyKey := func(k string, valid func(any) bool) bool {
		x, ok := o.Get(k)
		if !ok || jsjson.IsUndefined(x) {
			return true
		}
		if !valid(x) {
			return false
		}
		out.Set(k, x)
		return true
	}
	isStr := func(x any) bool { _, ok := x.(string); return ok }
	nullishStr := func(x any) bool { return x == nil || isStr(x) }
	switch typ {
	case detailSummary:
		if !isStr(get(o, "summary")) {
			return nil
		}
		out.Set("summary", get(o, "summary"))
	case detailEncrypted:
		if !isStr(get(o, "data")) {
			return nil
		}
		out.Set("data", get(o, "data"))
	case detailText:
		if !copyKey("text", nullishStr) || !copyKey("signature", nullishStr) {
			return nil
		}
	default:
		return nil
	}
	if !copyKey("id", nullishStr) {
		return nil
	}
	if !copyKey("format", func(x any) bool {
		if x == nil {
			return true
		}
		s, ok := x.(string)
		return ok && reasoningFormats[s]
	}) {
		return nil
	}
	if !copyKey("index", func(x any) bool { _, ok := x.(float64); return ok }) {
		return nil
	}
	return out
}

// parseDetailArray is ReasoningDetailArraySchema (invalid entries dropped).
// ok=false when v is not an array.
func parseDetailArray(v any) ([]*jsjson.Object, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := []*jsjson.Object{}
	for _, x := range arr {
		if d := parseDetail(x); d != nil {
			out = append(out, d)
		}
	}
	return out, true
}

// parseFileAnnotation applies FileAnnotationSchema (catchall: unknown keys
// kept after the known ones).
func parseFileAnnotation(v any) (*jsjson.Object, bool) {
	o, ok := v.(*jsjson.Object)
	if !ok || o == nil || get(o, "type") != "file" {
		return nil, false
	}
	f, ok := get(o, "file").(*jsjson.Object)
	if !ok || f == nil {
		return nil, false
	}
	if _, ok := str(get(f, "hash")); !ok {
		return nil, false
	}
	if _, ok := str(get(f, "name")); !ok {
		return nil, false
	}
	nf := jsjson.Obj("hash", get(f, "hash"), "name", get(f, "name"))
	if c, ok := f.Get("content"); ok && !jsjson.IsUndefined(c) {
		arr, ok := c.([]any)
		if !ok {
			return nil, false
		}
		items := []any{}
		for _, it := range arr {
			io, ok := it.(*jsjson.Object)
			if !ok || io == nil {
				return nil, false
			}
			if _, ok := str(get(io, "type")); !ok {
				return nil, false
			}
			ni := jsjson.Obj("type", get(io, "type"))
			if t, ok := io.Get("text"); ok && !jsjson.IsUndefined(t) {
				if _, ok := t.(string); !ok {
					return nil, false
				}
				ni.Set("text", t)
			}
			providerutils.Spread(ni, io)
			items = append(items, ni)
		}
		nf.Set("content", items)
	}
	providerutils.Spread(nf, f)
	out := jsjson.Obj("type", "file", "file", nf)
	for _, k := range o.Keys() {
		if k != "type" && k != "file" {
			x, _ := o.Get(k)
			out.Set(k, x)
		}
	}
	return out, true
}

// parsedOptions is OpenRouterProviderOptionsSchema.safeParse(providerOptions).
type parsedOptions struct {
	details     []*jsjson.Object
	hasDetails  bool
	annotations []any
}

func parseProviderOptions(po provider.ProviderOptions) (parsedOptions, bool) {
	var out parsedOptions
	or, present := po["openrouter"]
	if !present {
		return out, true
	}
	if or == nil {
		return out, false
	}
	if v, ok := or.Get("reasoning_details"); ok && !jsjson.IsUndefined(v) {
		d, ok := parseDetailArray(v)
		if !ok {
			return out, false
		}
		out.details, out.hasDetails = d, true
	}
	if v, ok := or.Get("annotations"); ok && !jsjson.IsUndefined(v) {
		arr, ok := v.([]any)
		if !ok {
			return out, false
		}
		out.annotations = []any{}
		for _, a := range arr {
			fa, ok := parseFileAnnotation(a)
			if !ok {
				return out, false
			}
			out.annotations = append(out.annotations, fa)
		}
	}
	return out, true
}

// detailTracker is ReasoningDetailsDuplicateTracker.
type detailTracker map[string]bool

func (t detailTracker) upsert(d *jsjson.Object) bool {
	var key any
	switch get(d, "type") {
	case detailSummary:
		key = get(d, "summary")
	case detailEncrypted:
		if truthy(get(d, "id")) {
			key = get(d, "id")
		} else {
			key = get(d, "data")
		}
	case detailText:
		if truthy(get(d, "text")) {
			key = get(d, "text")
		} else if truthy(get(d, "signature")) {
			key = get(d, "signature")
		}
	}
	k, ok := key.(string)
	if !ok {
		return false
	}
	if t[k] {
		return false
	}
	t[k] = true
	return true
}

// ---- files ----

var errReference = errors.New("Provider file references are not supported by OpenRouter")

func buildFileDataURL(data, mediaType, def string) string {
	if isHTTPURL(data) || strings.HasPrefix(data, "data:") {
		return data
	}
	if mediaType == "" {
		mediaType = def
	}
	return "data:" + mediaType + ";base64," + data
}

func fileDataURL(d provider.FileData, mediaType, def string) (string, error) {
	switch d.Type {
	case "data":
		return buildFileDataURL(d.Data, mediaType, def), nil
	case "url":
		if strings.HasPrefix(d.URL, "data:") || isHTTPURL(d.URL) {
			return d.URL, nil
		}
		return "", errors.New("Only http(s) and data: file URLs are supported by OpenRouter")
	case "text":
		mt := mediaType
		if mt == "" {
			mt = "text/plain"
		}
		return "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString([]byte(d.Text)), nil
	case "reference":
		return "", errReference
	}
	return buildFileDataURL(d.Data, mediaType, def), nil
}

var (
	dataURLMediaType = regexp.MustCompile(`^data:([^;]+)`)
	dataURLBase64    = regexp.MustCompile(`^data:[^;]*;base64,(.+)$`)
)

func getMediaType(dataURL, def string) string {
	if m := dataURLMediaType.FindStringSubmatch(dataURL); m != nil {
		return m[1]
	}
	return def
}

func getBase64(dataURL string) string {
	if m := dataURLBase64.FindStringSubmatch(dataURL); m != nil {
		return m[1]
	}
	return dataURL
}

var mimeToFormat = map[string]string{
	"mpeg": "mp3", "mp3": "mp3", "x-wav": "wav", "wave": "wav", "wav": "wav",
	"ogg": "ogg", "vorbis": "ogg", "aac": "aac", "x-aac": "aac", "m4a": "m4a",
	"x-m4a": "m4a", "mp4": "m4a", "aiff": "aiff", "x-aiff": "aiff", "flac": "flac",
	"x-flac": "flac", "pcm16": "pcm16", "pcm24": "pcm24",
}

func inputAudio(p provider.Part) (*jsjson.Object, error) {
	u, err := fileDataURL(p.Data, p.MediaType, "audio/mpeg")
	if err != nil {
		return nil, err
	}
	if isHTTPURL(u) {
		return nil, errors.New("Audio files cannot be provided as URLs.\n\nOpenRouter requires audio to be base64-encoded. Please:\n1. Download the audio file locally\n2. Read it as a Buffer or Uint8Array\n3. Pass it as the data parameter\n\nThe AI SDK will automatically handle base64 encoding.\n\nLearn more: https://openrouter.ai/docs/features/multimodal/audio")
	}
	mt := p.MediaType
	if mt == "" {
		mt = "audio/mpeg"
	}
	format, ok := mimeToFormat[strings.Replace(mt, "audio/", "", 1)]
	if !ok {
		return nil, errors.New(`Unsupported audio format: "` + mt + `"` + "\n\nOpenRouter supports the following audio formats: wav, mp3, aiff, aac, ogg, flac, m4a, pcm16, pcm24\n\nLearn more: https://openrouter.ai/docs/features/multimodal/audio")
	}
	return jsjson.Obj("data", getBase64(u), "format", format), nil
}

// ---- messages ----

func getCacheControl(po provider.ProviderOptions) any {
	or := po.Get("openrouter")
	an := po.Get("anthropic")
	return nn(nn(nn(get(or, "cacheControl"), get(or, "cache_control")), get(an, "cacheControl")), get(an, "cache_control"))
}

// withCC appends cache_control when cc is truthy (`...(cc && {cache_control})`).
func withCC(o *jsjson.Object, cc any) *jsjson.Object {
	if truthy(cc) {
		o.Set("cache_control", cc)
	}
	return o
}

// sortKeys mirrors deterministicStringify's sortKeys (localeCompare is
// approximated by a case-insensitive comparison, lowercase first on ties).
func sortKeys(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = sortKeys(x)
		}
		return out
	case *jsjson.Object:
		if t == nil {
			return v
		}
		keys := t.Keys()
		sort.SliceStable(keys, func(i, j int) bool {
			a, b := strings.ToLower(keys[i]), strings.ToLower(keys[j])
			if a != b {
				return a < b
			}
			return keys[i] > keys[j]
		})
		out := jsjson.NewObject()
		for _, k := range keys {
			x, _ := t.Get(k)
			out.Set(k, sortKeys(x))
		}
		return out
	}
	return v
}

func convertUserParts(m provider.Message) (any, error) {
	content := m.Content
	if len(content) == 1 && content[0].Type == provider.PartText {
		cc := nn(getCacheControl(m.ProviderOptions), getCacheControl(content[0].ProviderOptions))
		if truthy(cc) {
			return []any{jsjson.Obj("type", "text", "text", content[0].Text, "cache_control", cc)}, nil
		}
		return content[0].Text, nil
	}
	msgCC := getCacheControl(m.ProviderOptions)
	lastText := -1
	for i := len(content) - 1; i >= 0; i-- {
		if content[i].Type == provider.PartText {
			lastText = i
			break
		}
	}
	parts := []any{}
	for i, p := range content {
		partCC := getCacheControl(p.ProviderOptions)
		cc := partCC
		if p.Type == provider.PartText && isNullish(partCC) && i == lastText {
			cc = msgCC
		}
		switch p.Type {
		case provider.PartText:
			parts = append(parts, withCC(jsjson.Obj("type", "text", "text", p.Text), cc))
		case provider.PartFile:
			switch {
			case strings.HasPrefix(p.MediaType, "image/"):
				u, err := fileDataURL(p.Data, p.MediaType, "image/jpeg")
				if err != nil {
					return nil, err
				}
				parts = append(parts, withCC(jsjson.Obj("type", "image_url", "image_url", jsjson.Obj("url", u)), cc))
			case strings.HasPrefix(p.MediaType, "video/"):
				u, err := fileDataURL(p.Data, p.MediaType, "video/mp4")
				if err != nil {
					return nil, err
				}
				parts = append(parts, withCC(jsjson.Obj("type", "video_url", "video_url", jsjson.Obj("url", u)), cc))
			case strings.HasPrefix(p.MediaType, "audio/"):
				a, err := inputAudio(p)
				if err != nil {
					return nil, err
				}
				parts = append(parts, withCC(jsjson.Obj("type", "input_audio", "input_audio", a), cc))
			default:
				name := ""
				if fn := get(p.ProviderOptions.Get("openrouter"), "filename"); !isNullish(fn) {
					if s, ok := fn.(string); ok {
						name = s
					} else {
						name = jsjson.MarshalString(fn)
					}
				} else {
					name = p.Filename
				}
				u, err := fileDataURL(p.Data, p.MediaType, "application/pdf")
				if err != nil {
					return nil, err
				}
				o := jsjson.Obj("type", "file", "file", jsjson.Obj("filename", name, "file_data", u))
				if !isHTTPURL(u) {
					withCC(o, cc)
				}
				parts = append(parts, o)
			}
		default:
			parts = append(parts, withCC(jsjson.Obj("type", "text", "text", ""), cc))
		}
	}
	return parts, nil
}

func findFirstReasoningDetails(content []provider.Part) ([]*jsjson.Object, bool) {
	for _, typ := range []string{provider.PartToolCall, provider.PartReasoning} {
		for _, p := range content {
			if p.Type != typ {
				continue
			}
			if po, ok := parseProviderOptions(p.ProviderOptions); ok && len(po.details) > 0 {
				return po.details, true
			}
		}
	}
	return nil, false
}

func toolResultContent(out *provider.ToolResultOutput) (any, error) {
	if out == nil {
		return jsjson.Undefined, nil
	}
	switch out.Type {
	case "text", "error-text":
		return out.Value, nil
	case "json", "error-json":
		return jsjson.MarshalString(out.Value), nil
	case "execution-denied":
		if out.Reason != nil {
			return *out.Reason, nil
		}
		return "Tool execution denied", nil
	case "content":
		items := []any{}
		for _, c := range out.Content {
			switch c.Type {
			case "text":
				items = append(items, jsjson.Obj("type", "text", "text", c.Text))
			case "file":
				u, err := fileDataURL(c.Data, c.MediaType, "application/octet-stream")
				if err != nil {
					return nil, err
				}
				switch {
				case strings.HasPrefix(c.MediaType, "image/"):
					items = append(items, jsjson.Obj("type", "image_url", "image_url", jsjson.Obj("url", u)))
					continue
				case strings.HasPrefix(c.MediaType, "video/"):
					items = append(items, jsjson.Obj("type", "video_url", "video_url", jsjson.Obj("url", u)))
					continue
				case strings.HasPrefix(c.MediaType, "audio/"):
					if f, ok := mimeToFormat[strings.Replace(c.MediaType, "audio/", "", 1)]; ok {
						items = append(items, jsjson.Obj("type", "input_audio", "input_audio", jsjson.Obj("data", getBase64(u), "format", f)))
						continue
					}
				}
				items = append(items, jsjson.Obj("type", "file", "file", jsjson.Obj("filename", c.Filename, "file_data", u)))
			default:
				items = append(items, jsjson.Obj("type", "text", "text", jsjson.MarshalString(c)))
			}
		}
		return items, nil
	}
	return jsjson.Undefined, nil
}

// convertMessages is convertToOpenRouterChatMessages.
func convertMessages(prompt provider.Prompt) ([]any, error) {
	msgs := []any{}
	tracker := detailTracker{}
	for _, m := range prompt {
		switch m.Role {
		case provider.RoleSystem:
			msgs = append(msgs, jsjson.Obj("role", "system", "content",
				[]any{withCC(jsjson.Obj("type", "text", "text", m.System), getCacheControl(m.ProviderOptions))}))
		case provider.RoleUser:
			c, err := convertUserParts(m)
			if err != nil {
				return nil, err
			}
			msgs = append(msgs, jsjson.Obj("role", "user", "content", c))
		case provider.RoleAssistant:
			text, reasoning := "", ""
			calls := []any{}
			for _, p := range m.Content {
				switch p.Type {
				case provider.PartText:
					text += p.Text
				case provider.PartReasoning:
					reasoning += p.Text
				case provider.PartToolCall:
					calls = append(calls, jsjson.Obj("id", p.ToolCallID, "type", "function",
						"function", jsjson.Obj("name", p.ToolName, "arguments", jsjson.MarshalString(sortKeys(p.Input)))))
				}
			}
			parsed, ok := parseProviderOptions(m.ProviderOptions)
			var candidate []*jsjson.Object
			hasCandidate := false
			if ok && parsed.hasDetails {
				candidate, hasCandidate = parsed.details, true
			} else {
				candidate, hasCandidate = findFirstReasoningDetails(m.Content)
			}
			var final any = jsjson.Undefined
			finalLen := 0
			if hasCandidate {
				unique := []any{}
				for _, d := range candidate {
					if get(d, "type") == detailText {
						f := nn(get(d, "format"), "anthropic-claude-v1")
						if (f == "anthropic-claude-v1" || f == "google-gemini-v1") && !truthy(get(d, "signature")) {
							continue
						}
					}
					if tracker.upsert(d) {
						unique = append(unique, d)
					}
				}
				final, finalLen = unique, len(unique)
			}
			var content any
			if text != "" {
				content = text
			}
			var tc any = jsjson.Undefined
			if len(calls) > 0 {
				tc = calls
			}
			var effReasoning any = jsjson.Undefined
			if reasoning != "" && finalLen > 0 {
				effReasoning = reasoning
			}
			var ann any = jsjson.Undefined
			if ok && parsed.annotations != nil {
				ann = parsed.annotations
			}
			msgs = append(msgs, providerutils.ObjU("role", "assistant", "content", content, "tool_calls", tc,
				"reasoning", effReasoning, "reasoning_details", final, "annotations", ann,
				"cache_control", getCacheControl(m.ProviderOptions)))
		case provider.RoleTool:
			for _, p := range m.Content {
				if p.Type == provider.PartToolApprovalResponse {
					continue
				}
				c, err := toolResultContent(p.Output)
				if err != nil {
					return nil, err
				}
				msgs = append(msgs, providerutils.ObjU("role", "tool", "tool_call_id", p.ToolCallID, "content", c,
					"name", p.ToolName, "cache_control", nn(getCacheControl(m.ProviderOptions), getCacheControl(p.ProviderOptions))))
			}
		}
	}
	return msgs, nil
}
