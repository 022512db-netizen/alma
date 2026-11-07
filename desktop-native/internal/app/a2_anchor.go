package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// SettingsWindow.tsx's "tab#anchor": the window opens on the tab, then
// scrolls the element with the anchor's id into view and gives it the
// settings-anchor-highlight class for 2s (a primary border and two 1s
// box-shadow pulses, index.css). The Channels tab takes the anchor as its
// sub-tab instead (settingsChannelTab.ts routeChannelAnchor).

// a2Anc is the anchor being shown. One Settings window, so one anchor.
var a2Anc struct {
	id     string
	start  time.Time
	reveal bool
}

const a2AncFor = 2 * time.Second

// a2ChannelAnchors are routeChannelAnchor's sub-tabs.
var a2ChannelAnchors = map[string]bool{"telegram": true, "discord": true, "feishu": true, "lark": true, "weixin": true, "email": true}

// a2TakeAnchor consumes a.settingsAnchor once the tab it belongs to draws.
func (a *App) a2TakeAnchor(c *ui.Context, tab string) {
	id := a.settingsAnchor
	if id == "" {
		return
	}
	a.settingsAnchor = ""
	if tab == "channels" {
		a.w7ChAnchor(id) // w7_reentry.go: the deep-linked tab remounts
		if a2ChannelAnchors[id] {
			pageState[chState](&a.sw, "channels").tab = id
		}
		return
	}
	a2Anc.id, a2Anc.start, a2Anc.reveal = id, c.Now(), true
}

// a2Card is sCard with the element id an anchor can name.
func a2Card(id string, c *ui.Context, p *theme.Palette, fn func()) ui.Element {
	return a2Mark(c, p, id, sCard(c, p, fn))
}

// a2Mark scrolls el into view the frame its anchor arrives and highlights
// it for 2s.
func a2Mark(c *ui.Context, p *theme.Palette, id string, el ui.Element) ui.Element {
	if id == "" || a2Anc.id != id {
		return el
	}
	if a2Anc.reveal {
		a2Anc.reveal = false
		el.ScrollIntoView()
	}
	t := c.Now().Sub(a2Anc.start)
	if t >= a2AncFor || t < 0 {
		a2Anc.id = ""
		return el
	}
	el.Border(1, p.Primary)
	if r, al := a2Pulse(t); r > 0 {
		el.Shadow(0, 0, 0, r, p.Primary.Alpha(al))
	}
	c.After(16 * time.Millisecond)
	return el
}

// a2Pulse is settings-highlight-pulse at t (keyframes 0: 0 α.4, 50%: 4px
// α.2, 100%: 0 α0; ease-in-out, 1s, twice).
func a2Pulse(t time.Duration) (spread, alpha float32) {
	f := math.Mod(t.Seconds(), 1)
	ease := func(x float64) float64 { return (1 - math.Cos(x*math.Pi)) / 2 }
	if f < 0.5 {
		k := ease(f * 2)
		return float32(4 * k), float32(0.4 - 0.2*k)
	}
	k := ease((f - 0.5) * 2)
	return float32(4 * (1 - k)), float32(0.2 * (1 - k))
}

// a2ChatRadioID names ChatSettings' two radio cards.
var a2ChatRadioID = map[string]string{
	"chat.defaultToolSelection":  "settings-chat-tool-selection",
	"chat.defaultSkillSelection": "settings-chat-skill-selection",
}
