package app

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A restart a paired phone asks for (the server marks it X-Alma-Update-Source:
// phone) installs without the desktop's Restart Now / Later question, which
// nobody is at the computer to answer; it waits for a staged update, and
// anything unmarked still asks.
func TestK2UpdatePhoneInstall(t *testing.T) {
	lcp := lcPath
	lcPath = func() string { return filepath.Join(t.TempDir(), "lifecycle.log") }
	t.Cleanup(func() { lcPath = lcp })
	prevLocal := cvLocalPath
	localFile := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return localFile }
	t.Cleanup(func() { cvLocalPath = prevLocal; cvLocal.loaded = false })
	var asked, relaunched atomic.Int32
	conf, rel := k2UpdConfirm, k2UpdRelaunch
	k2UpdConfirm = func(*App, string) bool { asked.Add(1); return false }
	k2UpdRelaunch = func() { relaunched.Add(1) }
	t.Cleanup(func() { k2UpdConfirm, k2UpdRelaunch = conf, rel; aboutUpd = aboutUpdate{} })

	a := New()
	t.Cleanup(a.Close)
	h := a.k2Upd()
	if err := a.k2UpdServe(h); err != nil {
		t.Fatal(err)
	}
	install := func(source string) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, h.url+"/install", nil)
		req.Header.Set("X-Alma-Update-Token", h.token)
		if source != "" {
			req.Header.Set(k2UpdSourceHeader, source)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		s, _ := out["status"].(string)
		return s
	}

	aboutUpd = aboutUpdate{status: "update-available", version: "9.9.9"}
	if got := install("phone"); got != "not-ready" {
		t.Fatalf("phone install before the download: %q, want not-ready", got)
	}
	aboutUpd.status = "update-downloaded"
	if got := install("api"); got != "declined" || asked.Load() != 1 {
		t.Fatalf("unmarked install: %q (asked %d), want declined after asking", got, asked.Load())
	}
	if got := install("phone"); got != "installing" || asked.Load() != 1 {
		t.Fatalf("phone install: %q (asked %d), want installing without asking", got, asked.Load())
	}
	deadline := time.Now().Add(5 * time.Second)
	for relaunched.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if relaunched.Load() != 1 {
		t.Fatalf("relaunched %d times, want 1", relaunched.Load())
	}
}
