package providerutils

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// PostJSONVersioned is PostJSON for providers that bundle a different
// provider-utils release: utilsVersion replaces Version in the
// "ai-sdk/provider-utils/<v>" user-agent suffix (OpenRouter bundles 5.0.0).
// Header names are sent exactly as given (then canonicalised by net/http).
func PostJSONVersioned(ctx context.Context, o PostJSONOptions, utilsVersion string) (*http.Response, map[string]string, error) {
	payload, err := jsjson.Marshal(o.Body)
	if err != nil {
		return nil, nil, err
	}
	headers := CombineHeaders(map[string]string{"Content-Type": "application/json"}, o.Headers)
	fetch := o.Fetch
	if fetch == nil {
		fetch = DefaultFetch
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range WithUserAgentSuffix(headers, "ai-sdk/provider-utils/"+utilsVersion, RuntimeUserAgent()) {
		req.Header.Set(k, v)
	}
	resp, err := fetch(req)
	if err != nil {
		return nil, nil, handleFetchError(ctx, err, o.URL, o.Body)
	}
	respHeaders := ExtractResponseHeaders(resp)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr != nil {
			return nil, respHeaders, provider.NewAPICallError(provider.APICallError{
				Message: "Failed to process error response", Cause: rerr, StatusCode: resp.StatusCode,
				URL: o.URL, ResponseHeaders: respHeaders, RequestBodyValues: o.Body,
			}, nil)
		}
		onError := o.OnError
		if onError == nil {
			onError = StatusCodeErrorHandler
		}
		return nil, respHeaders, onError(resp, body, o.URL, o.Body)
	}
	return resp, respHeaders, nil
}
