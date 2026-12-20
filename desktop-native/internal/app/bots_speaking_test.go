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
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestBotRoomSpeakingOneEntry: a running bot-room turn draws its status
// once — the pulsing dot and the inline 11px timer on the speaking
// member's chip. The "is responding…" line above the composer stays out
// of rooms (it is the DM's line), so no second timer or status bar shows.
// ALMA_E2E_SHOTS keeps the light and dark pictures.
func TestBotRoomSpeakingOneEntry(t *testing.T) {
	const thread = "th_room_status"
	clock := regexp.MustCompile(`^\d+:\d\d$`)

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

	// A DM keeps the composer line (still no room chip to show it on).
	dm := New()
	t.Cleanup(dm.Close)
	dm.botsEnsureMaps()
	const dmThread = "th_bot_dm"
	dm.generating[dmThread] = true
	dm.bots.speaking[dmThread] = &api.BotAuthorMeta{BotID: "designer", Slug: "designer", Name: "Designer"}
	p := theme.Light()
	dmT := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).Background(p.Background)
		dm.botTypingBanner(c, p, &threadState{id: dmThread})
	}, 640, 120)
	dmT.Frame()
	if !dmT.HasText("Designer is responding…") {
		t.Errorf("DM line missing: %q", dmT.Texts())
	}
	dmT.SetDark(false)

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
					a.botTypingBanner(c, p, ts) // nothing in a room: the chip says it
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
