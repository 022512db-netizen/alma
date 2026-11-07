//go:build e2e

package app

// Add computer… and Manage computers… against a fake remote Alma: the
// pairing link names a loopback relay whose host forwards everything to a
// faked herdr, so the added computer's agents arrive through the E2E
// tunnel and the loopback proxy, as origin's herdr-remote does.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdmComputers(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	local := hdsFakeHerdr(t)
	remoteHerdr := hdsFakeHerdr(t)
	relay, stop := herdr.RemoteFakeHost(hoE2ECode, remoteHerdr)
	defer stop()
	link := hoE2ELink(relay, hoE2ECode)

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
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click("Herdr")
	e.wait(t, "local live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	e.idle(600 * time.Millisecond)

	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		name := func(n string) string {
			if dark {
				return "dark-" + n
			}
			return "light-" + n
		}
		// The host menu: Add is enabled (the keychain stand-in works).
		click("This Mac")
		e.idle(500 * time.Millisecond)
		if !dark {
			shot(t, tt, name("1-menu"))
		}
		click("Add computer…")
		e.idle(600 * time.Millisecond)
		if !a.hds.hdm.adding {
			t.Fatal("Add computer did not open")
		}
		shot(t, tt, name("2-add-empty"))
		if dark {
			tt.Key(0, ui.KeyEscape)
			e.idle(500 * time.Millisecond)
			break
		}
		// A link that is not a pairing link fails the check in place.
		tt.Type("alma://connect?nope")
		e.idle(100 * time.Millisecond)
		click("Add")
		e.wait(t, "bad link error", func() bool { return a.hds.hdm.addErr != "" && !a.hds.hdm.addBusy })
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("3-add-error"))
		if !a.hds.hdm.adding {
			t.Fatal("the dialog closed on a bad link")
		}
		a.hds.hdm.addLink, a.hds.hdm.addName = link, "Studio"
		e.idle(100 * time.Millisecond)
		click("Add")
		e.wait(t, "added", func() bool { return !a.hds.hdm.adding })
		hosts := s.list()
		if len(hosts) != 1 || hosts[0].Label != "Studio" {
			t.Fatalf("saved hosts %+v", hosts)
		}
		id := hosts[0].ID
		e.wait(t, "remote live", func() bool {
			sel := a.hdsSelected()
			return sel.Host != nil && sel.Host.ID == id && sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
		})
		e.idle(1500 * time.Millisecond)
		tt.Move(900, 780)
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("4-remote-agents"))
		if st, _ := hdmRemote().Status(id); st.State != herdr.TunnelReady {
			t.Errorf("tunnel %+v", st)
		}

		// Manage: rename in place, then forget.
		click("Studio")
		e.idle(500 * time.Millisecond)
		click("Manage computers…")
		e.idle(600 * time.Millisecond)
		if !a.hds.hdm.managing {
			t.Fatal("Manage did not open")
		}
		shot(t, tt, name("5-manage"))
		if err := hoStoreFn().hdmRename(id, "Office"); err != nil {
			t.Fatal(err)
		}
		a.hds.reg.Refresh()
		e.wait(t, "renamed", func() bool { return tt.HasText("Office") })
		e.idle(300 * time.Millisecond)
		a.hds.hdm.forgetting, a.hds.hdm.forgetHost = true, *a.hdsSelected().Host
		e.idle(600 * time.Millisecond)
		shot(t, tt, name("6-forget"))
		// The alert's button, not the row's icon button with the same tooltip.
		fs := tt.FindAll("Forget")
		if len(fs) == 0 {
			t.Fatal("no Forget button")
		}
		f := fs[len(fs)-1]
		tt.ClickAt(f.X+f.W/2, f.Y+f.H/2)
		e.wait(t, "forgotten", func() bool { return len(s.list()) == 0 })
		e.idle(1500 * time.Millisecond)
		if tt.HasText("Office") {
			shot(t, tt, name("7x-stale"))
			st := a.hds.reg.State()
			t.Fatalf("still shows Office: hosts %+v selected %q", st.Hosts, st.Selected)
		}
		e.idle(600 * time.Millisecond)
		shot(t, tt, name("7-empty"))
		if st, _ := hdmRemote().Status(id); st.State == herdr.TunnelReady {
			t.Errorf("forgotten host's tunnel still open: %+v", st)
		}
		a.hds.hdm.managing = false
		e.idle(500 * time.Millisecond)
	}
}
