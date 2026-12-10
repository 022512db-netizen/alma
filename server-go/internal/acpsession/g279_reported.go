package acpsession

import (
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ReportedWindowsFile is where contextLimits.ts keeps the reported windows.
const ReportedWindowsFile = "reported-context-windows.json"

func plausibleWindow(w float64) bool {
	return !math.IsNaN(w) && !math.IsInf(w, 0) && w >= 1000 && w <= ImplausibleWindow
}

// RecordReportedWindowFile is recordReportedContextWindow on
// <dataDir>/reported-context-windows.json, for a Node that is not running:
// the store initContextLimits loads, the report set (the latest wins), the
// file rewritten whole — nothing when it already says so (G279).
func RecordReportedWindowFile(dataDir, key string, window float64, now time.Time) error {
	if key == "" || !plausibleWindow(window) {
		return nil
	}
	path := filepath.Join(dataDir, ReportedWindowsFile)
	store := jsonx.NewObject()
	if b, err := os.ReadFile(path); err == nil {
		if v, err := jsonx.Parse(b); err == nil {
			if o, ok := jsonx.AsObject(v); ok {
				for _, k := range o.Keys() {
					e, ok := jsonx.AsObject(o.Val(k))
					if !ok {
						continue
					}
					if w, ok := e.Val("window").(float64); ok && plausibleWindow(w) {
						store.Set(k, e)
					}
				}
			}
		}
	}
	rounded := math.Floor(window)
	if e, ok := jsonx.AsObject(store.Val(key)); ok && e.Val("window") == any(rounded) {
		return nil
	}
	e := jsonx.NewObject()
	e.Set("window", rounded)
	e.Set("updatedAt", float64(now.UnixMilli()))
	store.Set(key, e)
	return os.WriteFile(path, jsonx.MarshalIndent(store, "  "), 0o644)
}

// ReportedWindows is getReportedContextWindow over the store initContextLimits
// loads from <dataDir>/reported-context-windows.json (the plausible entries;
// none when the file is missing or unreadable).
func ReportedWindows(dataDir string) func(key string) (int, bool) {
	store := map[string]int{}
	if b, err := os.ReadFile(filepath.Join(dataDir, ReportedWindowsFile)); err == nil {
		if v, err := jsonx.Parse(b); err == nil {
			if o, ok := jsonx.AsObject(v); ok {
				for _, k := range o.Keys() {
					if e, ok := jsonx.AsObject(o.Val(k)); ok {
						if w, ok := e.Val("window").(float64); ok && plausibleWindow(w) {
							store[k] = int(w)
						}
					}
				}
			}
		}
	}
	return func(key string) (int, bool) {
		w, ok := store[key]
		return w, ok
	}
}
