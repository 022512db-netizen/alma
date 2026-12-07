package nodebridge

import (
	"context"
	"fmt"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// go-bridge(media) B32: the image and presentation routes Go serves keep
// their heavy work in Node (electron/go-media-bridge.ts): plugin
// providers, image generation, the presentation state store and the
// PowerPoint renderer. These calls have no deadline of their own: Node's
// routes have none either.

// ImagePluginModels is getImageModels' plugin step: the
// {value,label,provider} entries of authenticated plugin providers'
// enabled imageOutput models. None, without asking, while Go's
// enabled-plugin set rules out every provider (G1).
func (c *Client) ImagePluginModels(ctx context.Context) ([]any, error) {
	const path = "/__alma_go/image/plugin-models"
	if c.goEmpty(ctx) {
		return []any{}, nil
	}
	if c.idle() && c.PluginCache != nil { // G46: dormant plugins' last answer
		if l, _, ok := c.PluginCache.Get(ctx, path); ok {
			return jsonx.DeepClone(l).([]any), nil
		}
	}
	v, err := c.callWith(ctx, turnHTTP, path, jsonx.NewObject())
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: image/plugin-models: bad answer")
	}
	l, ok := o.Val("data").([]any)
	if !ok {
		return nil, fmt.Errorf("nodebridge: image/plugin-models: bad answer")
	}
	if c.PluginCache != nil && o.Val("settled") == true {
		c.PluginCache.Put(ctx, path, jsonx.DeepClone(l).([]any), -1)
	}
	return l, nil
}

// MediaCall posts body to a media bridge endpoint (image/generate,
// presentations/model, presentations/preview) and returns its JSON object
// answer. ctx cancels the call; Node sees the bridge request close.
func (c *Client) MediaCall(ctx context.Context, op string, body *jsonx.Object) (*jsonx.Object, error) {
	switch op {
	case "image/generate", "presentations/model", "presentations/preview":
	default:
		return nil, fmt.Errorf("nodebridge: unknown media op %q", op)
	}
	v, err := c.callWith(ctx, turnHTTP, "/__alma_go/"+op, body)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: %s: bad answer", op)
	}
	return o, nil
}
