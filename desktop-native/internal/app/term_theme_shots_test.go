package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const termThemeDemo = "\x1b[1;32m~/alma\x1b[0m \x1b[34mmain\x1b[0m $ ls --color\r\n" +
	"\x1b[1;34mdesktop-native\x1b[0m  \x1b[1;34melectron\x1b[0m  \x1b[1;32mbuild.sh\x1b[0m  README.md  \x1b[1;36mlink\x1b[0m  \x1b[1;31marchive.zip\x1b[0m\r\n" +
	"\x1b[31mred\x1b[0m \x1b[32mgreen\x1b[0m \x1b[33myellow\x1b[0m \x1b[34mblue\x1b[0m \x1b[35mmagenta\x1b[0m \x1b[36mcyan\x1b[0m \x1b[90mgray\x1b[0m \x1b[37mwhite\x1b[0m\r\n" +
	"\x1b[91mred\x1b[0m \x1b[92mgreen\x1b[0m \x1b[93myellow\x1b[0m \x1b[94mblue\x1b[0m \x1b[95mmagenta\x1b[0m \x1b[96mcyan\x1b[0m \x1b[97mbright\x1b[0m \x1b[30mblack\x1b[0m\r\n" +
	"\x1b[41m err \x1b[0m \x1b[42m ok \x1b[0m \x1b[43m warn \x1b[0m \x1b[44m info \x1b[0m \x1b[7m inverse \x1b[0m \x1b[2mdim\x1b[0m\r\n" +
	"\x1b[1;32m~/alma\x1b[0m \x1b[34mmain\x1b[0m $ "

// The dock's terminal takes the app's theme: light, dark and a base46
// scheme (background, text, ANSI, selection), and a scheme switch reaches
// rows already drawn.
func TestTermThemeShots(t *testing.T) {
	cases := []struct {
		name, scheme string
		dark         bool
	}{{"light", "", false}, {"dark", "", true}, {"nord", "nord", true}, {"gruvbox-light", "gruvbox_light", false}}
	for _, k := range cases {
		a, _ := liveApp()
		a.sidebarShown = true
		d := a.tcStore()
		if k.scheme != "" {
			n := k.scheme
			d.preview = &n
		}
		s := a.artS()
		s.lastCurrent = "t1"
		s.wsID, s.threadID = "ws1", "t1"
		s.open, s.contentVisible = true, true
		s.tab = artTabTerminal
		s.term.threadID = "t1"
		ss := &artTermSession{id: "s1", name: "Terminal 1", vt: newVT(100, 24), status: artTermConnected}
		ss.vt.Write([]byte(termThemeDemo))
		ss.sel = artTermSel{on: true, a: [2]int{0, 0}, b: [2]int{0, 17}}
		s.term.sessions = []*artTermSession{ss}
		s.term.active = "s1"
		tt := ui.NewTester(a.View, 1280, 760)
		tt.SetDark(k.dark)
		for range 6 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		p, _ := a.tcPalette(k.dark)
		if p == nil {
			p = map[bool]*theme.Palette{false: paletteLight, true: paletteDark}[k.dark]
		}
		th := a.e1TermTheme(p)
		if th.bg != p.Background || th.fg != p.Foreground {
			t.Errorf("%s: terminal bg/fg %v/%v, want the palette's %v/%v", k.name, th.bg, th.fg, p.Background, p.Foreground)
		}
		for i, c := range th.ansi {
			if i == 0 || i == 8 {
				continue // black and bright black may sit on the background
			}
			if r := termRatio(th.readable(c, th.bg), th.bg); r < artTermMinContrast-0.05 {
				t.Errorf("%s: ANSI %d reads at %.2f:1", k.name, i, r)
			}
		}
		if r := termRatio(th.readable(th.fg, th.ansi[1]), th.ansi[1]); r < 3 {
			t.Errorf("%s: text on the red background reads at %.2f:1", k.name, r)
		}
		if dir := os.Getenv("ALMA_TERM_SHOTS"); dir != "" {
			if f, err := os.Create(dir + "/term-" + k.name + ".png"); err == nil {
				_ = png.Encode(f, tt.Image())
				f.Close()
			}
		}
		// A scheme switch in the same mode reaches rows already drawn.
		if k.scheme == "nord" {
			before := ss.cacheKey
			n := "rosepine"
			d.preview = &n
			tt.Frame()
			if ss.cacheKey == before {
				t.Errorf("nord → rosepine kept the shaped rows (%q)", before)
			}
			if th2 := a.e1TermTheme(p); th2 == th {
				t.Errorf("nord → rosepine kept the terminal theme")
			}
		}
	}
}
