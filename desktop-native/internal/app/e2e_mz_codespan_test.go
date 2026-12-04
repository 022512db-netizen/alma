//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"
)

// TestE2EMzCodeSpan shoots code in a user's bubble beside the same code in
// the reply: a line of inline code in triple backticks, and a fence
// (Discord: humorce).
func TestE2EMzCodeSpan(t *testing.T) {
	ask := "```hello world!```\nWhat is these?\n\n`one` and ```two```\n\n```\ncode\nblock\n```\nafter"
	reply := "Those are Markdown code formatting~\n\nThe triple backticks (```) make a **code block**:\n\n```\ncode\nblock\n```\n\nSingle ones make `inline code`."
	u, r := "mz-cs-u", "mz-cs-a"
	seed, _ := json.Marshal(map[string]any{"threads": []any{map[string]any{
		"id": "mz-cs", "title": "Code spans", "model": "fake:fake-1",
		"metadata":  map[string]any{"activePath": []string{u, r}},
		"createdAt": "2026-12-03T11:00:00.000Z", "updatedAt": "2026-12-03T11:00:20.000Z",
		"messages": []any{
			map[string]any{"id": u, "role": "user", "parts": []any{map[string]any{"type": "text", "text": ask}}, "_parentId": nil, "_depth": 0, "_createdAt": "2026-12-03T11:00:00.000Z"},
			map[string]any{"id": r, "role": "assistant", "parts": []any{map[string]any{"type": "step-start"}, map[string]any{"type": "text", "text": reply, "state": "done"}}, "_parentId": u, "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": "2026-12-03T11:00:02.000Z"},
		},
	}}})
	a, p, tt, _ := msgE2EStart(t, string(seed))
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.msgUI = msgUIState{}
		a.openThread("mz-cs")
		p.until(t, "mz-cs", 10*time.Second, tt, func() bool {
			ts := a.states["mz-cs"]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		tt.Move(640, 20)
		tt.Advance(700 * time.Millisecond)
		tt.Scroll(800, 400, 0, -100000)
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-codespan")
		// The bubble's fence hovered: its copy button sits on the
		// block's own colour.
		tt.Move(1076, 164)
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-codehover")
		// The reply's fence hovered: its copy button's patch is the
		// block's own colour on the white canvas, not a darker square
		// worked out over the grey window, and the button sits in its
		// middle.
		btns := tt.FindAll("Copy code")
		if len(btns) == 0 {
			t.Fatal("no Copy code button")
		}
		btn := btns[0]
		for _, r := range btns[1:] {
			if r.Y > btn.Y {
				btn = r
			}
		}
		tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-replycodehover")
		img := tt.Image()
		px := func(x, y float32) [3]int {
			r, g, b, _ := img.At(int(x*2), int(y*2)).RGBA()
			return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
		}
		near := func(a, b [3]int) bool {
			for i := range a {
				if d := a[i] - b[i]; d > 2 || d < -2 {
					return false
				}
			}
			return true
		}
		cy := btn.Y + btn.H/2
		block := px(btn.X-14, cy)
		for _, x := range []float32{btn.X - .75, btn.X + btn.W + .75} {
			if got := px(x, cy); !near(got, block) {
				t.Errorf("%s: patch beside the copy button is %v, the block %v", scheme, got, block)
			}
		}
	}
	if got := a.mzUserSource(u, ask); got != mzBreaks(mzBlockEnds(ask)) {
		t.Logf("source: %q", got)
	}
}
