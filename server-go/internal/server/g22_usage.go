package server

// G22: GET /api/usage/stats's prices (B53's usage-pricing op) while the
// lazy Node child is idle. Node's answer then is its capabilities cache,
// the providers table and the plugin registry; with Node idle no plugin
// provider is registered, and the cache is the models.dev catalog Go
// already keeps (modelcaps, prewarmed at start).

import (
	"context"
	"database/sql"
	"errors"
	"log"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// errUsageNode sends a lookup Go does not follow to Node.
var errUsageNode = errors.New("usage pricing: Node's")

// usagePricer is usage.Pricer: Go's answer while Node is idle, or with
// Node up when no plugin is named (G210, g210_usagewoken.go), else the
// bridge (kill switch ALMA_NODE_GEN_LAZY_USAGE=1).
func (s *Server) usagePricer(ctx context.Context, models, providerIDs []string) (bool, []any, []any, error) {
	if s.usageInGo(models, providerIDs) {
		ready, pricing, plugins, err := s.idleUsagePricing(ctx, models, providerIDs)
		if err == nil {
			if lazyTrace {
				log.Printf("[usage-g22] prices in Go: %d models, ready=%v", len(models), ready)
			}
			return ready, pricing, plugins, nil
		}
		log.Printf("[usage-g22] prices from Node: %v", err)
	}
	return s.Bridge.UsagePricing(ctx, models, providerIDs)
}

type usageProvider struct {
	typ    string
	models []any // available_models
}

// idleUsagePricing is the usage-pricing op with no plugin registered:
// ready is isCapabilitiesCacheReady (a load starts when it is not);
// pricing[i] is resolveModelPricing(models[i]); plugins are all null.
func (s *Server) idleUsagePricing(ctx context.Context, models, providerIDs []string) (bool, []any, []any, error) {
	ready := s.Caps.Ready()
	if !ready {
		go s.Caps.Ensure(context.WithoutCancel(ctx))
	}
	pricing := make([]any, len(models))
	plugins := make([]any, len(providerIDs))
	if !ready || len(models) == 0 {
		return ready, pricing, plugins, nil
	}
	db := s.DB()
	if db == nil {
		return false, nil, nil, errUsageNode
	}
	provs, err := usageProviders(ctx, db)
	if err != nil {
		return false, nil, nil, err
	}
	for i, m := range models {
		if m == "" {
			continue
		}
		if pricing[i], err = s.resolveModelPricing(ctx, m, provs); err != nil {
			return false, nil, nil, err
		}
	}
	return ready, pricing, plugins, nil
}

// usageProviders is getAllProviders' id, type and availableModels.
func usageProviders(ctx context.Context, db *sql.DB) (map[string]usageProvider, error) {
	rows, err := db.QueryContext(ctx, `SELECT "id", "type", "available_models" FROM "providers"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]usageProvider{}
	for rows.Next() {
		var id, typ, avail sql.NullString
		if err := rows.Scan(&id, &typ, &avail); err != nil {
			return nil, err
		}
		p := usageProvider{typ: typ.String}
		if avail.Valid && avail.String != "" {
			v, err := jsonx.Parse([]byte(avail.String))
			if err != nil {
				return nil, errUsageNode
			}
			switch l := v.(type) {
			case []any:
				p.models = l
			case nil:
			default:
				return nil, errUsageNode // `.find` on something else
			}
		}
		out[id.String] = p
	}
	return out, rows.Err()
}

// resolveModelPricing is APIServer.resolveModelPricing for a provider that
// is not a registered plugin: models.dev's (the memory cache) else the
// provider catalog's capabilities.pricing, the user's override on top.
func (s *Server) resolveModelPricing(ctx context.Context, model string, provs map[string]usageProvider) (any, error) {
	pid, mid, ok := embeddings.ParseModelString(model)
	if !ok {
		pid, mid = "", model
	}
	prov, hasProv := provs[pid]
	var stored *jsonx.Object
	if hasProv {
		for _, m := range prov.models {
			if o, ok := jsonx.AsObject(m); ok {
				if id, ok := o.Val("id").(string); ok && id == mid {
					stored = o
					break
				}
			} else if m != nil {
				return nil, errUsageNode // m?.id on a primitive
			}
		}
	}
	auto, err := s.Caps.PricingSync(ctx, mid, prov.typ)
	if err != nil {
		return nil, err
	}
	if auto == nil && stored != nil {
		if caps, ok := jsonx.AsObject(stored.Val("capabilities")); ok {
			auto = caps.Val("pricing")
		} else if stored.Val("capabilities") != nil {
			return nil, errUsageNode
		}
	}
	var user any
	if stored != nil {
		if ov, ok := jsonx.AsObject(stored.Val("capabilityOverrides")); ok {
			user = ov.Val("pricing")
		} else if stored.Val("capabilityOverrides") != nil {
			return nil, errUsageNode
		}
	}
	if !jsonx.Truthy(user) {
		return auto, nil
	}
	// { ...autoPricing, ...userPricing }
	uo, ok := jsonx.AsObject(user)
	if !ok {
		return nil, errUsageNode
	}
	out := jsonx.NewObject()
	if auto != nil {
		ao, ok := jsonx.AsObject(auto)
		if !ok {
			return nil, errUsageNode
		}
		for _, k := range ao.Keys() {
			out.Set(k, ao.Val(k))
		}
	}
	for _, k := range uo.Keys() {
		out.Set(k, uo.Val(k))
	}
	return out, nil
}
