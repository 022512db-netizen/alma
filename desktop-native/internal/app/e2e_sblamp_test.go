//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2ESbLamp points at a sidebar title in each mode and scheme: the
// row's word lights around the pointer (sidebar_lamp.go), the open row
// stays as it is, and the light fades out once the pointer leaves.
func TestE2ESbLamp(t *testing.T) {
	x := sbmoE2E(t)
	lamp := func(id string) *sbLampSt {
		sbLampsMu.Lock()
		defer sbLampsMu.Unlock()
		return sbLamps[x.a][id]
	}
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		for _, mode := range []string{"simple", "project"} {
			x.setMode(mode, nil)
			x.a.navigate(x.ids["Plan the launch"])
			x.reset()
			for _, title := range []string{"Design review notes", "Plan the launch"} {
				r, ok := x.tt.Find(title)
				if !ok || r.X > 270 {
					t.Fatalf("%s/%s: row %q not found", scheme, mode, title)
				}
				x.tt.Move(r.X+r.W*.4, r.Y+r.H/2)
				x.wait(500 * time.Millisecond)
				st := lamp(x.ids[title])
				if title == "Plan the launch" { // the open row takes no light
					if st != nil {
						t.Errorf("%s/%s: the open row is lit (si=%.2f)", scheme, mode, st.si)
					}
					continue
				}
				x.shot(scheme + "-sblamp-" + mode)
				if st == nil || st.si < .95 {
					t.Errorf("%s/%s: %q not lit under the pointer: %+v", scheme, mode, title, st)
				}
				// Along the word (r is the whole row), the light follows.
				x.tt.Move(r.X+r.W*.7, r.Y+r.H/2)
				x.wait(500 * time.Millisecond)
				x.shot(scheme + "-sblamp-" + mode + "-end")
			}
			x.tt.Move(700, 400)
			x.wait(1200 * time.Millisecond)
			if st := lamp(x.ids["Design review notes"]); st != nil {
				t.Errorf("%s/%s: the light stayed after the pointer left (si=%.2f)", scheme, mode, st.si)
			}
		}
	}
}
