package mobilepush

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// timeOf is mobile-push.ts timeOf: Date.parse(updatedAt) || 0, in ms.
// ok=false for a timestamp this port does not parse as Date.parse would
// (Node writes toISOString()).
func timeOf(d device) (float64, bool) {
	t, err := time.Parse(time.RFC3339Nano, d.updatedAt)
	if err != nil {
		return 0, false
	}
	return float64(t.UnixMilli()), true
}

// PairedPhones is MobilePushService.listPairedPhones: one row per phone
// (findDuplicateDevices' stale rows left out), newest first. errDefer for
// a row this port would not read as Node does.
func PairedPhones(ctx context.Context, db *sql.DB) ([]*jsonx.Object, error) {
	all, err := devices(ctx, db)
	if err != nil {
		return nil, errDefer
	}
	at := make([]float64, len(all))
	for i, d := range all {
		t, ok := timeOf(d)
		if !ok {
			return nil, errDefer
		}
		at[i] = t
	}
	// findDuplicateDevices: every group of two or more keeps its newest
	// (the first of a stable sort, newest first).
	groups := map[string][]int{}
	var order []string
	for i, d := range all {
		key := "token:" + d.token
		if truthy(d.deviceID) {
			key = "id:" + *d.deviceID
		} else if truthy(d.deviceName) {
			key = "name:" + d.platform + ":" + *d.deviceName
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
	}
	stale := map[string]bool{}
	for _, k := range order {
		g := append([]int(nil), groups[k]...)
		if len(g) < 2 {
			continue
		}
		sort.SliceStable(g, func(a, b int) bool { return at[g[a]] > at[g[b]] })
		for _, i := range g[1:] {
			stale[all[i].token] = true
		}
	}
	idx := make([]int, 0, len(all))
	for i, d := range all {
		if !stale[d.token] {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return at[idx[a]] > at[idx[b]] })
	out := make([]*jsonx.Object, 0, len(idx))
	for _, i := range idx {
		d := all[i]
		o := jsonx.NewRecord(6)
		o.Set("id", rowID(d))
		o.Set("name", strOrNull(d.deviceName))
		o.Set("appVersion", strOrNull(d.appVersion))
		o.Set("platform", d.platform)
		if at[i] != 0 {
			o.Set("lastSeenAt", at[i])
		} else {
			o.Set("lastSeenAt", nil)
		}
		o.Set("revocable", truthy(d.deviceID))
		out = append(out, o)
	}
	return out, nil
}
