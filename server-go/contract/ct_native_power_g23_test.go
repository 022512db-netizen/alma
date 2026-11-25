//go:build contract

package contract

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCtNativePowerIdleG23: the native app's power feed answers as Node's
// in every mode; a lazy go server wakes no Node for it
// (internal/nativepower), and Node, once up, holds what the feed said
// while it was idle (Screen Recording and Accessibility, read back through
// GET /api/activity-recorder/permissions on macOS). Run alone on a fresh
// lazy server Node never starts before the wake:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtNativePowerIdleG23$' sh scripts/contract.sh go
//
// Idle time, a valid display list and power events other than a lock and
// its unlock would change the app's presence for later tests; the unit
// test covers them.
func TestCtNativePowerIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	const displaysErr = `{"error":"displays must be a non-empty list of {id, bounds}"}`
	type call struct {
		body   any
		status int
		want   string
	}
	calls := []call{
		{nil, 200, `{"success":true}`},
		{map[string]any{}, 200, `{"success":true}`},
		{map[string]any{"idleSeconds": -1}, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{map[string]any{"idleSeconds": "5"}, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{map[string]any{"idleSeconds": nil}, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{map[string]any{"event": "ct-nope"}, 400, `{"error":"unknown event"}`},
		{map[string]any{"event": 3}, 400, `{"error":"unknown event"}`},
		{map[string]any{"displays": []any{}}, 400, displaysErr},
		{map[string]any{"displays": "x"}, 400, displaysErr},
		{map[string]any{"displays": []any{map[string]any{"id": "1", "bounds": map[string]any{"x": 0, "y": 0, "width": 1, "height": 1}}}}, 400, displaysErr},
		{map[string]any{"displays": []any{map[string]any{"id": 1, "bounds": map[string]any{"x": 0, "y": 0, "width": 1}}}}, 400, displaysErr},
		{map[string]any{"displays": []any{map[string]any{"id": 1, "bounds": []any{0, 0, 1, 1}}}}, 400, displaysErr},
		{map[string]any{"focused": false}, 200, `{"success":true}`},
		{map[string]any{"event": "lock-screen"}, 200, `{"success":true}`},
		{map[string]any{"event": "unlock-screen"}, 200, `{"success":true}`},
		// Kept up to the bad field, as nativeUpdate does.
		{map[string]any{"screenAccess": false, "accessibility": true, "idleSeconds": -2}, 400, `{"error":"idleSeconds must be a number >= 0"}`},
	}
	first := make([]*ctResp, len(calls))
	for i, k := range calls {
		first[i] = c.post("/api/native-power", k.body)
		if got := strings.TrimSpace(string(first[i].Body)); first[i].Status != k.status || got != k.want {
			t.Fatalf("%v: %d %s, want %d %s", k.body, first[i].Status, got, k.status, k.want)
		}
	}
	if fresh {
		g21NoNode(t, logf, "native-power")
	}
	ctG22WakeNode(c)
	if runtime.GOOS == "darwin" {
		// Node holds what was posted while it was idle (handed over on its
		// ready, so allow it a moment).
		deadline := time.Now().Add(10 * time.Second)
		for {
			o := c.get("/api/activity-recorder/permissions").Want(200).Obj()
			if o["screenRecording"] == "denied" && o["accessibility"] == true {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("Node's permissions after the wake: %v, want screenRecording denied, accessibility true", o)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	for i, k := range calls {
		again := c.post("/api/native-power", k.body)
		if again.Status != first[i].Status || string(again.Body) != string(first[i].Body) {
			t.Fatalf("%v: idle %d %s, Node's %d %s", k.body, first[i].Status, first[i].Body, again.Status, again.Body)
		}
	}
	// Back to the defaults later tests expect: granted, not trusted.
	c.post("/api/native-power", map[string]any{"screenAccess": true, "accessibility": false}).Want(200)
}
