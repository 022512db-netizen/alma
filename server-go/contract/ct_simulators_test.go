//go:build contract

package contract

import (
	"strings"
	"testing"
)

// The host's real simulators are listed but never booted or shut down:
// boot/shutdown are exercised only with ids no device has.
func TestSimulatorsListAndActions(t *testing.T) {
	c := newClient(t)

	// route: GET /api/simulators
	r := c.get("/api/simulators")
	if r.Status == 500 {
		// No simctl on this host.
		assertShape(t, "simulators error", r.Obj(), obj{"error": "string"})
	} else {
		r.Want(200)
		assertShape(t, "simulators", r.Obj(), obj{"devices": arr{obj{"udid": "string", "name": "string", "state": "string", "platform": "string"}}})
	}

	// route: POST /api/simulators/:udid/:action
	for _, p := range []string{
		"/api/simulators/not-a-udid/boot",
		"/api/simulators/00000000-0000-0000-0000-000000000000/erase",
		"/api/simulators/android:bad%20name/boot",
		"/api/simulators/android:/shutdown",
	} {
		r := c.post(p, map[string]any{}).Want(400)
		if got := str(r.Obj()["error"]); got != "bad request" {
			t.Errorf("POST %s error = %q", p, got)
		}
	}

	// An Android emulator that is not running: shutdown is a no-op.
	avd := "ct-" + uniq("avd")
	assertShape(t, "android shutdown", c.post("/api/simulators/android:"+avd+"/shutdown", map[string]any{}).Want(200).Obj(), obj{"ok": true})
	// Booting an AVD that does not exist fails before spawning anything.
	r = c.post("/api/simulators/android:"+avd+"/boot", map[string]any{}).Want(500)
	if e := str(r.Obj()["error"]); !strings.Contains(e, "No Android SDK") && !strings.Contains(e, "No Android Virtual Device named "+avd) {
		t.Errorf("android boot error = %q", e)
	}
	// An iOS udid no device has: simctl refuses.
	r = c.post("/api/simulators/00000000-0000-0000-0000-000000000000/shutdown", map[string]any{}).Want(500)
	assertShape(t, "ios shutdown unknown", r.Obj(), obj{"error": "string"})
}
