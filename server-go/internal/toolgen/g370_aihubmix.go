package toolgen

import (
	"context"
	"database/sql"
	"sync/atomic"
)

// G370: an aihubmix tool model is built in Go once the server hands over
// AIHubMix's catalog (getAihubmixModelMetadata), which picks its wire.

type aihubmixLookupFunc = func(ctx context.Context, modelID string) bool

var aihubmixLookup atomic.Pointer[aihubmixLookupFunc]

// SetAihubmixLookup sets the catalog answer (modelcaps.Catalog
// .AihubmixResponses); nil leaves aihubmix to Node.
func SetAihubmixLookup(fn func(ctx context.Context, modelID string) bool) {
	if fn == nil {
		aihubmixLookup.Store(nil)
		return
	}
	f := aihubmixLookupFunc(fn)
	aihubmixLookup.Store(&f)
}

// aihubmixWire is ai-model.ts's provider.isResponseAPI || metadata
// ?.endpoints.includes('responses'); nil when Go has no catalog.
func aihubmixWire(ctx context.Context, db *sql.DB, providerID, modelID string) *bool {
	look := aihubmixLookup.Load()
	if look == nil {
		return nil
	}
	var resp sql.NullBool
	_ = db.QueryRowContext(ctx, `SELECT is_response_api FROM providers WHERE id = ?`, providerID).Scan(&resp)
	on := resp.Bool || (*look)(ctx, modelID)
	return &on
}
