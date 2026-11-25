package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Live thinking grows as it streams and never shrinks on the way (Discord,
// tangcuyu: the thinking shook while it refreshed). Drawn as finished
// Markdown, a delta ending in "\n-" read as a heading's underline (the
// block jumped ~50px taller for a frame), one ending in "\n\n*" as a
// list item, and the next delta took it back.
const rjThink = "**Weighing the options**\n\nThe user wants the `settings` page split into sections, so I should look at how the fields are grouped today before moving anything around.\nPlan:\n- read the current layout\n- group the fields by how often they change\n\n**Checking the code**\n\nNext I will open the *settings* view and the form helpers it uses, then decide where the Advanced fold goes."

func TestReasoningStreamDoesNotShake(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, ts := liveApp()
	a.generating["t1"] = true
	user := mustMsg("u1", "user", "Split the settings page", 0)
	asst := mustMsg("a1", "assistant", "", 1)
	set := func(n int) {
		b, _ := json.Marshal(map[string]any{"type": "reasoning", "text": rjThink[:n], "state": "streaming"})
		var p api.Part
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		m := asst
		m.Message.Parts = []api.Part{p}
		nd := *ts.data
		nd.Messages = []api.Message{user, m}
		ts.data = &nd
	}
	set(1)
	tt := ui.NewTester(a.View, 900, 640)
	tt.SetScale(2)
	rfFrames(tt, 30)
	// The segment runs from its header to the gap row under it.
	height := func() float32 {
		hd, ok1 := tt.Find("Thinking")
		orb, ok2 := tt.Find("Following the thread")
		if !ok1 || !ok2 {
			t.Fatalf("no live segment: %q", tt.Texts())
		}
		return orb.Y - hd.Y
	}
	last := height()
	for n := 1; n <= len(rjThink); n += 2 {
		set(n)
		for f := 0; f < 2; f++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			h := height()
			if h < last-.5 {
				t.Fatalf("at %q the thinking shrank from %.1f to %.1f", rjThink[max(0, n-16):n], last, h)
			}
			last = h
		}
	}
	rfFrames(tt, 30)
	if !tt.HasText("Checking the code") {
		t.Fatalf("the thinking did not finish showing: %q", tt.Texts())
	}
}
