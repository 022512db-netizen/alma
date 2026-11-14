package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(proxy) B36: the Responses / Anthropic proxy routes Go serves
// keep the provider lookup, the request schemas, the OpenAI SDK's request
// shape and the model API-type cache in Node (electron/go-proxy-bridge.ts).
// The calls have no deadline of their own (a Copilot token refresh may take
// a while); ctx cancels them.

// ProxyPrepare is /__alma_go/proxy/prepare: the route up to its first
// upstream request. The answer's "kind" is "node", "reply" or "go".
func (c *Client) ProxyPrepare(ctx context.Context, route, providerID, authorization string, hasAuth bool, body any) (*jsonx.Object, error) {
	in := jsonx.NewObject()
	in.Set("route", route)
	in.Set("providerId", providerID)
	if hasAuth {
		in.Set("authorization", authorization)
	}
	in.Set("body", body)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/proxy/prepare", in)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: proxy/prepare: bad answer")
	}
	return o, nil
}

// ProxyJSONError is V8's JSON.parse error message for text ("" when it
// parses).
func (c *Client) ProxyJSONError(ctx context.Context, text string) (string, error) {
	in := jsonx.NewObject()
	in.Set("text", text)
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/proxy/json-error", in)
	if err != nil {
		return "", err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", fmt.Errorf("nodebridge: proxy/json-error: bad answer")
	}
	msg, _ := o.Val("message").(string)
	return msg, nil
}

// ProxyAPIType records what a request learned about a model: "chat" (its
// chat/completions request worked) or "responses" (it is not a chat model).
func (c *Client) ProxyAPIType(ctx context.Context, baseURL, model, typ string) error {
	in := jsonx.NewObject()
	in.Set("baseUrl", baseURL)
	in.Set("model", model)
	in.Set("type", typ)
	_, err := c.callWith(ctx, turnHTTP, "/__alma_go/proxy/api-type", in)
	return err
}
