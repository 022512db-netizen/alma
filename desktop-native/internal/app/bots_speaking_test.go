package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestBotRoomSpeakingOneEntry: a running bot-room turn draws its status
// once — the pulsing dot on the speaking member's chip, and the speaking
// capsule above the composer with the avatar, the name, the turn's clock and
// the spinner. The chip carries no timer of its own, so exactly one clock is
// on screen. ALMA_E2E_SHOTS keeps the light and dark pictures.
func TestBotRoomSpeakingOneEntry(t *testing.T) {
	const thread = "th_room_status"
	clock := regexp.MustCompile(`^\d+:\d\d$`)
	thinking := i18n.T("bots.thinking", "", "name", "Designer")

	setup := func(a *App) *threadState {
		a.botsEnsureMaps()
		a.bots.rooms = []api.BotRoom{{
			ThreadID: thread,
			Title:    "Alma, Designer and Product Manager",
			Mode:     "group",
			Members: []api.BotRoomMember{
				{BotID: "alma", Slug: "alma", Name: "Alma", Color: "#d97757", Role: "member", Enabled: true},
				{BotID: "designer", Slug: "designer", Name: "Designer", Color: "#c084fc", Role: "member", Enabled: true},
				{BotID: "product-manager", Slug: "product-manager", Name: "Product Manager", Color: "#60a5fa", Role: "member", Enabled: true},
			},
		}}
		speaking := "designer"
		a.bots.rooms[0].Runtime.SpeakingBotID = &speaking
		a.generating[thread] = true
		a.bots.speaking[thread] = &api.BotAuthorMeta{BotID: "designer", Slug: "designer", Name: "Designer"}
		ux50Since[thread] = time.Now().Add(-10 * time.Second)
		t.Cleanup(func() {
			delete(ux50Since, thread)
			delete(a.generating, thread)
		})
		return &threadState{id: thread}
	}

	// A DM gets the same capsule: the composer line is its one status entry.
	dm := New()
	t.Cleanup(dm.Close)
	dm.botsEnsureMaps()
	const dmThread = "th_bot_dm"
	dm.generating[dmThread] = true
	dm.bots.speaking[dmThread] = &api.BotAuthorMeta{BotID: "designer", Slug: "designer", Name: "Designer"}
	ux50Since[dmThread] = time.Now().Add(-10 * time.Second)
	t.Cleanup(func() { delete(ux50Since, dmThread) })
	p := theme.Light()
	dmT := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).Background(p.Background).Children(func() {
			dm.botTypingBanner(c, p, &threadState{id: dmThread})
		})
	}, 640, 120)
	dmT.Frame()
	if !dmT.HasText(thinking) {
		t.Errorf("DM capsule missing %q: %q", thinking, dmT.Texts())
	}
	dmT.SetDark(false)

	// The room's member chips carry the pulse and nothing else: the banner
	// alone draws no clock.
	chipApp := New()
	t.Cleanup(chipApp.Close)
	chipTS := setup(chipApp)
	chipT := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).Background(p.Background).Children(func() {
			chipApp.botRoomBanner(c, p, chipTS)
		})
	}, 760, 200)
	chipT.Frame()
	for _, s := range chipT.Texts() {
		if clock.MatchString(s) {
			t.Errorf("the room chips drew a timer of their own: %q", chipT.Texts())
		}
	}

	for _, dark := range []bool{false, true} {
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		a := New()
		t.Cleanup(a.Close)
		ts := setup(a)
		tt := ui.NewTester(func(c *ui.Context) {
			col := ui.Column(c).Grow(1).Background(p.Background)
			col.Children(func() {
				a.botRoomBanner(c, p, ts)
				// The message list: the turn's last few posts.
				ui.Box(c).Grow(1).Padding(16, 12).Children(func() {
					ui.Column(c).Gap(6).Children(func() {
						for _, s := range []string{"别", "逗", "你"} {
							ui.Text(c, s).FontSize(15).TextColor(p.Foreground)
						}
					})
				})
				comp := ui.Column(c).Shrink(0).Padding(0, 9.1, 12, 12)
				comp.Children(func() {
					a.botTypingBanner(c, p, ts) // the turn's one clock
					ui.Box(c).Height(62).Radius(16).Background(p.Card).Border(1, p.Border)
				})
			})
		}, 760, 420)
		tt.SetScale(2)
		tt.SetDark(dark)
		for i := 0; i < 8; i++ {
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
		}
		tt.Frame()

		texts := tt.Texts()
		clocks := 0
		for _, s := range texts {
			if clock.MatchString(s) {
				clocks++
			}
			if s == "Designer is responding…" || s == "●" {
				t.Errorf("dark=%v: stray status %q", dark, s)
			}
			if strings.HasSuffix(s, "●") {
				t.Errorf("dark=%v: old speaking marker in %q", dark, s)
			}
		}
		if clocks != 1 {
			t.Errorf("dark=%v: %d timers on screen, want 1 (%q)", dark, clocks, texts)
		}
		if !tt.HasText(thinking) {
			t.Errorf("dark=%v: capsule missing %q: %q", dark, thinking, texts)
		}
		if !tt.HasText("Designer") || !tt.HasText("Alma") || !tt.HasText("Product Manager") {
			t.Errorf("dark=%v: member chips missing: %q", dark, texts)
		}
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			name := "room-status-light.png"
			if dark {
				name = "room-status-dark.png"
			}
			_ = os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644)
		}
	}
}
