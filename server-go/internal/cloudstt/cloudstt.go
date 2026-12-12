// Package cloudstt is speech input through a cloud provider in Go (G193):
// electron/speech's transcribeCloud and testSpeechInput, and the routes
// over them, POST /api/speech/transcribe and POST /api/speech/test.
//
// Deepgram, Soniox, AssemblyAI, Gladia, Xiaomi MiMo, Doubao (G194),
// Qwen on DashScope (G195) and OpenAI Compatible are ported. A key list (Node's key rotation)
// is Node's, as is anything Go would have to answer after it can no
// longer hand the request over.
package cloudstt

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// STTProviders is index.ts STT_PROVIDER_IDS; SpeechProviders adds Murf,
// which only reads aloud.
var (
	STTProviders    = []string{"deepgram", "soniox", "dashscope", "doubao", "mimo", "assemblyai", "gladia", openaiCompatibleID}
	SpeechProviders = append(append([]string{}, STTProviders...), "murf")
)

func isOneOf(v any, ids []string) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	for _, id := range ids {
		if id == s {
			return s, true
		}
	}
	return "", false
}

// errDefer: the request is Node's (a provider not ported, an input not
// reproduced), found before anything was sent.
var errDefer = errors.New("cloudstt: defer to Node")

// Config is a resolved speechProviders.<id> (index.ts resolve); "" is
// undefined.
type Config struct {
	APIKey, AppID, Region, STTModel string
	// BaseURL is OpenAI Compatible's API root.
	BaseURL string
}

// opt is JS optional member access on a parsed JSON value: undefined (nil)
// for anything but an object.
func opt(v any, k string) any {
	if o, ok := v.(*jsonx.Object); ok && o != nil {
		return o.Val(k)
	}
	return nil
}

// resolve is index.ts resolve: nil without a key (OpenAI Compatible:
// without a base URL; its key is optional).
func resolve(id string, raw any) *Config {
	str := func(k string) string {
		s, _ := opt(raw, k).(string)
		return jsonx.TrimJS(s)
	}
	key := str("apiKey")
	base := ""
	if id == openaiCompatibleID {
		if base = str("baseUrl"); base == "" {
			return nil
		}
	} else if key == "" {
		return nil
	}
	return &Config{APIKey: key, AppID: str("appId"), Region: str("region"), STTModel: str("sttModel"), BaseURL: base}
}

// sttProviderFrom is index.ts sttProviderFrom over parsed settings.
func sttProviderFrom(settings any) (string, *Config) {
	id, ok := isOneOf(opt(opt(settings, "whisper"), "provider"), STTProviders)
	if !ok {
		return "", nil
	}
	cfg := resolve(id, opt(opt(settings, "speechProviders"), id))
	if cfg == nil {
		return "", nil
	}
	return id, cfg
}

// Request is one transcription (types.ts SttRequest); Language "" lets the
// provider detect it.
type Request struct {
	Audio              []byte
	MimeType, FileName string
	Language           string
}

// Result is types.ts SttResult; Language "" is null.
type Result struct {
	Text, Language string
}

// JSON is the answer's object: {text, language}.
func (r *Result) JSON() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("text", r.Text)
	if r.Language == "" {
		o.Set("language", nil)
	} else {
		o.Set("language", r.Language)
	}
	return o
}

// ProviderError is types.ts SpeechProviderError.
type ProviderError struct {
	Provider string
	Status   int
	Msg      string
}

func (e *ProviderError) Error() string { return e.Provider + ": " + e.Msg }

// primaryLanguage is types.ts primaryLanguage; "" is null.
func primaryLanguage(tag any) string {
	s, ok := tag.(string)
	if !ok || jsonx.TrimJS(s) == "" {
		return ""
	}
	s = jsonx.TrimJS(s)
	if i := strings.IndexAny(s, "-_"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

// sliceJS is s.slice(0, n) in UTF-16 units (a pair it would split is left
// out whole).
func sliceJS(s string, n int) (string, bool) {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s, false
	}
	if c := u[n-1]; c >= 0xD800 && c < 0xDC00 {
		n--
	}
	return string(utf16.Decode(u[:n])), true
}

// cut300 is detail.length > 300 ? detail.slice(0, 300) + '…' : detail.
func cut300(s string) string {
	if c, cut := sliceJS(s, 300); cut {
		return c + "…"
	}
	return s
}

// statusMessage is "HTTP <status>", then " <detail>" when there is one.
func statusMessage(status int, detail string) string {
	m := "HTTP " + strconv.Itoa(status)
	if detail != "" {
		m += " " + detail
	}
	return m
}

// responseError is types.ts responseError.
func responseError(provider string, res *providers.FetchResult) error {
	return &ProviderError{provider, res.Status, statusMessage(res.Status, cut300(jsonx.TrimJS(res.Text())))}
}

// syntaxMessage approximates V8's JSON.parse SyntaxError for a body
// response.json() refused.
func syntaxMessage(text string) string {
	if strings.TrimSpace(text) == "" {
		return "Unexpected end of JSON input"
	}
	head, _ := sliceJS(text, 10)
	return "Unexpected token in JSON: \"" + head + "\" is not valid JSON"
}

// jsonOf is await res.json().
func jsonOf(res *providers.FetchResult) (any, error) {
	v, ok := res.JSON()
	if !ok {
		return nil, errors.New(syntaxMessage(res.Text()))
	}
	return v, nil
}

// field is v.k without optional chaining: null throws as JS does.
func field(v any, k string) (any, error) {
	if v == nil {
		return nil, errors.New("Cannot read properties of null (reading '" + k + "')")
	}
	return opt(v, k), nil
}

// trimText is (v ?? "").trim().
func trimText(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", errors.New("(intermediate value).trim is not a function")
	}
	return jsonx.TrimJS(s), nil
}

// idOf is `v ?? null` used as a truthy id: a string, or a number as JS
// would print it in a URL.
func idOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == 0 {
			return ""
		}
		return jsonx.FormatNumber(x)
	case bool:
		if x {
			return "true"
		}
	case nil:
	default:
		return jsonx.ToString(x)
	}
	return ""
}

// Fetch is the provider-facing fetch (networkFetch): a settled response,
// a rejection whose message is Node's, or providers.ErrUnportedFetch.
type Fetch func(ctx context.Context, method, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error)

// client runs one transcription's requests.
type client struct {
	fetch     Fetch
	sleep     func(time.Duration)
	now       func() time.Time
	pollEvery time.Duration
	timeout   time.Duration
	sent      bool
	// open dials Doubao's streaming recognizer, which answers within
	// streamTimeout.
	open          DoubaoOpener
	streamTimeout time.Duration
	// dsOpen dials a DashScope socket; a session ends within dsTimeout.
	dsOpen    DashscopeOpener
	dsTimeout time.Duration
}

// do is one request. ErrUnportedFetch before anything went out defers the
// whole request to Node; after, it is the rejection undici would give.
func (c *client) do(ctx context.Context, method, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
	res, err := c.fetch(ctx, method, url, headers, body)
	if errors.Is(err, providers.ErrUnportedFetch) {
		if !c.sent {
			return nil, errDefer
		}
		return nil, errors.New("fetch failed")
	}
	c.sent = true
	return res, err
}

// cleanup is a finally block's DELETE: its failure is ignored, and it runs
// even when the request's own context is done.
func (c *client) cleanup(ctx context.Context, url string, headers []providers.Header) {
	_, _ = c.do(context.WithoutCancel(ctx), "DELETE", url, headers, nil)
}

// pastDeadline is Date.now() > deadline.
func (c *client) pastDeadline(deadline time.Time) bool { return c.now().After(deadline) }

// formEncode is URLSearchParams' serialization of one name or value.
func formEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// hasKeyList: a key field holding several keys, which networkFetch's
// multi-key rotation or header check handles in Node.
func hasKeyList(key string) bool { return strings.ContainsAny(key, ",\r\n") }
