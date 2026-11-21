//go:build e2e

package app

// A simulator shuts down from Alma, as on the phone: Shut Down in the
// device buttons menu closes the dock, and a running device in the picker
// has a power button that shuts it down (the docked one closes with it).

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdtShutdown(t *testing.T) {
	f := hdtLoadFixtures(t)
	inner := hdtFakeHost(t, f)
	u, _ := url.Parse(inner.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	var mu sync.Mutex
	var stopped []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/simulators/") && strings.HasSuffix(r.URL.Path, "/shutdown") {
			mu.Lock()
			stopped = append(stopped, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/simulators/"), "/shutdown"))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	got := func() ([]string, int) { mu.Lock(); defer mu.Unlock(); return append([]string(nil), stopped...), 0 }

	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", ID: "p1", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: srv.URL}}
	a, p, tt := hdtE2E(t, 340, 781, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Box(c).Grow(1)
		a.hdtSimulatorDock(c, pal, pane)
	})
	a.hdt().dock = &hdtDockPref{Host: "mini", UDID: "SIM1", Name: "iPhone 17 Pro"}
	p.until(t, "the simulator still", 10*time.Second, tt, func() bool {
		st := a.hdt().sims[hdtSimKey("mini", "SIM1", false)]
		return st != nil && st.img != nil
	})

	// The picker: the running iPhone has a power button, the others not.
	if err := tt.Click("iPhone 17 Pro"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the picker", 10*time.Second, tt, func() bool { return tt.HasText("iPad Air 11-inch (M3)") })
	hdtSettle(p, tt, 400*time.Millisecond)
	if n := len(tt.FindAll("Shut Down")); n != 1 {
		t.Fatalf("power buttons in the picker: %d, want 1", n)
	}
	shot(t, tt, "hdt-shutdown-picker")
	if err := tt.Click("Shut Down"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the shutdown from the picker", 10*time.Second, tt, func() bool {
		s, _ := got()
		return len(s) == 1 && s[0] == "SIM1"
	})
	p.until(t, "the dock closed", 5*time.Second, tt, func() bool { return a.hdt().dock == nil })

	// The device buttons menu.
	a.hdt().dock = &hdtDockPref{Host: "mini", UDID: "SIM1", Name: "iPhone 17 Pro"}
	tt.Move(2, 2) // the power button's tooltip goes
	hdtSettle(p, tt, 600*time.Millisecond)
	if err := tt.Click("Device buttons"); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 400*time.Millisecond)
	shot(t, tt, "hdt-shutdown-menu")
	// The menu's rows answer a click (they once lost it to a late Key).
	if r, ok := tt.Find("Lock"); ok {
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		hdtSettle(p, tt, 300*time.Millisecond)
	}
	shot(t, tt, "hdt-shutdown-lockhover")
	if err := tt.Click("Lock"); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 300*time.Millisecond)
	if a.hdt().sims[hdtSimKey("mini", "SIM1", false)].hwOpen {
		t.Fatal("Lock left the menu open")
	}
	if err := tt.Click("Device buttons"); err != nil {
		t.Fatal(err)
	}
	hdtSettle(p, tt, 400*time.Millisecond)
	if err := tt.Click("Shut Down"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the shutdown from the menu", 10*time.Second, tt, func() bool {
		s, _ := got()
		return len(s) >= 2 && s[len(s)-1] == "SIM1"
	})
	if s, _ := got(); len(s) != 2 {
		t.Errorf("shutdowns %q, want two", s)
	}
	p.until(t, "the dock closed again", 5*time.Second, tt, func() bool { return a.hdt().dock == nil })
}
