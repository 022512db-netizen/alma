package nodebridge

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// call posts body to a bridge endpoint and returns its decoded JSON answer.
func (c *Client) call(ctx context.Context, path string, body any) (any, error) {
	return c.callWith(ctx, c.HTTP, path, body)
}

// callWith is call through hc (turnHTTP for calls with no deadline of their own).
func (c *Client) callWith(ctx context.Context, hc *http.Client, path string, body any) (any, error) {
	addr := c.Addr()
	if addr == "" {
		return nil, fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+path, bytes.NewReader(jsonx.Marshal(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		if len(data) > 4096 {
			data = data[:4096]
		}
		return nil, fmt.Errorf("nodebridge: %s: HTTP %d %s", path, resp.StatusCode, data)
	}
	return jsonx.Parse(data)
}

// CapOp is one call into Node's model-capabilities module (it keeps the
// models.dev, aihubmix and ACP catalogs in memory): Fn is forApi,
// forApiSync, withOverrides or withOverridesSync; Options goes to the
// withOverrides variants as is.
type CapOp struct {
	Fn           string
	ModelID      string
	ProviderType string
	Options      *jsonx.Object
}

// ModelCapabilities runs ops in Node and returns their results in order.
// warm first loads the capabilities cache when it is not ready yet.
func (c *Client) ModelCapabilities(ctx context.Context, warm bool, ops []CapOp) ([]any, error) {
	res, _, err := c.capabilities(ctx, warm, false, ops)
	return res, err
}

// ProvidersList is ModelCapabilities(ctx, true, ops) and then
// PluginProviders, in one round trip: what GET /api/providers needs.
func (c *Client) ProvidersList(ctx context.Context, ops []CapOp) (results, plugins []any, err error) {
	return c.capabilities(ctx, true, true, ops)
}

func (c *Client) capabilities(ctx context.Context, warm, withPlugins bool, ops []CapOp) ([]any, []any, error) {
	list := make([]any, len(ops))
	for i, op := range ops {
		o := jsonx.NewObject()
		o.Set("fn", op.Fn)
		o.Set("modelId", op.ModelID)
		o.Set("providerType", op.ProviderType)
		if op.Options != nil {
			o.Set("options", op.Options)
		}
		list[i] = o
	}
	b := jsonx.NewObject()
	b.Set("warm", warm)
	b.Set("ops", list)
	if withPlugins {
		b.Set("pluginProviders", true)
	}
	v, err := c.call(ctx, "/__alma_go/model-capabilities", b)
	if err != nil {
		return nil, nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, nil, fmt.Errorf("nodebridge: model-capabilities: bad answer")
	}
	res, _ := o.Val("results").([]any)
	if len(res) != len(ops) {
		return nil, nil, fmt.Errorf("nodebridge: model-capabilities: %d results for %d ops", len(res), len(ops))
	}
	if !withPlugins {
		return res, nil, nil
	}
	plugins, ok := o.Val("plugins").([]any)
	if !ok {
		return nil, nil, fmt.Errorf("nodebridge: model-capabilities: bad answer")
	}
	return res, plugins, nil
}

// ModelPricing is getModelPricing(modelID, providerType) (B90): the
// pricing of the capabilities lookup, from the catalogs Node keeps in
// memory; nil when it has none.
func (c *Client) ModelPricing(ctx context.Context, modelID, providerType string) (any, error) {
	res, err := c.ModelCapabilities(ctx, false, []CapOp{{Fn: "pricing", ModelID: modelID, ProviderType: providerType}})
	if err != nil {
		return nil, err
	}
	return res[0], nil
}

// PluginProviders returns what GET /api/providers lists for the plugin
// providers (getPluginProvidersForAPI).
func (c *Client) PluginProviders(ctx context.Context) ([]any, error) {
	return c.list(ctx, "/__alma_go/plugin-providers")
}

// PluginModels returns what GET /api/models lists for the plugin providers.
func (c *Client) PluginModels(ctx context.Context) ([]any, error) {
	return c.list(ctx, "/__alma_go/plugin-models")
}

func (c *Client) list(ctx context.Context, path string) ([]any, error) {
	v, err := c.call(ctx, path, jsonx.NewObject())
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return nil, fmt.Errorf("nodebridge: %s: bad answer", path)
	}
	l, ok := o.Val("data").([]any)
	if !ok {
		return nil, fmt.Errorf("nodebridge: %s: bad answer", path)
	}
	return l, nil
}

// ProviderModelsWritten tells Node a provider's model list changed (PUT
// /api/providers/:id/models): the usage-stats cache must recost.
func (c *Client) ProviderModelsWritten(ctx context.Context) error {
	b := jsonx.NewObject()
	b.Set("usageStats", true)
	return c.post(ctx, "/__alma_go/providers-written", b)
}

// SecretsWritten tells Node the Go server changed the secrets table (B52):
// secretsService drops its decrypted-value cache.
func (c *Client) SecretsWritten(ctx context.Context) error {
	return c.post(ctx, "/__alma_go/secrets-written", jsonx.NewObject())
}

// UsagePricing is GET /api/usage/stats's lookups into Node (B53): whether
// the price list is loaded (a load starts when it is not), each model's
// resolveModelPricing (nil when none, all nil while loading) and each
// provider id's registered plugin-provider name (nil when it is not one).
func (c *Client) UsagePricing(ctx context.Context, models, providerIDs []string) (ready bool, pricing, plugins []any, err error) {
	strs := func(l []string) []any {
		out := make([]any, len(l))
		for i, s := range l {
			out[i] = s
		}
		return out
	}
	b := jsonx.NewObject()
	b.Set("models", strs(models))
	b.Set("providerIds", strs(providerIDs))
	v, err := c.call(ctx, "/__alma_go/usage-pricing", b)
	if err != nil {
		return false, nil, nil, err
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return false, nil, nil, fmt.Errorf("nodebridge: usage-pricing: bad answer")
	}
	if e, ok := o.Val("error").(string); ok {
		return false, nil, nil, fmt.Errorf("nodebridge: usage-pricing: %s", e)
	}
	ready, ok1 := o.Val("ready").(bool)
	pricing, ok2 := o.Val("pricing").([]any)
	plugins, ok3 := o.Val("plugins").([]any)
	if !ok1 || !ok2 || !ok3 || len(pricing) != len(models) || len(plugins) != len(providerIDs) {
		return false, nil, nil, fmt.Errorf("nodebridge: usage-pricing: bad answer")
	}
	return ready, pricing, plugins, nil
}
