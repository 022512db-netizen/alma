package providers

// G402: per-model API keys (key routes, alma-releases#894) are saved in Go.
// POST and PUT /api/providers with keyRoutes deferred to Node, which seals
// each route's key (provider-key-routes.ts sealKeyRoutes) before Drizzle
// writes the column, so saving a provider with per-model keys woke Node.
// Go seals them the same way: the secrets table's AES-GCM with
// ALMA_SAFE_STORAGE_KEY ("enc:"), or "plain:" without that key, a posted
// route with a blank key keeping the stored route's key.

import (
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/secrets"
)

// keyRoutesColumn is the key_routes column as Drizzle reads it (JSON.parse
// of the text; null for NULL). ok=false: Node would throw reading it.
func keyRoutesColumn(raw any) (any, bool) {
	if raw == nil {
		return nil, true
	}
	s, ok := asText(raw)
	if !ok {
		return nil, false
	}
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		return nil, false
	}
	return v, true
}

// sealedKeyRoutes is sealKeyRoutes(posted, stored) as the column binds it:
// nil (NULL) for no routes, else Drizzle's JSON text. ok=false leaves the
// write to Node (no key source, or a key that is not UTF-8).
func sealedKeyRoutes(posted, stored any) (any, bool) {
	if posted == nil {
		return nil, true
	}
	if KeyRoutesKey == nil {
		return nil, false
	}
	key := secrets.Key(KeyRoutesKey())
	before := map[string]string{}
	for _, r := range parseKeyRoutes(stored) {
		before[r.id] = r.apiKey
	}
	var out []any
	for _, r := range parseKeyRoutes(posted) {
		apiKey := before[r.id]
		if r.apiKey != "" {
			if !utf8.ValidString(r.apiKey) {
				return nil, false
			}
			apiKey = secrets.SealKey(key, r.apiKey)
		}
		if apiKey == "" {
			continue
		}
		o := jsonx.NewObject()
		o.Set("id", r.id)
		o.Set("apiKey", apiKey)
		models := make([]any, len(r.models))
		for i, m := range r.models {
			models[i] = m
		}
		o.Set("models", models)
		if r.name != "" {
			o.Set("name", r.name)
		}
		if len(r.patterns) > 0 {
			ps := make([]any, len(r.patterns))
			for i, p := range r.patterns {
				ps[i] = p
			}
			o.Set("modelPatterns", ps)
		}
		out = append(out, o)
	}
	if len(out) == 0 {
		return nil, true
	}
	return jsonx.MarshalString(out), true
}
