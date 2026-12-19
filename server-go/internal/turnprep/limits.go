package turnprep

// G7 (d) step 2 part 3: contextLimits.ts recordRejection for a turn Node does
// not hold (turns/localbridge.go). Node keeps the store in memory from
// initContextLimits and rewrites <userData>/context-limits.json whole on each
// change; with Node idle nobody else writes the file, so reading it fresh is
// the store Node would hold. A Node that is up keeps its own copy and its
// next write drops ours ("best-effort: losing it costs one more rejection"),
// so this runs only for a turn Node does not hold.

import (
	"math"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// LimitKey is contextLimits.ts contextLimitKey: a learned limit belongs to
// one provider's endpoint, so the store is keyed provider:model, not by the
// model id alone (Discord: kenton).
func LimitKey(providerID, modelID string) string {
	if providerID != "" && modelID != "" {
		return providerID + ":" + modelID
	}
	return modelID
}

// limitsStore is initContextLimits' store: the file's entries whose
// rejectedAt or acceptedAt is a number, in the file's order (an unreadable
// file is empty).
func limitsStore(dataDir string) *jsonx.Object {
	out := jsonx.NewObject()
	b, err := os.ReadFile(filepath.Join(dataDir, "context-limits.json"))
	if err != nil {
		return out
	}
	v, err := jsonx.Parse(b)
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		return out
	}
	for _, k := range o.Keys() {
		if e, ok := jsonx.AsObject(o.Val(k)); ok && limitEntry(e) {
			out.Set(k, e)
		}
	}
	return out
}

// ApplyRejection is recordRejection over store (in place): it answers false
// when Node's would leave the store as it is (no key, a size that is not a
// finite number above 1000, or a rejection at or below it already).
func ApplyRejection(store *jsonx.Object, modelKey string, rejected float64, nowMs int64) bool {
	if modelKey == "" || math.IsNaN(rejected) || math.IsInf(rejected, 0) || rejected <= 1000 {
		return false
	}
	var accepted any
	hasAccepted := false
	if e, ok := jsonx.AsObject(store.Val(modelKey)); ok {
		if r, ok := e.Val("rejectedAt").(float64); ok && r <= rejected {
			return false
		}
		// existing?.acceptedAt, whatever the file held (undefined is left out).
		accepted, hasAccepted = e.Get("acceptedAt")
	}
	entry := jsonx.NewObject()
	entry.Set("rejectedAt", rejected)
	if hasAccepted {
		entry.Set("acceptedAt", accepted)
	}
	entry.Set("updatedAt", float64(nowMs))
	store.Set(modelKey, entry) // Map.set keeps an existing key's place
	return true
}

// RecordRejection is recordRejection + persist against the file: false when
// nothing changed or there is no data directory (Node's storePath unset).
func RecordRejection(dataDir, modelKey string, rejected float64, nowMs int64) (bool, error) {
	if dataDir == "" {
		return false, nil
	}
	store := limitsStore(dataDir)
	if !ApplyRejection(store, modelKey, rejected, nowMs) {
		return false, nil
	}
	// JSON.stringify(Object.fromEntries(store), null, 2), written in place.
	return true, os.WriteFile(filepath.Join(dataDir, "context-limits.json"), jsonx.MarshalIndent(store, "  "), 0o644)
}

// RejectionAt is the store's rejectedAt for modelKey (ok false: no entry).
func RejectionAt(dataDir, modelKey string) (float64, bool) {
	e, ok := jsonx.AsObject(limitsStore(dataDir).Val(modelKey))
	if !ok {
		return 0, false
	}
	r, _ := e.Val("rejectedAt").(float64)
	return r, true
}

// ExpectRejection is the rejectedAt recordRejection(modelKey, rejected)
// would leave in the file's store (0: no entry), and whether it changes it
// (the finish shadow's expectation, turns/localbridge.go).
func ExpectRejection(dataDir, modelKey string, rejected float64) (float64, bool) {
	store := limitsStore(dataDir)
	changed := ApplyRejection(store, modelKey, rejected, 0)
	e, ok := jsonx.AsObject(store.Val(modelKey))
	if !ok {
		return 0, changed
	}
	r, _ := e.Val("rejectedAt").(float64)
	return r, changed
}

// ApplyAcceptance is recordAcceptance over store (in place) — G7 (d) step 4,
// a Node-less turn's finish: false when Node's would leave the store as it
// is (no key, a size that is not a finite number above 1000, or an
// acceptance at or above it already). A key with no entry gets one: the
// window a catalog does not know grows to what went through (Discord:
// tangcuyu).
func ApplyAcceptance(store *jsonx.Object, modelKey string, accepted float64, nowMs int64) bool {
	if modelKey == "" || math.IsNaN(accepted) || math.IsInf(accepted, 0) || accepted <= 1000 {
		return false
	}
	e, ok := jsonx.AsObject(store.Val(modelKey))
	if !ok {
		entry := jsonx.NewObject()
		entry.Set("acceptedAt", accepted)
		entry.Set("updatedAt", float64(nowMs))
		store.Set(modelKey, entry)
		return true
	}
	// (existing.acceptedAt ?? 0) >= acceptedTokens: NaN compares false.
	if cur := jsonx.ToNumber(e.Val("acceptedAt")); cur >= accepted {
		return false
	}
	// { ...existing, acceptedAt, updatedAt }: the file's keys in their
	// order, an acceptedAt it lacked after them.
	entry := e.Clone()
	entry.Set("acceptedAt", accepted)
	entry.Set("updatedAt", float64(nowMs))
	store.Set(modelKey, entry)
	return true
}

// RecordAcceptance is recordAcceptance + persist against the file (G7 (d)
// step 4): false when nothing changed or there is no data directory.
func RecordAcceptance(dataDir, modelKey string, accepted float64, nowMs int64) (bool, error) {
	if dataDir == "" {
		return false, nil
	}
	store := limitsStore(dataDir)
	if !ApplyAcceptance(store, modelKey, accepted, nowMs) {
		return false, nil
	}
	return true, os.WriteFile(filepath.Join(dataDir, "context-limits.json"), jsonx.MarshalIndent(store, "  "), 0o644)
}
