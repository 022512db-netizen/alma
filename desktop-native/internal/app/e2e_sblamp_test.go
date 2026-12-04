//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
	// A starred row's star takes the light as its title does.
	x.req("PUT", "/api/threads/"+x.ids["Design review notes"], map[string]any{"isFavorited": true, "skipUpdatedAt": true})
	x.wait(500 * time.Millisecond)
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
				if title == "Design review notes" {
					star := ui.Rect{X: r.X + 5, Y: r.Y, W: 20, H: r.H} // r is the row: the star leads its title
					before := lampInkRange(x.tt, star)
					x.tt.Move(star.X+star.W/2, r.Y+r.H/2)
					x.wait(500 * time.Millisecond)
					if after := lampInkRange(x.tt, star); after < before+.04 {
						t.Errorf("%s/%s: the star takes no light: ink range %.3f → %.3f", scheme, mode, before, after)
					}
					x.shot(scheme + "-sblamp-" + mode + "-star")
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
