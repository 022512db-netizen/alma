//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// k2UpdCall runs `alma update <op>`'s request against the server while
// the test pumps the UI goroutine.
func k2UpdCall(t *testing.T, p *pump, base, op string) (int, map[string]any) {
	t.Helper()
	type res struct {
		code int
		out  map[string]any
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		method := http.MethodPost
		if op == "status" {
			method = http.MethodGet
		}
		req, _ := http.NewRequest(method, base+"/api/update/"+op, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ch <- res{err: err}
			return
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		ch <- res{code: resp.StatusCode, out: out}
	}()
	var r res
	got := false
	p.until(t, "update "+op, 30*time.Second, nil, func() bool {
		select {
		case r = <-ch:
			got = true
		default:
		}
		return got
	})
	if r.err != nil {
		t.Fatalf("update %s: %v", op, r.err)
	}
	return r.code, r.out
}

// k2Beat pumps the UI goroutine for d.
func k2Beat(t *testing.T, p *pump, d time.Duration) {
	t.Helper()
	end := time.Now().Add(d)
	p.until(t, "a beat", d+5*time.Second, nil, func() bool { return time.Now().After(end) })
}

func TestE2EK2UpdateHost(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	resp, err := http.Post(base+"/api/update/native-host", "application/json", bytes.NewReader([]byte(`{"url":"https://example.com","token":"0123456789abcdef0123"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		t.Skip("server has no /api/update/native-host (server-patches/k2-update-host.patch not applied)")
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a non-loopback host registered: %d", resp.StatusCode)
	}

	// The update this app "finds": a download that reports progress.
	var installs, relaunches atomic.Int32
	failDownload := false
	newUpdate := func() *pkgUpdate {
		return &pkgUpdate{Version: "1.1.0", k2Install: func(ctx context.Context, progress func(done, total int64)) error {
			installs.Add(1)
			for i := int64(1); i <= 4; i++ {
				time.Sleep(100 * time.Millisecond)
				progress(i*25, 100)
			}
			if failDownload {
				return errors.New("nupdate: sha512 mismatch")
			}
			return nil
		}}
	}
	var checkErr error
	supported := true
	defer func(c func(context.Context) (*pkgUpdate, error), r func(), e func() bool, v func() string, every time.Duration) {
		k2UpdCheck, k2UpdRelaunch, aboutUpdatesEnabled, aboutVersion, k2UpdEvery = c, r, e, v, every
		aboutUpd = aboutUpdate{}
	}(k2UpdCheck, k2UpdRelaunch, aboutUpdatesEnabled, aboutVersion, k2UpdEvery)
	k2UpdCheck = func(context.Context) (*pkgUpdate, error) {
		if checkErr != nil {
			return nil, checkErr
		}
		return newUpdate(), nil
	}
	k2UpdRelaunch = func() { relaunches.Add(1) }
	defer func(c func(*App, string) bool) { k2UpdConfirm = c }(k2UpdConfirm)
	var asked atomic.Int32
	var confirm atomic.Bool
	k2UpdConfirm = func(_ *App, source string) bool {
		if source != "api" {
			t.Errorf("confirm source %q", source)
		}
		asked.Add(1)
		return confirm.Load()
	}
	aboutUpdatesEnabled = func() bool { return supported }
	aboutVersion = func() string { return "1.0.0" }
	k2UpdEvery = 500 * time.Millisecond
	aboutUpd = aboutUpdate{}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	a.Connect(base)

	// Registered: the server answers from this app.
	deadline := time.Now().Add(20 * time.Second)
	for {
		_, st := k2UpdCall(t, p, base, "status")
		if st["version"] == "1.0.0" && st["autoUpdateSupported"] == true {
			if s := st["autoUpdateStatus"].(map[string]any); s["status"] != "idle" {
				t.Fatalf("status before a check: %v", st)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("host never answered: %v", st)
		}
		k2Beat(t, p, 200*time.Millisecond)
	}

	// The host refuses requests without its token.
	h := a.k2Upd()
	if r, err := http.Get(h.url + "/status"); err != nil || r.StatusCode != http.StatusForbidden {
		t.Fatalf("tokenless status: %v %v", r, err)
	}

	// alma update check / download / status / install.
	if _, out := k2UpdCall(t, p, base, "download"); out["success"] != false || out["error"] != "No update available. Check for updates first." {
		t.Fatalf("download before check: %v", out)
	}
	if code, out := k2UpdCall(t, p, base, "check"); code != 200 || out["status"] != "update-available" || out["version"] != "1.1.0" {
		t.Fatalf("check: %d %v", code, out)
	}
	if _, st := k2UpdCall(t, p, base, "status"); st["autoUpdateStatus"].(map[string]any)["status"] != "update-available" {
		t.Fatalf("status after check: %v", st)
	}
	if aboutUpd.status != "update-available" || aboutUpd.version != "1.1.0" {
		t.Fatalf("the About page's state: %+v", aboutUpd)
	}
	if code, out := k2UpdCall(t, p, base, "download"); code != 200 || out["success"] != true {
		t.Fatalf("download: %d %v", code, out)
	}
	if installs.Load() != 1 || aboutUpd.status != "update-downloaded" || aboutUpd.transferred != 100 {
		t.Fatalf("after download: installs=%d %+v", installs.Load(), aboutUpd)
	}
	if _, out := k2UpdCall(t, p, base, "check"); out["status"] != "update-downloaded" || out["version"] != "1.1.0" {
		t.Fatalf("check after download: %v", out)
	}
	if _, out := k2UpdCall(t, p, base, "download"); out["success"] != true || installs.Load() != 1 {
		t.Fatalf("second download: %v (installs %d)", out, installs.Load())
	}
	// confirmAndQuitAndInstall: Later leaves Alma running.
	if _, out := k2UpdCall(t, p, base, "install"); out["status"] != "declined" || asked.Load() != 1 {
		t.Fatalf("declined install: %v (asked %d)", out, asked.Load())
	}
	k2Beat(t, p, 1500*time.Millisecond)
	if relaunches.Load() != 0 || aboutUpd.restarting {
		t.Fatalf("relaunched after Later: %d %+v", relaunches.Load(), aboutUpd)
	}
	confirm.Store(true)
	if _, out := k2UpdCall(t, p, base, "install"); out["status"] != "installing" || asked.Load() != 2 {
		t.Fatalf("install: %v (asked %d)", out, asked.Load())
	}
	p.until(t, "relaunch", 5*time.Second, nil, func() bool { return relaunches.Load() == 1 })
	if !aboutUpd.restarting {
		t.Fatal("not restarting")
	}

	// A failed download and a failed check answer origin's errors.
	aboutUpd = aboutUpdate{}
	failDownload = true
	k2UpdCall(t, p, base, "check")
	if _, out := k2UpdCall(t, p, base, "download"); out["success"] != false || out["error"] != "nupdate: sha512 mismatch" {
		t.Fatalf("failed download: %v", out)
	}
	if aboutUpd.status != "error" || aboutUpd.downloadErr == "" {
		t.Fatalf("after a failed download: %+v", aboutUpd)
	}
	checkErr = errors.New("nupdate: feed: 503 Service Unavailable")
	if _, out := k2UpdCall(t, p, base, "check"); out["status"] != "error" || out["message"] != checkErr.Error() {
		t.Fatalf("failed check: %v", out)
	}
	checkErr = nil
	supported = false
	if _, out := k2UpdCall(t, p, base, "check"); out["status"] != "unsupported" || out["message"] != k2UpdUnsupported {
		t.Fatalf("unsupported check: %v", out)
	}
	if _, st := k2UpdCall(t, p, base, "status"); st["autoUpdateSupported"] != false || st["autoUpdateStatus"].(map[string]any)["status"] != "unsupported" {
		t.Fatalf("unsupported status: %v", st)
	}

	// Gone: the server falls back to Electron's updater.
	a.Close()
	k2Beat(t, p, time.Second)
	if _, st := k2UpdCall(t, p, base, "status"); st["version"] == "1.0.0" {
		t.Fatalf("status after the app quit: %v", st)
	}
}
