package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// jym: the Mac driving Alma on Windows could update it only at Windows.
// The remote Settings' About reads that computer's updater and drives
// its check, download and restart.
func TestRcAboutDrivesTheHostsUpdater(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/update/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "0.4.2800", "autoUpdateSupported": true,
				"autoUpdateStatus": map[string]any{"status": "downloading", "version": "0.4.2892", "transferred": 50, "total": 200, "bytesPerSecond": 10}})
		case "/api/update/check":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "update-available", "version": "0.4.2892"})
		case "/api/update/install":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "installing"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	cl := api.NewClient(srv.URL)
	ctx := context.Background()

	u, err := cl.HostUpdate(ctx)
	if err != nil || u.Version != "0.4.2800" || !u.Supported || u.Status.Status != "downloading" ||
		u.Status.Total != 200 || u.Status.Transferred != 50 || u.Status.BPS != 10 {
		t.Fatalf("status = %+v, %v", u, err)
	}
	if s := rcAboutStatus(&rcAboutPage{upd: u}); !strings.Contains(s, "0.4.2892") {
		t.Fatalf("status line %q leaves out the version found", s)
	}
	if st, _, err := cl.CheckHostUpdate(ctx); err != nil || st != "update-available" {
		t.Fatalf("check = %q %v", st, err)
	}
	if st, err := cl.InstallHostUpdate(ctx); err != nil || st != "installing" {
		t.Fatalf("install = %q %v", st, err)
	}

	u.Supported = false
	if s := rcAboutStatus(&rcAboutPage{upd: u}); strings.Contains(s, "0.4.2892") {
		t.Fatalf("an updater that can't update shows %q", s)
	}
	if s := rcAboutStatus(&rcAboutPage{loadErr: "boom"}); s != "boom" {
		t.Fatalf("a failed read shows %q", s)
	}
	want := []string{"GET /api/update/status", "POST /api/update/check", "POST /api/update/install"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v", calls)
	}

	// The About asked for by name is still this computer's.
	k := New()
	k.rc.parent = New()
	k.client = cl
	if _, ok := k.rcSettingsTab("about"); ok || !k.swTabShown("about") {
		t.Fatal("the remote Settings list the host's About; the menu's About stays here")
	}
}

// The page itself: the host's version, and Restart Now once its update
// is downloaded, not this computer's updater.
func TestRcAboutPageShowsTheHost(t *testing.T) {
	sh := newSettingsHarnessWith(t, "about", 900, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/update/status" {
			return false
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "0.4.2800", "autoUpdateSupported": true,
			"autoUpdateStatus": map[string]any{"status": "update-downloaded", "version": "0.4.2892"}})
		return true
	})
	sh.a.rc.parent = New()
	sh.a.rc.settings = map[string]any{}
	sh.frames(30)
	if _, ok := sh.tt.Find("0.4.2800"); !ok {
		t.Fatal("the host's version is not shown")
	}
	if _, ok := sh.tt.Find("Restart Now"); !ok {
		t.Fatal("no Restart Now for the host's downloaded update")
	}
	if _, ok := sh.tt.Find("Send Feedback"); ok {
		t.Fatal("the remote About shows this computer's page")
	}
}

// jym: in a window showing another computer, the sidebar's update badge
// was this computer's. It is that computer's now, and opens its About.
func TestRcUpdateBadgeIsTheHosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/update/status" {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "0.4.2800", "autoUpdateSupported": true,
			"autoUpdateStatus": map[string]any{"status": "update-downloaded", "version": "0.4.2892"}})
	}))
	defer srv.Close()

	saved := aboutUpd
	defer func() { aboutUpd = saved }()
	aboutUpd.status, aboutUpd.version = "update-available", "0.4.2999"

	r := New()
	k := New()
	k.rc.parent, k.rc.host = r, "pc"
	k.client = api.NewClient(srv.URL)
	k.connected, k.threadsReady = true, true
	posted := make(chan func(), 16)
	k.post = func(fn func()) { posted <- fn }
	r.rc.kids = map[string]*App{"pc": k}

	if show, label := r.cvUpdateBadge(); !show || label != "Update" {
		t.Fatalf("this computer's badge = %v %q", show, label)
	}

	r.rc.sel = "pc"
	if show, _ := r.cvUpdateBadge(); show {
		t.Fatal("the badge shows this computer's update before the host's is read")
	}
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("the host's update state is not read")
	}
	if show, label := r.cvUpdateBadge(); !show || label != "Restart to update" {
		t.Fatalf("the host's badge = %v %q", show, label)
	}

	r.cvBadgeClicked()
	if !k.settingsOpen || k.settingsTab != "about" || r.settingsOpen || r.cvApp().updOpen {
		t.Fatalf("the click opened kid=%v/%q here=%v updater=%v", k.settingsOpen, k.settingsTab, r.settingsOpen, r.cvApp().updOpen)
	}

	// A host that cannot update itself shows no badge.
	st := pageState[rcAboutPage](&k.sw, "rc-about")
	st.upd.Supported = false
	if show, _ := r.cvUpdateBadge(); show {
		t.Fatal("a host without an updater shows a badge")
	}

	// Its chat gone, the badge is this computer's again.
	k.connected = false
	if show, label := r.cvUpdateBadge(); !show || label != "Update" {
		t.Fatalf("back here: %v %q", show, label)
	}
}
