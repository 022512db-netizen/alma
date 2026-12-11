package nodebridge

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// TurnPlugin (B103) is a plugin provider's getSDKConfig() and getSDKType()
// as prepare read them: Go builds getAIModelForPluginProvider's model.
// Fetch: the plugin supplied its own fetch (OAuth headers, request
// rewriting), so every request of the model goes through PluginFetch.
type TurnPlugin struct {
	SDKType         string            `json:"sdkType"`
	APIKey          *string           `json:"apiKey,omitempty"`
	BaseURL         string            `json:"baseURL,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	UseResponsesAPI bool              `json:"useResponsesAPI,omitempty"`
	Fetch           bool              `json:"fetch,omitempty"`
}

// PluginFetch returns the plugin's fetch for a thread's turn, reached
// through POST /__alma_go/plugin-fetch: Node runs
// wrapFetchWithProxy(sdkConfig.fetch)(url, init) and streams the response
// back. The request body travels raw, the rest base64 JSON in X-Alma-Fetch
// {threadId, url, method, headers, body}; the response's status is in
// X-Alma-Status, its headers base64 JSON [[name, value]] in X-Alma-Headers. A
// fetch that threw answers 502 {error}, which becomes the request's error.
func (c *Client) PluginFetch(threadID string) func(*http.Request) (*http.Response, error) {
	return func(req *http.Request) (*http.Response, error) {
		addr := c.addrFor(req.Context())
		if addr == "" {
			return nil, errors.New("nodebridge: Node server is not running")
		}
		headers := map[string]string{}
		for k, v := range req.Header {
			if len(v) > 0 {
				headers[http.CanonicalHeaderKey(k)] = v[0]
			}
		}
		meta, err := json.Marshal(map[string]any{"threadId": threadID, "url": req.URL.String(), "method": req.Method, "headers": headers, "body": req.Body != nil})
		if err != nil {
			return nil, err
		}
		var body io.Reader = http.NoBody
		if req.Body != nil {
			body = req.Body
		}
		breq, err := http.NewRequestWithContext(req.Context(), http.MethodPost, "http://"+addr+"/__alma_go/plugin-fetch", body)
		if err != nil {
			return nil, err
		}
		breq.Header.Set("Content-Type", "application/octet-stream")
		breq.Header.Set("X-Alma-Fetch", base64.StdEncoding.EncodeToString(meta))
		breq.Header.Set(SecretHeader, c.Secret)
		resp, err := turnHTTP.Do(breq)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			defer resp.Body.Close()
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(data, &e) == nil && e.Error != "" {
				return nil, errors.New(e.Error)
			}
			return nil, &TurnHTTPError{Path: "/__alma_go/plugin-fetch", Status: resp.StatusCode, Body: string(data)}
		}
		status, err := strconv.Atoi(resp.Header.Get("X-Alma-Status"))
		if err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("nodebridge: plugin-fetch: bad status %q", resp.Header.Get("X-Alma-Status"))
		}
		h := http.Header{}
		var hs [][2]string
		if raw := resp.Header.Get("X-Alma-Headers"); raw != "" {
			dec, err := base64.StdEncoding.DecodeString(raw)
			if err == nil {
				err = json.Unmarshal(dec, &hs)
			}
			if err != nil {
				resp.Body.Close()
				return nil, fmt.Errorf("nodebridge: plugin-fetch: bad headers: %w", err)
			}
		}
		for _, kv := range hs {
			h.Add(kv[0], kv[1])
		}
		return &http.Response{
			Status:     strconv.Itoa(status) + " " + resp.Header.Get("X-Alma-Status-Text"),
			StatusCode: status,
			Header:     h,
			Body:       resp.Body,
			Request:    req,
			Proto:      "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			ContentLength: -1,
		}, nil
	}
}
