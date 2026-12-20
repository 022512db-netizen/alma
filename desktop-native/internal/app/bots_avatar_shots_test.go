package app

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestBotAvatarMoodShots draws the live avatars in every mood: a grid of
// shapes by mood, a few frames into each, and the sidebar's bot list with
// one bot per mood. With $ALMA_BOT_SHOTS set it writes them there as PNGs
// (design review); without it it only draws them.
func TestBotAvatarMoodShots(t *testing.T) {
	dir := os.Getenv("ALMA_BOT_SHOTS")
	write := func(name string, tt *ui.Tester) {
		if dir == "" {
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	moods := []botMood{botMoodIdle, botMoodThinking, botMoodNotify, botMoodError, botMoodSleep}
	colors := []string{"#7c8cf8", "#e8a33d", "#4bb39a", "#d8d4cc", "#2b2b30", "#c46ad8", "#5aa0e0", "#e0704b"}
	for _, dark := range []bool{false, true} {
		for _, at := range []float64{0.2, 1.1} {
			p := theme.Light()
			if dark {
				p = theme.Dark()
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Padding(20).Gap(14).Background(p.Background).Children(func() {
					for mi, m := range moods {
						ui.Row(c.Key(fmt.Sprint("m", mi))).Gap(14).AlignItems(ui.Center).Children(func() {
							for si, sh := range botAvatarShapes {
								av := "f:" + sh.id + ":" + botAvatarExprs[si%len(botAvatarExprs)].id
								botAvatarLive(c.Key(fmt.Sprint("a", mi, "-", si)), p, &av, colors[si%len(colors)], sh.id, 56, m, fmt.Sprint("grid", mi), false)
							}
						})
					}
				})
			}, 40+len(botAvatarShapes)*70, 40+len(moods)*70)
			tt.SetScale(2)
			tt.SetDark(dark)
			tt.Frame()
			for el := 0.0; el < at; el += 0.016 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			name := "bot-moods-light"
			if dark {
				name = "bot-moods-dark"
			}
			if at > 1 {
				name += "-late"
			}
			write(name, tt)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/threads") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	for _, dark := range []bool{false, true} {
		a, _ := liveApp()
		a.client = api.NewClient(srv.URL)
		now := time.Now().UTC().Format(time.RFC3339)
		a.threads = append(a.threads, api.Thread{ID: "main", Title: "Morning plans", UpdatedAt: now})
		a.sidebarShown = true
		a.sb.pers = sbPersonal{id: "main", asked: true}
		th := "light"
		if dark {
			th = "dark"
		}
		a.settingsTree = map[string]any{"general": map[string]any{"theme": th}, "ui": map[string]any{sbBotsUIKey: map[string]any{"bots": true}}}
		a.themeSetting = th
		a.bots.loaded = true
		dm := func(s string) *string { return &s }
		av := func(s string) *string { return &s }
		a.bots.bots = []api.BotProfile{
			{ID: "b0", Name: "Alma", Slug: "alma", IsDefault: true, Enabled: true, Avatar: av("f:orb:calm")},
			{ID: "b1", Name: "Writer", Slug: "writer", Enabled: true, Avatar: av("f:squircle:happy"), Color: "#e8a33d", DmThreadID: dm("dm1")},
			{ID: "b2", Name: "Translator", Slug: "translator", Enabled: true, Avatar: av("f:" + botAvatarShapes[2%len(botAvatarShapes)].id + ":calm"), Color: "#4bb39a", DmThreadID: dm("dm2")},
			{ID: "b3", Name: "Reviewer", Slug: "reviewer", Enabled: true, Avatar: av("f:" + botAvatarShapes[3%len(botAvatarShapes)].id + ":calm"), Color: "#7c8cf8", DmThreadID: dm("dm3")},
			{ID: "b4", Name: "Planner", Slug: "planner", Enabled: false, Avatar: av("f:" + botAvatarShapes[4%len(botAvatarShapes)].id + ":calm"), Color: "#c46ad8", DmThreadID: dm("dm4")},
		}
		for _, id := range []string{"dm1", "dm2", "dm3", "dm4"} {
			a.threads = append(a.threads, api.Thread{ID: id, Title: id, UpdatedAt: now})
		}
		a.generating["dm1"] = true
		a.unread["dm2"] = true
		a.unread["dm3"] = true
		if a.w8().failed == nil {
			a.w8().failed = map[string]bool{}
		}
		a.w8().failed["dm3"] = true
		a.bots.rooms = []api.BotRoom{{ThreadID: "r1", Title: "产品讨论"}}
		a.sbTouch()
		want := map[string]botMood{"b0": botMoodIdle, "b1": botMoodThinking, "b2": botMoodNotify, "b3": botMoodError, "b4": botMoodSleep}
		for i := range a.bots.bots {
			b := &a.bots.bots[i]
			if got := a.botMoodOf(b); got != want[b.ID] {
				t.Fatalf("%s: mood %d, want %d", b.Name, got, want[b.ID])
			}
		}
		tt := ui.NewTester(a.View, 1100, 700)
		tt.SetScale(2)
		tt.SetDark(dark)
		for i := 0; i < 50; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		write("bot-sidebar-"+th, tt)
	}
}
