//go:build e2e

package app

// The status bar over the composer is one capsule: the turn at work with
// its subagents beside it, the subagents alone, the turn alone. Each stands
// in the same capsule, one height, across the composer's column.

import (
	"regexp"
	"testing"
	"time"
)

func testE2EHdcStatusBar(t *testing.T, dark bool) {
	scheme := map[bool]string{false: "light", true: "dark"}[dark]
	noun := hdcPlural("herdr.subagent.noun", "subagent", "subagents", 2)
	for _, st := range []struct {
		name          string
		status        string // p1's agent status
		subs, working bool
	}{
		{"both", "", true, true},
		{"subagents", "idle", true, false},
		{"working", "", false, true},
	} {
		t.Run(st.name, func(t *testing.T) {
			hdcE2EDock, hdcE2EBar = true, true
			hdcE2EFixture = func(fx *hdcFixture) {
				for i := range fx.Snapshot.Panes {
					if fx.Snapshot.Panes[i].PaneID == "p1" && st.status != "" {
						fx.Snapshot.Panes[i].Status = st.status
					}
				}
				if !st.subs {
					// p1's transcript with its Agent calls finished.
					fx.Chats["p1"] = regexp.MustCompile(`"done":\s*false`).ReplaceAll(fx.Chats["p1"], []byte(`"done": true`))
				}
				if !st.working {
					fx.Screens["p1"] = ""
				}
			}
			t.Cleanup(func() { hdcE2EFixture, hdcE2EDock, hdcE2EBar = nil, false, false })
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			tt.SetSize(1500, 900)
			e.until(t, "transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
			polSetTree(e.a, "ui", "chatWidth", "standard")
			e.until(t, "the bar", func() bool {
				return tt.HasText(noun) == st.subs && tt.HasText("Stop") == st.working
			})
			tt.Move(640, 5)
			e.idle(900 * time.Millisecond)
			shot(t, tt, "statusbar-"+st.name+"-"+scheme)
			if st.subs {
				r := e.find(t, noun)
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				e.idle(400 * time.Millisecond)
				shot(t, tt, "statusbar-"+st.name+"-hover-"+scheme)
			}
		})
	}
}

func TestE2EHdcStatusBarLight(t *testing.T) { testE2EHdcStatusBar(t, false) }
func TestE2EHdcStatusBarDark(t *testing.T)  { testE2EHdcStatusBar(t, true) }
