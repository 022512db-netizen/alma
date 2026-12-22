//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EMobileRelaySelfHostedKey: on a self-hosted relay with no token
// saved, the account box is not shown, so the self-hosted box carries the
// registration key field its hint points at, and Save sends the key
// (Discord: _hyvex_a).
func TestE2EMobileRelaySelfHostedKey(t *testing.T) {
	var mu sync.Mutex
	var posted map[string]any
	status := map[string]any{"enabled": true, "serverUrl": "https://relay.example.com", "hasToken": false, "state": "connected", "e2eEncryption": true, "autoDeviceName": "HQ",
		"pairingLink": "alma://connect?u=https%3A%2F%2Frelay.example.com&k=4hkhciVxqZqxvLkhouES9u8abcdefghijklmnopqrstu&e2e=1"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/mobile-relay/status":
			_ = json.NewEncoder(w).Encode(status)
		case "/api/mobile-relay/token":
			_ = json.NewDecoder(r.Body).Decode(&posted)
			status["hasToken"] = true
			_ = json.NewEncoder(w).Encode(status)
		case "/api/settings":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(srv.URL)
	defer a.Close()
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for v := time.Duration(0); v < d || time.Now().Before(end); v += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			if a.settingsTree == nil {
				a.settingsTree = map[string]any{}
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	a.sw.tab, a.settingsTab = "mobileRelay", "mobileRelay"
	st := pageState[mobileRelayState](&a.sw, "mobileRelay")
	st.poll.kick()
	settle(800 * time.Millisecond)
	if _, ok := tt.Find("Sign in with Google"); ok {
		t.Fatalf("the account box shows on a self-hosted relay with no token; this test expects it hidden")
	}
	sAdvOpen["mobileRelay"] = true
	st.showCustomRelay = true
	settle(600 * time.Millisecond) // Advanced opens
	tt.Scroll(600, 400, 0, 100000)
	settle(600 * time.Millisecond)
	tt.Scroll(600, 400, 0, 100000)
	settle(400 * time.Millisecond)
	// The key's Save sits under Use this relay; Device name's is above.
	hint, ok := tt.Find("Use this relay")
	saves := tt.FindAll("Save")
	if !ok || len(saves) == 0 || saves[len(saves)-1].Y < hint.Y {
		t.Fatalf("no registration key field under the self-hosted hint: %q", tt.Texts())
	}
	save := saves[len(saves)-1]
	shot(t, tt, "mr-selfhosted-key")
	tt.ClickAt(save.X-60, save.Y+save.H/2)
	settle(100 * time.Millisecond)
	tt.Type("relay-secret")
	settle(200 * time.Millisecond)
	if st.customKeyInput != "relay-secret" {
		t.Fatalf("typing did not reach the key field: %q", st.customKeyInput)
	}
	tt.ClickAt(save.X+save.W/2, save.Y+save.H/2)
	settle(800 * time.Millisecond)
	mu.Lock()
	got := posted["relayToken"]
	mu.Unlock()
	if got != "relay-secret" {
		t.Fatalf("token posted = %v, want relay-secret", got)
	}
	if st.customKeyInput != "" {
		t.Errorf("key field not cleared after saving: %q", st.customKeyInput)
	}
}
