//go:build contract

package contract

import "testing"

func TestCtRTKStats(t *testing.T) {
	c := newClient(t)
	// route: GET /api/rtk/stats
	r := c.get("/api/rtk/stats").Want(200).Obj()
	assertShape(t, "rtk stats", r, obj{
		"available": "bool",
		"summary": obj{
			"totalCommands": "number", "totalInputTokens": "number", "totalOutputTokens": "number", "totalSavedTokens": "number",
			"avgSavingsPct": "number", "totalTimeMs": "number", "avgTimeMs": "number",
		},
		"daily": "array", "byCommand": "array", "recent": "array",
	})
	// The sandbox has no rtk history database.
	if r["available"] != false || dig(r, "summary", "totalCommands") != 0.0 {
		t.Fatalf("rtk stats in a fresh sandbox: %v", r)
	}
}
