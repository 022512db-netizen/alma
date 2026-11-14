// Package providerutils ports the parts of @ai-sdk/provider-utils that the
// providers rely on: JSON POST with APICallError mapping, SSE parsing, header
// helpers, ids, base64 and media-type detection.
package providerutils

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Version is the provider-utils version this package mirrors.
const Version = "5.0.10"

// FetchFunc performs an HTTP request (the Go analogue of a custom fetch).
type FetchFunc func(*http.Request) (*http.Response, error)

// DefaultFetch uses http.DefaultClient.
func DefaultFetch(r *http.Request) (*http.Response, error) { return http.DefaultClient.Do(r) }

// RuntimeUserAgent mirrors getRuntimeEnvironmentUserAgent.
func RuntimeUserAgent() string { return "runtime/go/" + strings.TrimPrefix(runtime.Version(), "go") }

// CombineHeaders is combineHeaders followed by the normalizeHeaders every
// request goes through: maps merge left to right and a later name replaces
// an earlier one in any letter case, as the later spread key wins once JS
// lowercases the record in insertion order. Within one map (Go maps keep no
// insertion order) names are applied in sorted order. Empty-string values in
// later maps are kept (use nil maps to skip).
func CombineHeaders(hs ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, h := range hs {
		keys := make([]string, 0, len(h))
		for k := range h {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lk := strings.ToLower(k)
			for ek := range out {
				if ek != k && strings.ToLower(ek) == lk {
					delete(out, ek)
				}
			}
			out[k] = h[k]
		}
	}
	return out
}

// NormalizeHeaders lowercases header names.
func NormalizeHeaders(h map[string]string) map[string]string {
	out := make(map[string]string, len(h))
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[strings.ToLower(k)] = h[k]
	}
	return out
}

// WithUserAgentSuffix appends parts to the user-agent header.
func WithUserAgentSuffix(h map[string]string, parts ...string) map[string]string {
	n := NormalizeHeaders(h)
	var all []string
	if ua := n["user-agent"]; ua != "" {
		all = append(all, ua)
	}
	for _, p := range parts {
		if p != "" {
			all = append(all, p)
		}
	}
	n["user-agent"] = strings.Join(all, " ")
	return n
}

// ExtractResponseHeaders flattens response headers with lowercase names.
func ExtractResponseHeaders(resp *http.Response) map[string]string {
	out := map[string]string{}
	for k, v := range resp.Header {
		out[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return out
}

// WithoutTrailingSlash trims one trailing slash.
func WithoutTrailingSlash(s string) string { return strings.TrimSuffix(s, "/") }

// ErrorHandler converts a failed response into an APICallError.
type ErrorHandler func(resp *http.Response, body []byte, url string, requestBodyValues any) *provider.APICallError

// PostJSONOptions configures PostJSON.
type PostJSONOptions struct {
	URL     string
	Headers map[string]string
	Body    any
	Fetch   FetchFunc
	OnError ErrorHandler
}

// PostJSON posts Body as JSON and returns the successful response (caller
// closes Body) with its flattened headers. Failed responses become
// *provider.APICallError; network failures become retryable APICallErrors.
func PostJSON(ctx context.Context, o PostJSONOptions) (*http.Response, map[string]string, error) {
	payload, err := jsjson.Marshal(o.Body)
	if err != nil {
		return nil, nil, err
	}
	headers := CombineHeaders(map[string]string{"Content-Type": "application/json"}, o.Headers)
	return PostRaw(ctx, o.URL, headers, payload, o.Body, o.Fetch, o.OnError)
}

// PostRaw posts an already-encoded body.
func PostRaw(ctx context.Context, url string, headers map[string]string, payload []byte, bodyValues any, fetch FetchFunc, onError ErrorHandler) (*http.Response, map[string]string, error) {
	if fetch == nil {
		fetch = DefaultFetch
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range WithUserAgentSuffix(headers, "ai-sdk/provider-utils/"+Version, RuntimeUserAgent()) {
		req.Header.Set(k, v)
	}
	resp, err := fetch(req)
	if err != nil {
		return nil, nil, handleFetchError(ctx, err, url, bodyValues)
	}
	respHeaders := ExtractResponseHeaders(resp)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr != nil {
			return nil, respHeaders, provider.NewAPICallError(provider.APICallError{
				Message: "Failed to process error response", Cause: rerr, StatusCode: resp.StatusCode,
				URL: url, ResponseHeaders: respHeaders, RequestBodyValues: bodyValues,
			}, nil)
		}
		if onError == nil {
			onError = StatusCodeErrorHandler
		}
		return nil, respHeaders, onError(resp, body, url, bodyValues)
	}
	return resp, respHeaders, nil
}

func handleFetchError(ctx context.Context, err error, url string, bodyValues any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var netErr net.Error
	var opErr *net.OpError
	if errors.As(err, &opErr) || errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		msg := err.Error()
		if opErr != nil && opErr.Err != nil {
			msg = opErr.Err.Error()
		}
		return provider.NewAPICallError(provider.APICallError{
			Message: "Cannot connect to API: " + msg, Cause: err, URL: url, RequestBodyValues: bodyValues,
		}, provider.Bool(true))
	}
	return err
}

// StatusText mirrors Response#statusText (Go's canonical text).
func StatusText(resp *http.Response) string {
	if s := strings.TrimSpace(strings.TrimPrefix(resp.Status, itoa(resp.StatusCode))); s != "" {
		return s
	}
	return http.StatusText(resp.StatusCode)
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// StatusCodeErrorHandler is createStatusCodeErrorResponseHandler.
func StatusCodeErrorHandler(resp *http.Response, body []byte, url string, req any) *provider.APICallError {
	return provider.NewAPICallError(provider.APICallError{
		Message: StatusText(resp), URL: url, RequestBodyValues: req, StatusCode: resp.StatusCode,
		ResponseHeaders: ExtractResponseHeaders(resp), ResponseBody: string(body),
	}, nil)
}

// JSONErrorHandler is createJsonErrorResponseHandler. parse returns the
// decoded error data and its message (ok=false when the body does not match
// the provider's error schema). retryable may be nil (default rule).
func JSONErrorHandler(parse func(body []byte) (data any, message string, ok bool), retryable func(resp *http.Response, data any) *bool) ErrorHandler {
	return func(resp *http.Response, body []byte, url string, req any) *provider.APICallError {
		headers := ExtractResponseHeaders(resp)
		var r *bool
		if strings.TrimSpace(string(body)) == "" {
			if retryable != nil {
				r = retryable(resp, nil)
			}
			return provider.NewAPICallError(provider.APICallError{
				Message: StatusText(resp), URL: url, RequestBodyValues: req, StatusCode: resp.StatusCode,
				ResponseHeaders: headers, ResponseBody: string(body),
			}, r)
		}
		data, msg, ok := parse(body)
		if !ok {
			if retryable != nil {
				r = retryable(resp, nil)
			}
			return provider.NewAPICallError(provider.APICallError{
				Message: StatusText(resp), URL: url, RequestBodyValues: req, StatusCode: resp.StatusCode,
				ResponseHeaders: headers, ResponseBody: string(body),
			}, r)
		}
		if retryable != nil {
			r = retryable(resp, data)
		}
		return provider.NewAPICallError(provider.APICallError{
			Message: msg, URL: url, RequestBodyValues: req, StatusCode: resp.StatusCode,
			ResponseHeaders: headers, ResponseBody: string(body), Data: data,
		}, r)
	}
}

// ReadJSONResponse reads and decodes a successful JSON response into out and
// also returns the JS-like raw value. Failures become APICallError
// ("Invalid JSON response").
func ReadJSONResponse(resp *http.Response, url string, req any, out any) (raw any, err error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	headers := ExtractResponseHeaders(resp)
	if err != nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Failed to process successful response", Cause: err, StatusCode: resp.StatusCode,
			URL: url, ResponseHeaders: headers, RequestBodyValues: req,
		}, nil)
	}
	raw, perr := jsjson.Decode(body)
	if perr == nil {
		perr = json.Unmarshal(body, out)
	}
	if perr != nil {
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: "Invalid JSON response", Cause: &provider.JSONParseError{Text: string(body), Cause: perr},
			StatusCode: resp.StatusCode, ResponseHeaders: headers, ResponseBody: string(body), URL: url, RequestBodyValues: req,
		}, nil)
	}
	return raw, nil
}

// LoadAPIKey mirrors loadApiKey; env is consulted when apiKey is nil.
func LoadAPIKey(apiKey *string, envVar, paramName, description string, getenv func(string) (string, bool)) (string, error) {
	if apiKey != nil {
		return *apiKey, nil
	}
	if paramName == "" {
		paramName = "apiKey"
	}
	if getenv != nil {
		if v, ok := getenv(envVar); ok {
			return v, nil
		}
	}
	return "", provider.LoadAPIKeyError(description + " API key is missing. Pass it using the '" + paramName + "' parameter or the " + envVar + " environment variable.")
}
