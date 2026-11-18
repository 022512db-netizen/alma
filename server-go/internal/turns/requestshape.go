package turns

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/net/http/httpguts"

	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// B5: the request shape of server.ts getAIModel's 'custom' case.

// headerEntry is one own property of `{ ...customHeadersObj }` — the parsed
// customHeaders spread into the SDK's headers object — in JS property order,
// with its JSON value (a string, float64, bool, nil, []any, *jsonx.Object, or
// jsUnits for one UTF-16 code unit of a spread string).
type headerEntry struct {
	name  string
	value any
}

// jsUnits is a JS string as UTF-16 code units: spreading a JSON string
// copies one code unit per index, so an astral character leaves two lone
// surrogates no Go string can hold.
type jsUnits []uint16

// parseCustomHeaders is getAIModel's `JSON.parse(provider.customHeaders)`
// as the SDKs spread it. An empty string or a parse failure (Node's prepare
// already logged it when it built its own model) mean no headers; any other
// JSON value is spread as JS spreads it: an object's own keys in JS order,
// an array's indices, a string's code units, nothing for null, numbers and
// booleans.
func parseCustomHeaders(raw string) []headerEntry {
	if raw == "" {
		return nil
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return nil
	}
	var out []headerEntry
	switch x := v.(type) {
	case *jsonx.Object:
		for _, k := range x.Keys() {
			out = append(out, headerEntry{k, x.Val(k)})
		}
	case []any:
		for i, e := range x {
			out = append(out, headerEntry{strconv.Itoa(i), e})
		}
	case string:
		for i, u := range utf16.Encode([]rune(x)) {
			out = append(out, headerEntry{strconv.Itoa(i), jsUnits{u}})
		}
	}
	return out
}

// jsUnitsOf is JS String(v) as UTF-16 code units.
func jsUnitsOf(v any) jsUnits {
	switch x := v.(type) {
	case jsUnits:
		return x
	case string:
		return utf16.Encode([]rune(x))
	}
	return utf16.Encode([]rune(jsonx.ToString(v)))
}

// trimHTTPWhitespace is the fetch spec's header value normalization:
// leading and trailing tab, LF, CR and space are stripped.
func trimHTTPWhitespace(u jsUnits) jsUnits {
	ws := func(c uint16) bool { return c == '\t' || c == '\n' || c == '\r' || c == ' ' }
	for len(u) > 0 && ws(u[0]) {
		u = u[1:]
	}
	for len(u) > 0 && ws(u[len(u)-1]) {
		u = u[:len(u)-1]
	}
	return u
}

// text is the units as a Go string (lone surrogates become U+FFFD), for
// error messages.
func (u jsUnits) text() string { return string(utf16.Decode(u)) }

// latin1 is the units (all <= 255 after the ByteString conversion) as the
// bytes undici writes on the wire: one byte per code unit, not UTF-8.
func (u jsUnits) latin1() string {
	b := make([]byte, len(u))
	for i, c := range u {
		b[i] = byte(c)
	}
	return string(b)
}

// headersTypeError is the TypeError fetch's Headers throws.
func headersTypeError(msg string) error { return providers.NodeTypeError(msg, "") }

// byteString is webidl's ByteString conversion of one record value.
func byteString(u jsUnits) error {
	for i, c := range u {
		if c > 255 {
			return headersTypeError(fmt.Sprintf("Cannot convert argument to a ByteString because the character at index %d has a value of %d which is greater than 255.", i, c))
		}
	}
	return nil
}

// headerValueOK is Headers.append's value check after normalization.
func headerValueOK(u jsUnits) bool {
	return !slices.ContainsFunc(u, func(c uint16) bool { return c == 0 || c == '\r' || c == '\n' })
}

// sdkHeaders is the headers the SDK sends, as withUserAgentSuffix builds
// them: normalizeHeaders over `{ ...sdkOwn, ...customHeadersObj }` (null
// values dropped, names lowercased — a later duplicate wins in the first
// one's place, and `__proto__` is an assignment that never makes an own
// property), then `new Headers(...)`, which converts every value to a
// ByteString before it validates any name or value, in record order. The
// first failure is the TypeError the SDK's getHeaders throws inside doStream,
// before any fetch; it is returned as err. Values are latin1 bytes, as undici
// writes them. goTurnCustomHeadersBlocks keeps non-ASCII names and values
// with other control characters in Node.
func sdkHeaders(entries []headerEntry) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	rec := jsonx.NewObject()
	for _, e := range entries {
		if e.value == nil {
			continue
		}
		k := asciiLower(e.name)
		if k == "__proto__" {
			continue
		}
		rec.Set(k, e.value)
	}
	keys := rec.Keys()
	vals := make([]jsUnits, len(keys))
	for i, k := range keys {
		vals[i] = jsUnitsOf(rec.Val(k))
		if err := byteString(vals[i]); err != nil {
			return nil, err
		}
	}
	out := make(map[string]string, len(keys))
	for i, k := range keys {
		if !httpguts.ValidHeaderFieldName(k) {
			return nil, headersTypeError(`Headers.append: "` + k + `" is an invalid header name.`)
		}
		v := trimHTTPWhitespace(vals[i])
		if !headerValueOK(v) {
			return nil, headersTypeError(`Headers.append: "` + v.text() + `" is an invalid header value.`)
		}
		out[k] = v.latin1()
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// withMaxCompletionTokens is getAIModel's customFetch for useMaxCompletionTokens:
// a body with a max_tokens key is re-serialized with max_completion_tokens
// set (appended unless already present) and max_tokens deleted, and the
// request headers become `{ ...init.headers, ...customHeadersObj }` — the
// SDK's lowercase record with the custom headers spread over it, which
// fetch's Headers then joins with ", " where a name repeats in another case.
// Any other body (none, unparsable, no max_tokens) passes through as is.
func withMaxCompletionTokens(next providerutils.FetchFunc, custom []headerEntry) providerutils.FetchFunc {
	return func(req *http.Request) (*http.Response, error) {
		if req.Body == nil || req.Body == http.NoBody {
			return next(req)
		}
		raw, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		restore := func() {
			req.Body = io.NopCloser(bytes.NewReader(raw))
			req.ContentLength = int64(len(raw))
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
		}
		v, err := jsonx.Parse(raw)
		o, isObj := jsonx.AsObject(v)
		if err != nil || !isObj || !o.Has("max_tokens") {
			restore()
			return next(req)
		}
		o.Set("max_completion_tokens", o.Val("max_tokens"))
		o.Delete("max_tokens")
		raw = jsonx.Marshal(o)
		restore()
		req.Header = spreadHeaders(req.Header, custom)
		return next(req)
	}
}

// spreadHeaders builds `new Headers({ ...record, ...custom })` where record
// is the SDK's header record (lowercase names, as postToApi's
// withUserAgentSuffix returns it).
func spreadHeaders(h http.Header, custom []headerEntry) http.Header {
	type kv struct{ k, v string }
	var rec []kv
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		rec = append(rec, kv{strings.ToLower(k), strings.Join(h[k], ", ")})
	}
	for _, e := range custom {
		// The spread keeps null as a value, which Headers makes "null".
		v := trimHTTPWhitespace(jsUnitsOf(e.value)).latin1()
		found := false
		for i := range rec {
			if rec[i].k == e.name {
				rec[i].v = v
				found = true
				break
			}
		}
		if !found {
			rec = append(rec, kv{e.name, v})
		}
	}
	out := http.Header{}
	for _, p := range rec {
		name := http.CanonicalHeaderKey(p.k)
		if cur, ok := out[name]; ok {
			out[name] = []string{cur[0] + ", " + p.v}
		} else {
			out[name] = []string{p.v}
		}
	}
	return out
}
