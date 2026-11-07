//go:build e2e

package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestE2ER1Reminders shoots a user bubble whose text carries a system
// reminder and a picked-elements card, at the top of its thread (the
// Electron reference is r1-out/rem/rem-ref.mjs with the same text).
func TestE2ER1Reminders(t *testing.T) {
	remind := "Please fix the header.\n<system-reminder>\nThe user's workspace is /tmp/demo.\nThe preview server runs on :5173.\n</system-reminder>\n" +
		"<system-reminder>alma-picked-elements:" + `{"els":[{"l":"h1","src":"src/App.tsx:19","b":"102×28","n":"Make it bolder","sh":"data:image/svg+xml;base64,` + msgToolsSvg + `"},{"l":"button.primary","src":"src/Nav.tsx:4","n":"Round the corners"}]}` + "\n</system-reminder>"
	var threads []any
	for _, s := range []string{"light", "dark"} {
		threads = append(threads, msgToolsThread("r1-rem-"+s, remind, []map[string]any{{"type": "text", "state": "done", "text": "Done."}}))
	}
	seed, _ := json.Marshal(map[string]any{"threads": threads})
	a, p, tt, _ := msgE2EStart(t, string(seed))
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		id := "r1-rem-" + scheme
		a.msgUI = msgUIState{}
		a.openThread(id)
		p.until(t, id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		rest := func() {
			tt.Move(640, 20)
			for i := 0; i < 20; i++ {
				tt.Advance(100 * time.Millisecond)
			}
		}
		rest()
		sh := "data:image/svg+xml;base64," + msgToolsSvg
		p.until(t, "thumbnail", 10*time.Second, tt, func() bool {
			pic := a.msgState().media.pics[sh]
			return pic != nil && pic.src != nil
		})
		rest()
		shot(t, tt, scheme+"-tools-task")
		s := a.msgTools()
		s.open["rem:"+id+"-u:1"] = true
		rest()
		shot(t, tt, scheme+"-tools-reminder-open")
		for k := range s.open {
			if strings.HasPrefix(k, "rem:") {
				delete(s.open, k)
			}
		}
	}
}
