package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// noDisplayRemote lists computers without dialling any.
type noDisplayRemote []herdr.RemoteHost

func (r noDisplayRemote) Info() (string, bool, []herdr.RemoteHost, error) { return "t", true, r, nil }
func (r noDisplayRemote) Status(string) (herdr.TunnelStatus, error) {
	return herdr.TunnelStatus{}, nil
}
func (r noDisplayRemote) Connect(string) error   { return nil }
func (r noDisplayRemote) Reconnect(string) error { return nil }

// Kayphoon: Alma on a server has no screen to show, so Remote Desktop is
// left out for it: no tab when it is the only other computer, no row beside
// one that has a screen.
func TestHdsServerWithoutADesktop(t *testing.T) {
	hdsNoOtherComputer(t)
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	artPrefSet(hdsNoDisplayPref+"box", true) // it said so the last time
	show := func(hosts ...herdr.RemoteHost) (*App, *ui.Tester) {
		a := New()
		t.Cleanup(a.Close)
		a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", noDisplayRemote(hosts), hdsPrefs{})
		a.hds.reg.Refresh()
		a.hds.watched = map[string]bool{}
		if n := len(a.hds.reg.State().Hosts); n != len(hosts)+1 {
			t.Fatalf("%d computers, want %d", n, len(hosts)+1)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			pl := a.palette(c)
			ui.Column(c).Fill().Background(pl.Background).Children(func() {
				a.hdsToggle(c, pl, 8)
				a.hdsScreenNav(c, pl, hdsSel{Reg: a.hds.reg, Hosts: a.hds.reg.State()})
			})
		}, 280, 300)
		for range 4 {
			tt.Frame()
		}
		return a, tt
	}
	box, mini := herdr.RemoteHost{ID: "box", Label: "Cloud Box"}, herdr.RemoteHost{ID: "mini", Label: "Studio Mac"}

	a, tt := show(box)
	if _, ok := tt.Find("Desktop"); ok {
		t.Error("a Desktop tab for a server alone")
	}
	if _, ok := tt.Find("Cloud Box"); ok {
		t.Error("the server is listed among the screens")
	}
	if _, ok := tt.Find("Herdr"); !ok {
		t.Errorf("the server's agents are still there; texts %v", tt.Texts())
	}

	a, tt = show(box, mini)
	if _, ok := tt.Find("Desktop"); !ok {
		t.Errorf("no Desktop tab with a Mac beside the server; texts %v", tt.Texts())
	}
	if _, ok := tt.Find("Studio Mac"); !ok {
		t.Errorf("the Mac isn't listed; texts %v", tt.Texts())
	}
	if _, ok := tt.Find("Cloud Box"); ok {
		t.Error("the server is listed among the screens")
	}
	// The tab opens a computer with a screen, not the server chosen in
	// Herdr or the one shown before it said it has none.
	a.hds.lastScreen = herdr.ScreenRoute("box")
	if got := a.hdsScreenPath(); got == herdr.ScreenRoute("box") {
		t.Error("the tab went back to the server's screen")
	}
	a.hds.lastScreen = ""
	a.hds.reg.Select("box")
	if got := a.hdsScreenPath(); got != herdr.ScreenRoute("mini") {
		t.Errorf("the tab opens %q, want the Mac", got)
	}
}
