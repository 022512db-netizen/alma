//go:build e2e

package app

// Remote Desktop beside the sidebar's computer chip, against a remembered
// computer (a fake remote Alma through the relay) and this computer: it
// opens that computer's whole screen without opening the chip's menu; a
// remote one's dims while that computer is away, this computer's never.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestE2EHdsRemoteDesktop(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	// This computer's screen streams from a fake here, on every OS: there
	// is no real capture to mirror (TestHdtSelfScreenNoMirror covers that).
	prevShield := hdtShieldSupported
	hdtShieldSupported = true
	defer func() { hdtShieldSupported = prevShield }()
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	// Screens from hdvFakeHost. This computer: herdr from hdsFakeHerdr, its
	// screen at its own server's /ws/screen.
	screen, _ := hdvFakeHost(t, hdtLoadFixtures(t))
	screenURL, _ := url.Parse(screen.URL)
	localHerdrURL, _ := url.Parse(hdsFakeHerdr(t))
	toLocalHerdr, toLocalScreen := httputil.NewSingleHostReverseProxy(localHerdrURL), httputil.NewSingleHostReverseProxy(screenURL)
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/screen" {
			toLocalScreen.ServeHTTP(w, r)
			return
		}
		toLocalHerdr.ServeHTTP(w, r)
	}))
	t.Cleanup(localSrv.Close)
	local := localSrv.URL
	// The other computer: herdr from another hdsFakeHerdr, the same screens.
	herdrURL, _ := url.Parse(hdsFakeHerdr(t))
	// Its chat (the Alma side's remote chat) is the e2e server's.
	chatURL, _ := url.Parse(base)
	toHerdr, toScreen := httputil.NewSingleHostReverseProxy(herdrURL), httputil.NewSingleHostReverseProxy(screenURL)
	toChat := httputil.NewSingleHostReverseProxy(chatURL)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ws/screen":
			toScreen.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/herdr") || strings.HasPrefix(r.URL.Path, "/ws/herdr"):
			toHerdr.ServeHTTP(w, r)
		default:
			toChat.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	relay, stop := herdr.RemoteFakeHost(hoE2ECode, upstream.URL)
	stopped := false
	defer func() {
		if !stopped {
			stop()
		}
	}()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(local)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "local live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	a.navigate(herdr.PaneRoute(herdr.LocalHostID, "p2"))
	e.wait(t, "local chat", func() bool { return tt.HasText("Terminal") })

	// This computer (Host.Remote false): the button beside This Mac, lit,
	// and it opens this computer's own screen.
	if sel := a.hdsSelected(); sel.Host == nil || sel.Host.Remote || sel.Host.ID != herdr.LocalHostID {
		t.Fatalf("not on this computer: %+v", sel.Host)
	}
	here := hdsHostName(nil)
	e.wait(t, "local button", func() bool { _, ok := tt.Find(hdsRemoteDesktopTip()); return ok })
	chip, _ := tt.Find(here)
	btn, _ := tt.Find(hdsRemoteDesktopTip())
	if btn.X < chip.X+chip.W || btn.Y > chip.Y+chip.H || btn.Y+btn.H < chip.Y {
		t.Fatalf("this computer: Remote Desktop %v isn't beside the chip %v", btn, chip)
	}
	if _, ok := tt.Find(hdsRemoteDesktopAwayTip(here)); ok {
		t.Fatal("this computer's Remote Desktop says it isn't connected")
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		tt.Move(900, 780)
		e.idle(800 * time.Millisecond)
		tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
		e.idle(1500 * time.Millisecond)
		shot(t, tt, "remotedesk-local-"+scheme)
	}
	if err := tt.Click(hdsRemoteDesktopTip()); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "this computer's screen", func() bool {
		st := a.hdt().remotes[herdr.LocalHostID]
		return a.cvRoute() == herdr.ScreenRoute(herdr.LocalHostID) && st != nil && st.live != nil && st.live.State().StillSeq > 0
	})
	if a.hds.hostMenu {
		t.Fatal("this computer's Remote Desktop opened the computer menu")
	}
	e.idle(1200 * time.Millisecond)
	tt.Move(1270, 810)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "remotedesk-local-screen-dark")
	// ⌘⇧D from this computer's chat.
	a.navigate(herdr.PaneRoute(herdr.LocalHostID, "p2"))
	e.wait(t, "back in this computer's chat", func() bool { return a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p2") })
	e.idle(500 * time.Millisecond)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	e.wait(t, "this computer: shortcut", func() bool { return a.cvRoute() == herdr.ScreenRoute(herdr.LocalHostID) })
	// The Alma side on this computer's chat: beside This Mac there too.
	if err := tt.Click("Alma"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "Alma side, this computer", func() bool {
		_, ok := tt.Find(hdsRemoteDesktopTip())
		return a.rcFront() == a && ok && !strings.HasPrefix(a.cvRoute(), "/agents/")
	})
	chip, _ = tt.Find(here)
	btn, _ = tt.Find(hdsRemoteDesktopTip())
	if btn.X < chip.X+chip.W || btn.Y > chip.Y+chip.H || btn.Y+btn.H < chip.Y {
		t.Fatalf("Alma side, this computer: Remote Desktop %v isn't beside the chip %v", btn, chip)
	}
	tt.SetDark(false)
	tt.Move(900, 780)
	e.idle(800 * time.Millisecond)
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	e.idle(1500 * time.Millisecond)
	shot(t, tt, "remotedesk-local-alma-light")
	if err := tt.Click(hdsRemoteDesktopTip()); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "Alma side: this computer's screen", func() bool { return a.cvRoute() == herdr.ScreenRoute(herdr.LocalHostID) })
	a.navigate(herdr.PaneRoute(herdr.LocalHostID, "p2"))
	e.wait(t, "back on this computer", func() bool { return a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p2") })

	// Remember the other computer.
	a.hdmOpenAdd()
	a.hds.hdm.addLink, a.hds.hdm.addName = hoE2ELink(relay, hoE2ECode), "hq"
	e.idle(500 * time.Millisecond)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "added", func() bool { return !a.hds.hdm.adding && len(s.list()) == 1 })
	id := s.list()[0].ID
	e.wait(t, "remote live", func() bool {
		sel := a.hdsSelected()
		return sel.Host != nil && sel.Host.ID == id && sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	a.navigate(herdr.PaneRoute(id, "p2"))
	e.wait(t, "remote chat", func() bool {
		_, ok := tt.Find(hdsRemoteDesktopTip())
		return ok && tt.HasText("Terminal")
	})
	chip, _ = tt.Find("hq")
	btn, _ = tt.Find(hdsRemoteDesktopTip())
	if btn.X < chip.X+chip.W || btn.Y > chip.Y+chip.H || btn.Y+btn.H < chip.Y {
		t.Fatalf("Remote Desktop %v isn't beside the chip %v", btn, chip)
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		e.idle(800 * time.Millisecond)
		tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2) // its tooltip
		e.idle(1500 * time.Millisecond)
		shot(t, tt, "remotedesk-button-"+scheme)
	}

	// Click: the computer's whole screen, the chip's menu left shut.
	if err := tt.Click(hdsRemoteDesktopTip()); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "remote screen", func() bool {
		st := a.hdt().remotes[id]
		return a.cvRoute() == herdr.ScreenRoute(id) && st != nil && st.live != nil && st.live.State().StillSeq > 0
	})
	if a.hds.hostMenu {
		t.Fatal("Remote Desktop opened the computer menu")
	}
	e.idle(1200 * time.Millisecond)
	tt.Move(1270, 810)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "remotedesk-screen-dark")

	// Remote Desktop is a side of its own (Discord: Alex): the toggle's
	// third segment is lit, the sidebar lists the computers, not Herdr's
	// agents, and Disconnect ends the stream while the page stays.
	if hdsSideOf(a.cvRoute()) != hdsSideScreen {
		t.Fatalf("the screen isn't Remote Desktop's side: %s", a.cvRoute())
	}
	if !tt.HasText(hdsHostName(nil)) {
		t.Fatal("Remote Desktop's sidebar isn't the computers")
	}
	if err := tt.Click(i18n.T("herdr.remoteScreen.disconnect", "Disconnect")); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "disconnected", func() bool {
		return a.hdt().remotes[id] == nil && a.cvRoute() == herdr.ScreenRoute(id) && tt.HasText("Disconnected")
	})
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		tt.Move(1270, 810)
		e.idle(800 * time.Millisecond)
		shot(t, tt, "remotedesk-off-"+scheme)
	}
	e.idle(1500 * time.Millisecond)
	if a.hdt().remotes[id] != nil {
		t.Fatal("a disconnected screen streams again")
	}
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "connected again", func() bool {
		st := a.hdt().remotes[id]
		return st != nil && st.live != nil && st.live.State().StillSeq > 0
	})
	// Herdr, then back to Desktop: the screen where it was left.
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "Herdr side", func() bool { return hdsSideOf(a.cvRoute()) == hdsSideHerdr })
	if err := tt.Click("Desktop"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "Desktop side", func() bool { return a.cvRoute() == herdr.ScreenRoute(id) })
	// This computer from the list.
	if err := tt.Click(hdsHostName(nil)); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "this computer from the list", func() bool { return a.cvRoute() == herdr.ScreenRoute(herdr.LocalHostID) })
	tt.SetDark(false)
	e.idle(1200 * time.Millisecond)
	shot(t, tt, "remotedesk-side-light")
	if err := tt.Click("hq"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "hq from the list", func() bool { return a.cvRoute() == herdr.ScreenRoute(id) })

	// Back in the chat, the chip still opens its menu.
	a.navigate(herdr.PaneRoute(id, "p2"))
	e.wait(t, "back in the chat", func() bool { return a.cvRoute() == herdr.PaneRoute(id, "p2") })
	e.idle(500 * time.Millisecond)
	if err := tt.Click("hq"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "computer menu", func() bool { return a.hds.hostMenu && tt.HasText("Computers") })
	a.hds.hostMenu = false
	e.idle(400 * time.Millisecond)

	// ⌘⇧D goes there too.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	e.wait(t, "shortcut", func() bool { return a.cvRoute() == herdr.ScreenRoute(id) })
	a.navigate(herdr.PaneRoute(id, "p2"))
	e.wait(t, "back again", func() bool { return a.cvRoute() == herdr.PaneRoute(id, "p2") })

	// The Alma side on hq's chat: the same button beside its chip.
	a.rcSelect(id)
	if err := tt.Click("Alma"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "hq's chat", func() bool {
		f := a.rcFront()
		_, ok := tt.Find(hdsRemoteDesktopTip())
		return f != a && f.rc.host == id && ok && !strings.HasPrefix(a.cvRoute(), "/agents/")
	})
	chip, _ = tt.Find("hq")
	btn, _ = tt.Find(hdsRemoteDesktopTip())
	if btn.X < chip.X+chip.W || btn.Y > chip.Y+chip.H || btn.Y+btn.H < chip.Y {
		t.Fatalf("Alma side: Remote Desktop %v isn't beside the chip %v", btn, chip)
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		tt.Move(1270, 810)
		e.idle(800 * time.Millisecond)
		tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
		e.idle(1500 * time.Millisecond)
		shot(t, tt, "remotedesk-alma-"+scheme)
	}
	if err := tt.Click(hdsRemoteDesktopTip()); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "Alma side: remote screen", func() bool { return a.cvRoute() == herdr.ScreenRoute(id) })
	if a.rc.menu {
		t.Fatal("Remote Desktop opened the Alma side's computer menu")
	}
	e.idle(1200 * time.Millisecond)
	tt.Move(1270, 810)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "remotedesk-alma-screen-dark")
	a.navigate(herdr.PaneRoute(id, "p2"))
	e.wait(t, "back on Herdr", func() bool { return a.cvRoute() == herdr.PaneRoute(id, "p2") })

	// In Chinese: 远程桌面.
	i18n.SetLanguage("zh")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	e.wait(t, "zh", func() bool { _, ok := tt.Find(hdsRemoteDesktopTip()); return ok })
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		tt.Move(1270, 810)
		e.idle(800 * time.Millisecond)
		r, _ := tt.Find(hdsRemoteDesktopTip())
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		e.idle(1500 * time.Millisecond)
		shot(t, tt, "remotedesk-zh-"+scheme)
	}
	i18n.SetLanguage("en")

	// The computer goes away: the button dims and says so.
	stop()
	stopped = true
	away := hdsRemoteDesktopAwayTip("hq")
	e.wait(t, "away", func() bool { _, ok := tt.Find(away); return ok })
	tt.SetDark(false)
	e.idle(800 * time.Millisecond)
	if r, ok := tt.Find(away); ok {
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
	}
	e.idle(1500 * time.Millisecond)
	shot(t, tt, "remotedesk-away-light")
	if err := tt.Click(away); err != nil {
		t.Fatal(err)
	}
	e.idle(500 * time.Millisecond)
	if a.cvRoute() == herdr.ScreenRoute(id) {
		t.Fatal("an away computer's Remote Desktop opened its screen")
	}
}
