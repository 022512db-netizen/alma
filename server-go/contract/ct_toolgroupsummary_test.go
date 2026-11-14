//go:build contract

package contract

import "testing"

// TestToolGroupSummaryCacheRead: the route only reads the cache (summaries
// are written inside chat turns), so an unknown segment answers null.
func TestToolGroupSummaryCacheRead(t *testing.T) {
	c := newClient(t)
	// route: POST /api/tool-group-summary
	const bad = "messageId, toolCallIds[], and segmentKey are required"
	for _, body := range []any{
		map[string]any{},
		map[string]any{"messageId": "m", "segmentKey": "s"},
		map[string]any{"messageId": "m", "toolCallIds": "x", "segmentKey": "s"},
		map[string]any{"messageId": 1, "toolCallIds": []any{}, "segmentKey": "s"},
		map[string]any{"messageId": "m", "toolCallIds": []any{}, "segmentKey": 2},
	} {
		assertShape(t, "invalid tool-group-summary", c.post("/api/tool-group-summary", body).Want(400).Obj(), obj{"error": bad})
	}
	key := mcToken("ctseg")
	got := c.post("/api/tool-group-summary", map[string]any{"messageId": mcToken("m"), "toolCallIds": []any{"a", "b"}, "segmentKey": key}).Want(200).Obj()
	assertShape(t, "uncached summary", got, obj{"segmentKey": key, "summaries": nil})
	if len(got) != 2 {
		t.Fatalf("unexpected keys in %v", got)
	}
}
