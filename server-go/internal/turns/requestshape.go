package turns

import (
	"bytes"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// B5: the request shape of server.ts getAIModel's 'custom' case.

// headerEntry is one own property of the parsed customHeaders object, in JS
// property order.
type headerEntry struct{ name, value string }

// parseCustomHeaders is getAIModel's `JSON.parse(provider.customHeaders)`.
// An empty string, a parse failure (Node's prepare already logged it when it
// built its own model) or `null` mean no headers. goTurnStreamBlocker keeps
// every other non-object shape and non-string value in Node, so here a
// non-object also means none.
func parseCustomHeaders(raw string) []headerEntry {
	if raw == "" {
		return nil
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return nil
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil
	}
	var out []headerEntry
	for _, k := range o.Keys() {
		s, ok := o.Val(k).(string)
		if !ok {
			continue
		}
		out = append(out, headerEntry{k, s})
	}
	return out
}

// sdkHeaders is the headers setting the SDK sees. The SDKs combine it after
// their own headers (Authorization, Content-Type, x-api-key …) and lowercase
// the result in insertion order, so a custom header always wins over the
// SDK's own one whatever its case. Go's header maps have no insertion order
// (NormalizeHeaders walks sorted keys), so the names are lowercased here,
// later duplicates winning like JS's normalizeHeaders.
func sdkHeaders(entries []headerEntry) map[string]string {
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[strings.ToLower(e.name)] = e.value
	}
	return out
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
		found := false
		for i := range rec {
			if rec[i].k == e.name {
				rec[i].v = e.value
				found = true
				break
			}
		}
		if !found {
			rec = append(rec, kv{e.name, e.value})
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
