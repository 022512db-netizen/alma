//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"
)

// TestE2EMsSvgBlock: in a thread whose artifacts live in the workspace, a
// reply's ```svg block shows the image, and Code swaps in its source.
func TestE2EMsSvgBlock(t *testing.T) {
	reply := "Here is the logo:\n\n```svg\n<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 240 120\" width=\"240\" height=\"120\"><rect x=\"8\" y=\"8\" width=\"104\" height=\"104\" rx=\"16\" fill=\"#e5533d\"/><circle cx=\"176\" cy=\"60\" r=\"48\" fill=\"#2f7bf6\"/><text x=\"60\" y=\"68\" text-anchor=\"middle\" font-size=\"28\" fill=\"#fff\">SVG</text></svg>\n```\n\nDone."
	id := "ms-svg"
	u, r := id+"-u", id+"-a"
	th := map[string]any{
		"id": id, "title": "SVG", "model": "fake:fake-1", "enableArtifacts": true,
		"metadata":  map[string]any{"activePath": []string{u, r}},
		"createdAt": "2026-11-22T11:00:00.000Z", "updatedAt": "2026-11-22T11:00:20.000Z",
		"messages": []any{
			map[string]any{"id": u, "role": "user", "parts": []any{map[string]any{"type": "text", "text": "draw a logo"}}, "_parentId": nil, "_depth": 0, "_createdAt": "2026-11-22T11:00:00.000Z"},
			map[string]any{"id": r, "role": "assistant", "parts": []any{map[string]any{"type": "step-start"}, map[string]any{"type": "text", "text": reply, "state": "done"}}, "_parentId": u, "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": "2026-11-22T11:00:02.000Z"},
		},
	}
	seed, _ := json.Marshal(map[string]any{"threads": []any{th}})
	a, p, tt, _ := msgE2EStart(t, string(seed))
	defer a.Close()
	a.openThread(id)
	p.until(t, id, 10*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
	})
	tt.Move(640, 20)
	tt.Advance(700 * time.Millisecond)
	var st *msSvgState
	for _, s := range msSvgStates {
		st = s
	}
	if st == nil || st.svg == nil {
		t.Fatalf("the svg block did not render as an image: %+v", st)
	}
	shot(t, tt, "ms-svg-image")
	st.code = true
	tt.Advance(300 * time.Millisecond)
	shot(t, tt, "ms-svg-code")
}
