//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

const mzE2ESeed = `{"threads": [{"id": "mz-a", "title": "Chips and bubbles", "model": "fake:fake-1", "metadata": {"activePath": ["mz-a1", "mz-a2"]}, "createdAt": "2026-10-30T10:00:00.000Z", "updatedAt": "2026-10-30T10:00:20.000Z", "messages": [
 {"id": "mz-a1", "role": "user", "parts": [{"type": "text", "text": "Compare **this** with @[Build fix](alma://thread/mz-b) and ` + "`go vet`" + `\nsecond line"}, {"type": "file", "url": "data:text/plain;base64,aGVsbG8K", "mediaType": "text/plain", "filename": "notes.txt"}], "_parentId": null, "_depth": 0, "_metadata": {}, "_createdAt": "2026-10-30T10:00:00.000Z"},
 {"id": "mz-a2", "role": "assistant", "parts": [{"type": "step-start"}, {"type": "reasoning", "text": "The user points at [Build fix](alma://thread/mz-b), so read it first.", "state": "done"}, {"type": "text", "text": "See [Build fix](alma://thread/mz-b) and again [Build fix](alma://thread/mz-b).", "state": "done"}], "_parentId": "mz-a1", "_depth": 1, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-10-30T10:00:05.000Z"}]},
 {"id": "mz-b", "title": "Build fix", "model": "fake:fake-1", "metadata": {"activePath": ["mz-b1"]}, "createdAt": "2026-10-29T10:00:00.000Z", "updatedAt": "2026-10-29T10:00:20.000Z", "messages": [
 {"id": "mz-b1", "role": "user", "parts": [{"type": "text", "text": "Fix the build"}], "_parentId": null, "_depth": 0, "_metadata": {}, "_createdAt": "2026-10-29T10:00:00.000Z"}]}]}`

// TestE2EMzSrc shoots the user bubble (markdown, inline chip, the
// attachment inside below the text), the thinking body's chips and two
// chips of one URI hovered one at a time.
func TestE2EMzSrc(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, mzE2ESeed)
	defer a.Close()
	s := a.srcS()
	const id = "mz-a"
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, "mz-"+scheme+"-"+name) }
		away := func() {
			tt.Move(640, 20)
			tt.Advance(600 * time.Millisecond)
		}
		a.msgUI = msgUIState{}
		a.openThread(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		away()
		// open the thinking phase
		if tt.Click("Expand activity") != nil {
			_ = tt.Click("Thought")
		}
		away()
		sh("rest")
		var occ []string
		p.until(t, "occ chips", 5*time.Second, tt, func() bool {
			occ = occ[:0]
			for k := range s.rects {
				if strings.HasPrefix(k, mzOccScheme+"mz-a2.") {
					occ = append(occ, k)
				}
			}
			return len(occ) >= 2
		})
		if len(occ) >= 2 {
			r := s.rects[occ[0]]
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(300 * time.Millisecond)
			if s.hov[occ[0]] < .9 || s.hov[occ[1]] > .01 {
				t.Errorf("%s: hover shared: %v=%v %v=%v", scheme, occ[0], s.hov[occ[0]], occ[1], s.hov[occ[1]])
			}
			sh("chip-hover")
			away()
		} else {
			t.Errorf("%s: want two occurrence chips, got %v", scheme, occ)
		}
		think := false
		for k := range s.rects {
			if strings.HasPrefix(k, mzOccScheme+"t.mz-a2") {
				think = true
			}
		}
		if !think {
			t.Errorf("%s: no chip in the thinking body", scheme)
		}
		user := false
		for k := range s.rects {
			if strings.HasPrefix(k, "u:mz-a1:") {
				user = true
			}
		}
		if !user {
			t.Errorf("%s: no chip in the user bubble", scheme)
		}
	}
}
