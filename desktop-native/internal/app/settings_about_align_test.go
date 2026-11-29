package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// aboutAlign is where Settings → About puts its edges, in DIPs.
type aboutAlign struct {
	// Right edges: the About card's Check for updates button, the
	// schedule select, the restart switch, Advanced's switch, and the
	// full-width Send Feedback / Join Discord buttons.
	CheckRight, SelectRight, RestartRight, DownloadRight, FeedbackRight, DiscordRight float32
	// Left edges: the About card's labels and buttons, the rows' titles
	// and Advanced's chevron (its toggle's left plus sgRule+sgCardPadX).
	SupportLeft, VersionLeft, StatusLeft, LastLeft, CheckLeft, ScheduleLeft, RestartLeft, AdvancedLeft, FeedbackLeft, DiscordLeft float32
	// The page column (Advanced's toggle starts at it).
	ColumnLeft float32
}

func edgeOf(t *testing.T, tt *ui.Tester, s string, right bool) float32 {
	t.Helper()
	rs := tt.FindAll(s)
	if len(rs) == 0 {
		t.Fatalf("no element shows or is labeled %q", s)
	}
	v := float32(math.Inf(-1))
	if !right {
		v = float32(math.Inf(1))
	}
	for _, r := range rs {
		if right {
			v = max(v, r.X+r.W)
		} else {
			v = min(v, r.X)
		}
	}
	return v
}

// drawAbout draws Settings → About with the updater on, Every 30
// minutes, the automatic restart on and Advanced open.
func drawAbout(t *testing.T, mode string) (*ui.Tester, aboutAlign) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	t.Cleanup(srv.Close)
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
	a.themeSetting = mode
	a.showSettings("about", "")
	a.sw.set("general.autoRestartUpdates", true)
	tt := ui.NewTester(a.SettingsView, 980, 1500)
	tt.SetScale(2)
	tt.SetDark(mode == "dark")
	for i := 0; i < 80; i++ {
		time.Sleep(2 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	m := aboutAlign{
		CheckRight:    edgeOf(t, tt, "Check for updates", true),
		SelectRight:   edgeOf(t, tt, "Every 30 minutes", true),
		RestartRight:  edgeOf(t, tt, "Restart automatically after updating", true),
		DownloadRight: edgeOf(t, tt, "Download updates automatically", true),
		FeedbackRight: edgeOf(t, tt, "Send Feedback", true),
		DiscordRight:  edgeOf(t, tt, "Join Discord", true),
		SupportLeft:   edgeOf(t, tt, "Start a support session", false),
		VersionLeft:   edgeOf(t, tt, "Current version", false),
		StatusLeft:    edgeOf(t, tt, "Update status", false),
		LastLeft:      edgeOf(t, tt, "Last checked", false),
		CheckLeft:     edgeOf(t, tt, "Check for updates", false),
		ScheduleLeft:  edgeOf(t, tt, "Check for updates", false),
		RestartLeft:   edgeOf(t, tt, "Restart automatically after updating", false),
		FeedbackLeft:  edgeOf(t, tt, "Send Feedback", false),
		DiscordLeft:   edgeOf(t, tt, "Join Discord", false),
		ColumnLeft:    edgeOf(t, tt, "Advanced", false),
	}
	m.AdvancedLeft = m.ColumnLeft + sgRule + sgCardPadX // the toggle's padding
	// "Check for updates" is both the About card's button and the
	// schedule row's title: the button is the one right of the column's
	// middle.
	for _, r := range tt.FindAll("Check for updates") {
		if r.H >= swControlH-0.5 && r.X+r.W/2 > m.ColumnLeft+300 {
			m.CheckLeft = r.X
		}
	}
	return tt, m
}

// Settings → About lines up on one grid (user report 2026-11-30: the
// Check for updates button stood ~16pt left of the schedule select and
// the restart switch below it): every control on the right ends on one
// line, every label and button on the left starts on one, sgCardPadX in
// from the cards, light and dark. With $ALMA_SETTINGS_SHOTS set it saves
// about-align-<mode>.png and the edges as about-align-<mode>.json.
func TestAboutSettingsShareOneGrid(t *testing.T) {
	prevLang := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prevLang)
	prevEnabled, prevUpd, prevAdv := aboutUpdatesEnabled, aboutUpd, sAdvOpen["about"]
	aboutUpdatesEnabled = func() bool { return true }
	defer func() { aboutUpdatesEnabled, aboutUpd, sAdvOpen["about"] = prevEnabled, prevUpd, prevAdv }()
	sAdvOpen["about"] = true
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	for _, mode := range []string{"light", "dark"} {
		tt, m := drawAbout(t, mode)
		js, _ := json.Marshal(m)
		t.Logf("%s: %s", mode, js)
		same := func(what string, vs ...float32) {
			for _, v := range vs[1:] {
				if d := v - vs[0]; d > 0.5 || d < -0.5 {
					t.Errorf("%s %s: %v, not one edge", mode, what, vs)
					return
				}
			}
		}
		same("right edges (Check for updates, select, restart switch, download switch, Send Feedback, Join Discord)",
			m.CheckRight, m.SelectRight, m.RestartRight, m.DownloadRight, m.FeedbackRight, m.DiscordRight)
		same("left edges (support button, version, status, last checked, schedule row, restart row, Advanced chevron, Send Feedback, Join Discord)",
			m.SupportLeft, m.VersionLeft, m.StatusLeft, m.LastLeft, m.ScheduleLeft, m.RestartLeft, m.AdvancedLeft, m.FeedbackLeft, m.DiscordLeft)
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "about-align-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "about-align-"+mode+".json"), js, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
