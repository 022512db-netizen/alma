//go:build e2e

package app

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Item 4 of the port: Minesweeper, the window controls, the permission
// overlay and the appshot fly, each drawn headless (nil windows).

func gwmTestScores(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "times.json")
	old := gwmScoresFile
	gwmScoresFile = func() string { return p }
	t.Cleanup(func() { gwmScoresFile = old })
}

func gwmSeeded(level string) *gwmGame {
	g := &gwmGame{rng: rand.New(rand.NewPCG(7, 11))}
	g.reset(level)
	return g
}

func TestE2EGwMineLogic(t *testing.T) {
	gwmTestScores(t)
	now := time.Unix(1000, 0)
	g := gwmSeeded("beginner")
	g.reveal(40, now)
	if g.status != gwmPlaying || g.board[40].mine {
		t.Fatalf("first click: status %d mine %v", g.status, g.board[40].mine)
	}
	mines := 0
	for _, c := range g.board {
		if c.mine {
			mines++
		}
	}
	if mines != 10 {
		t.Fatalf("mines = %d, want 10", mines)
	}
	for _, n := range g.neighbors(40) {
		if g.board[n].mine {
			t.Fatalf("mine next to the first click at %d", n)
		}
	}
	// Win: open every safe square.
	var won bool
	var secs int
	for i, c := range g.board {
		if !c.mine && !g.board[i].revealed {
			won, secs = g.reveal(i, now.Add(12*time.Second))
		}
	}
	if !won || secs != 12 || g.status != gwmWon || g.flags() != 10 {
		t.Fatalf("win: won %v secs %d status %d flags %d", won, secs, g.status, g.flags())
	}
	// Scores round-trip through the file.
	s := &gwmMineState{opening: map[string]bool{}, fit: map[string][2]int{}}
	if !s.isRecord("beginner", 12) {
		t.Fatal("12s is not a record over 999")
	}
	s.recordTime("beginner", 12, "Ada")
	if got := gwmLoadTimes()["beginner"]; got != (gwmBestTime{12, "Ada"}) {
		t.Fatalf("persisted %v", got)
	}
	s.resetTimes()
	if got := gwmLoadTimes()["beginner"]; got != gwmNoTime {
		t.Fatalf("after reset %v", got)
	}
	// Lose: a fresh game, then a mine.
	g = gwmSeeded("beginner")
	g.reveal(0, now)
	for i, c := range g.board {
		if c.mine {
			g.toggleFlag((i + 1) % len(g.board))
			g.reveal(i, now)
			break
		}
	}
	if g.status != gwmLost {
		t.Fatalf("lose: status %d", g.status)
	}
	if gwmTrimName("  ") != "Anonymous" || gwmTrimName(" Bo ") != "Bo" {
		t.Fatal("gwmTrimName")
	}
}

func TestE2EGwMineHideFor(t *testing.T) {
	env := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	cases := []struct {
		goos string
		kv   map[string]string
		want bool
	}{
		{"windows", nil, false},
		{"linux", nil, false},
		{"linux", map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, true},
		{"linux", map[string]string{"XDG_CURRENT_DESKTOP": "sway"}, true},
		{"linux", map[string]string{"XDG_CURRENT_DESKTOP": "GNOME"}, false},
		{"linux", map[string]string{"XDG_CURRENT_DESKTOP": "sway", "ALMA_WINDOW_CONTROLS": "show"}, false},
		{"windows", map[string]string{"ALMA_WINDOW_CONTROLS": "hide"}, true},
		{"darwin", map[string]string{"ALMA_WINDOW_CONTROLS": "hide"}, false},
	}
	for _, k := range cases {
		if got := gwmHideFor(k.goos, env(k.kv)); got != k.want {
			t.Errorf("gwmHideFor(%s, %v) = %v", k.goos, k.kv, got)
		}
	}
}

func gwmTester(view func(c *ui.Context), w, h int) *ui.Tester {
	tt := ui.NewTester(view, w, h)
	tt.SetScale(2)
	tt.Frame()
	return tt
}

func TestE2EGwMineBoard(t *testing.T) {
	gwmTestScores(t)
	s := gwmMS
	s.game, s.times, s.menuOpen = gwmSeeded("beginner"), nil, false
	tt := gwmTester(func(c *ui.Context) { gwmMineView(c, nil) }, 166, 261)
	shot(t, tt, "gwm-mine-fresh")
	// The mnemonic letter is its own (underlined) span: "G" + "ame".
	if !tt.HasText("ame") || !tt.HasText("elp") {
		t.Fatalf("menu bar: %v", tt.Texts())
	}
	if err := tt.Click("ame"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.menuOpen || !tt.HasText("Best Times...") {
		t.Fatalf("menu did not open: %v", tt.Texts())
	}
	shot(t, tt, "gwm-mine-menu")
	if err := tt.Click("Intermediate"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.game.level != "intermediate" || s.menuOpen {
		t.Fatalf("level %s menu %v", s.game.level, s.menuOpen)
	}
	s.game = gwmSeeded("beginner")
	now := tt.Now()
	s.game.reveal(40, now)
	tt.Frame()
	shot(t, tt, "gwm-mine-playing")
	for i, c := range s.game.board {
		if c.mine {
			s.game.reveal(i, now)
			break
		}
	}
	tt.Frame()
	shot(t, tt, "gwm-mine-lost")
	s.game = gwmSeeded("beginner")
	s.game.reveal(40, now)
	for i, c := range s.game.board {
		if !c.mine && !s.game.board[i].revealed {
			s.game.reveal(i, now.Add(37*time.Second))
		}
	}
	tt.Frame()
	shot(t, tt, "gwm-mine-won")
	if s.game.status != gwmWon {
		t.Fatal("not won")
	}
}

func TestE2EGwMineDialogs(t *testing.T) {
	gwmTestScores(t)
	s := gwmMS
	s.times = gwmEmptyTimes()
	s.times["beginner"] = gwmBestTime{12, "Ada"}
	tt := gwmTester(func(c *ui.Context) { gwmMineScoresView(c, nil) }, 230, 120)
	shot(t, tt, "gwm-mine-scores")
	if !tt.HasText("Ada") || !tt.HasText("Reset Scores") {
		t.Fatalf("scores: %v", tt.Texts())
	}
	s.recLevel, s.recSeconds, s.recName = "intermediate", 88, ""
	tt = gwmTester(func(c *ui.Context) { gwmMineRecordView(c, nil) }, 220, 130)
	shot(t, tt, "gwm-mine-record")
	if !tt.HasText("Congratulations") {
		t.Fatalf("record: %v", tt.Texts())
	}
	if err := tt.Click("OK"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := s.times["intermediate"]; got != (gwmBestTime{88, "Anonymous"}) {
		t.Fatalf("record saved %v", got)
	}
	s.helpTopic = 0
	tt = gwmTester(func(c *ui.Context) { gwmMineHelpView(c, nil) }, 310, 290)
	shot(t, tt, "gwm-mine-help")
	texts := tt.Texts()
	if len(texts) < 4 {
		t.Fatalf("help: %v", texts)
	}
	if err := tt.Click(gwmTopics[2].title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.helpTopic != 2 {
		t.Fatalf("help topic %d", s.helpTopic)
	}
	shot(t, tt, "gwm-mine-help-topic")
}

func TestE2EGwMineControls(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p, sfx := theme.Light(), "light"
		if dark {
			p, sfx = theme.Dark(), "dark"
		}
		gwmNilFlags.maximized = false
		tt := gwmTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(p.Background).Padding(5).Children(func() { gwmWindowControls(c, p, nil) })
		}, 92, 36)
		shot(t, tt, "gwm-controls-"+sfx)
		tt.Move(5+26*2+13, 18)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		shot(t, tt, "gwm-controls-close-hover-"+sfx)
		gwmNilFlags.maximized = true
		tt.Move(1, 1)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		shot(t, tt, "gwm-controls-max-"+sfx)
	}
	gwmNilFlags.maximized = false
	for _, name := range []string{"win98", "winxp"} {
		tt := gwmTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ui.Hex("#008080")).Padding(6).Children(func() { gwmWin98Controls(c, name, nil) })
		}, 70, 28)
		shot(t, tt, "gwm-retro-controls-"+name)
	}
	// lz_winxp.go: the XP tiles hovered, and washed out while blurred.
	xp := gwmTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#008080")).Padding(6).Children(func() { gwmWin98Controls(c, "winxp", nil) })
	}, 70, 28)
	xp.Move(6+2+18+2+9, 14)
	xp.Advance(300 * time.Millisecond)
	xp.Frame()
	shot(t, xp, "gwm-retro-controls-winxp-hover")
	xp.Move(1, 1)
	gwmNilFlags.blurred = true
	xp.Advance(300 * time.Millisecond)
	xp.Frame()
	shot(t, xp, "gwm-retro-controls-winxp-blurred")
	gwmNilFlags.blurred = false
}

func TestE2EGwMinePermission(t *testing.T) {
	defer func() { gwmPermDarkOverride = nil; gwmPerm.key, gwmPerm.granted = "", false }()
	for _, key := range []string{"accessibility", "screen_recording"} {
		for _, dark := range []bool{false, true} {
			for _, granted := range []bool{false, true} {
				d := dark
				gwmPermDarkOverride = &d
				gwmPerm.key, gwmPerm.granted = key, granted
				gwmPerm.opened = time.Now() // m2: just opened, as the reference (settle 1.5s)
				tt := gwmTester(func(c *ui.Context) {
					// m2: the reference's page shows through the translucent
					// card (#121212 dark, white light), as the desktop does.
					bg := ui.RGB(255, 255, 255)
					if d {
						bg = ui.RGB(18, 18, 18)
					}
					ui.Box(c).Fill().Background(bg).Children(func() { gwmPermView(c, nil) })
				}, gwmPermW, gwmPermH)
				name := "gwm-perm-" + key
				if dark {
					name += "-dark"
				}
				if granted {
					name += "-granted"
				}
				shot(t, tt, name)
				if len(tt.Texts()) == 0 {
					t.Fatalf("%s: no text", name)
				}
				if key == "screen_recording" && !granted { // m2: the relaunch hint, 8s on
					tt.Advance(8500 * time.Millisecond)
					tt.Frame()
					shot(t, tt, name+"-relaunch")
				}
			}
		}
	}
	// The overlay sits centred under System Settings, clamped to the work area.
	r := gwmPermTarget(mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 600})
	if r.Width != gwmPermW || r.Height != gwmPermH {
		t.Fatalf("target %v", r)
	}
}

func TestE2EGwMineAppshot(t *testing.T) {
	src := mygo.Rectangle{X: 40, Y: 40, Width: 400, Height: 260}
	dst := mygo.Rectangle{X: 600, Y: 420, Width: 132, Height: 132}
	if f := gwmFlyAt(0, src, dst, 14); f.opacity != 0 || f.sx != 1 {
		t.Fatalf("p=0 %+v", f)
	}
	if f := gwmFlyAt(1, src, dst, 14); f.opacity != 0 || f.dx == 0 {
		t.Fatalf("p=1 %+v", f)
	}
	if f := gwmFlyAt(0.36, src, dst, 14); f.dy > -79 || f.sx > 0.37 {
		t.Fatalf("hover %+v", f)
	}
	png, err := os.ReadFile("menus_assets/alma.png")
	if err != nil {
		t.Skip("no sample image:", err)
	}
	bm, err := ui.DecodeBitmap(png)
	if err != nil {
		t.Fatal(err)
	}
	f := &gwmFly{img: bm, icon: theme.AlmaIcon(), src: src, dst: dst, radius: 14}
	for _, p := range []float64{0.06, 0.36, 0.7, 0.93} {
		fr := gwmFlyAt(p, src, dst, 14)
		tt := gwmTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ui.Hex("#6b7a90")).Children(func() { gwmFlyShot(c, f, fr) })
		}, 800, 600)
		shot(t, tt, "gwm-fly-"+itoaGwm(int(p*100)))
	}
}
