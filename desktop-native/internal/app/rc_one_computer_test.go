package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

type rcFakeRemote struct{ hosts []herdr.RemoteHost }

func (f rcFakeRemote) Info() (string, bool, []herdr.RemoteHost, error) {
	return "t", true, f.hosts, nil
}
func (rcFakeRemote) Status(string) (herdr.TunnelStatus, error) {
	return herdr.TunnelStatus{}, errors.New("no tunnel")
}
func (rcFakeRemote) Connect(string) error   { return nil }
func (rcFakeRemote) Reconnect(string) error { return nil }

// X (@Orz_C): the window has one computer. Picked on either side it is the
// other side's too, and a pick on Herdr stays on Herdr; the two picks
// remembered apart from before are made one at launch.
func TestRcOneComputerForBothSides(t *testing.T) {
	dir, _ := os.MkdirTemp("", "rcone")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(dir, "prefs.json"))

	r := New()
	r.post = func(func()) {}
	r.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", rcFakeRemote{[]herdr.RemoteHost{{ID: "pc", Label: "mac-mini"}}}, hdsPrefs{})
	r.hds.reg.Refresh()
	r.rc.loaded = true
	k := New()
	k.rc.parent, k.rc.host = r, "pc"
	k.connected, k.threadsReady = true, true
	r.rc.kids = map[string]*App{"pc": k}
	reg := r.hds.reg

	// Alma picks the mac-mini: Herdr shows it too.
	r.rcSelect("pc")
	if r.rc.sel != "pc" || reg.State().Selected != "pc" {
		t.Fatalf("alma pick: rc=%q herdr=%q", r.rc.sel, reg.State().Selected)
	}
	// Back to this computer.
	r.rcSelect("")
	if reg.State().Selected != herdr.LocalHostID {
		t.Fatalf("alma pick of this computer: herdr=%q", reg.State().Selected)
	}

	// Herdr picks the mac-mini while on Herdr: Alma follows, the window stays.
	r.navigate("/agents")
	reg.Select("pc")
	r.rcFollow("pc")
	if r.rc.sel != "pc" || r.rcFront() != r {
		t.Fatalf("herdr pick: rc=%q", r.rc.sel)
	}
	if !r.hdsOn() {
		t.Fatalf("a Herdr pick turned the window to Alma: route %q", r.cvRoute())
	}
	// A computer not remembered is not followed.
	r.rcFollow("gone")
	if r.rc.sel != "pc" {
		t.Fatalf("followed an unknown computer: %q", r.rc.sel)
	}

	// Remembered apart: on the Alma side, Herdr turns to Alma's computer.
	r.navigate("")
	r.rc.sel = ""
	reg.Select("pc")
	r.rc.aligned = false
	r.rcSync()
	if !r.rc.aligned || reg.State().Selected != herdr.LocalHostID {
		t.Fatalf("not aligned on the Alma side: herdr=%q", reg.State().Selected)
	}
	// On the Herdr side, Alma turns to Herdr's.
	r.navigate("/agents")
	reg.Select("pc")
	r.rc.aligned = false
	r.rcSync()
	if r.rc.sel != "pc" || !r.hdsOn() {
		t.Fatalf("not aligned on the Herdr side: rc=%q route=%q", r.rc.sel, r.cvRoute())
	}
}
