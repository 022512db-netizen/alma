//go:build e2e

package app

// The Windows Firewall hint against a real server and the real Windows
// Defender Firewall (origin 2846501e): it changes the machine's firewall,
// so it runs only when asked (ALMA_E2E_WINFW=1, on Windows).

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EY1WindowsFirewall(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("ALMA_E2E_WINFW") != "1" {
		t.Skip("changes the Windows Firewall: ALMA_E2E_WINFW=1 on Windows")
	}
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	// A relay that isn't there: LAN direct starts all the same.
	body, _ := json.Marshal(map[string]any{"serverUrl": "http://127.0.0.1:9", "e2eEncryption": true})
	resp, err := http.Post(base+"/api/mobile-relay/enable", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	lanFW := func() (string, int) {
		var st struct {
			LanFirewall *struct {
				Name string `json:"name"`
				Port int    `json:"port"`
			} `json:"lanFirewall"`
		}
		r, err := http.Get(base + "/api/mobile-relay/status")
		if err != nil {
			return "", 0
		}
		defer r.Body.Close()
		if json.NewDecoder(r.Body).Decode(&st) != nil || st.LanFirewall == nil {
			return "", 0
		}
		return st.LanFirewall.Name, st.LanFirewall.Port
	}
	var port int
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		var name string
		if name, port = lanFW(); name == "windows" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the server never saw the firewall block LAN direct (lanFirewall %q)", name)
		}
	}
	t.Logf("blocked: tcp/%d", port)

	a, p, _, _ := msgE2EStart(t, `{"threads":[]}`)
	defer a.Close()
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	frame := func() {
		select {
		case fn := <-p.ch:
			fn()
		default:
		}
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	until := func(what string, d time.Duration, cond func() bool) {
		for end := time.Now().Add(d); !cond(); frame() {
			if time.Now().After(end) {
				t.Fatalf("%s: %q", what, tt.Texts())
			}
		}
	}
	a.sw.tab, a.settingsTab = "mobileRelay", "mobileRelay"
	const btn = "Allow in Windows Firewall"
	until("the hint", 20*time.Second, func() bool { return tt.HasText(btn) })
	for i := 0; i < 40; i++ {
		if r, ok := tt.Find(btn); ok && r.Y > 120 && r.Y+r.H < 640 {
			break
		}
		tt.Scroll(600, 400, 0, 60)
		for j := 0; j < 6; j++ {
			frame()
		}
	}
	for i := 0; i < 60; i++ {
		frame()
	}
	tt.Move(1, 1)
	shot(t, tt, "y1-winfw-hint")
	if err := tt.Click(btn); err != nil {
		t.Fatal(err)
	}
	until("busy", 3*time.Second, func() bool { return a.n1.mr.fwBusy })
	shot(t, tt, "y1-winfw-busy")
	until("done", 3*time.Minute, func() bool { return !a.n1.mr.fwBusy })
	if e := a.n1.mr.fwErr; e != "" {
		shot(t, tt, "y1-winfw-error")
		t.Fatalf("error line: %s", e)
	}
	until("the hint gone", 20*time.Second, func() bool { return !tt.HasText(btn) })
	if name, _ := lanFW(); name != "" {
		t.Fatalf("the server still sees %q", name)
	}
	for i := 0; i < 60; i++ {
		frame()
	}
	shot(t, tt, "y1-winfw-after")
}
