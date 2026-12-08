//go:build contract

package contract

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func TestComputerUseStatus(t *testing.T) {
	c := newClient(t)
	// route: GET /api/computer-use/status
	st := c.get("/api/computer-use/status").Want(200).Obj()
	assertShape(t, "cu status", st, obj{"available": "bool", "helper_path": "string|null", "platform": "string"})
	if st["available"] == false && st["helper_path"] != nil {
		t.Errorf("helper_path %v while unavailable", st["helper_path"])
	}
}

// Without the Swift helper every daemon-backed route fails the same way.
// With a helper these would drive the real desktop, so the test skips.
func TestComputerUseHelperMissing(t *testing.T) {
	c := newClient(t)
	if c.get("/api/computer-use/status").Want(200).Obj()["available"] != false {
		t.Skip("Computer Use helper present: daemon routes would act on the real desktop")
	}
	// Action routes also raise the Computer-Use PIP item; clear it.
	ctPipReset(t, c)

	type rq struct{ method, path string }
	calls := []rq{
		// route: GET /api/computer-use/ping
		{"GET", "/api/computer-use/ping"},
		// route: GET /api/computer-use/permissions
		{"GET", "/api/computer-use/permissions"},
		// route: POST /api/computer-use/grant
		{"POST", "/api/computer-use/grant"},
		// route: GET /api/computer-use/apps
		{"GET", "/api/computer-use/apps"},
		// route: POST /api/computer-use/list_apps
		{"POST", "/api/computer-use/list_apps"},
		// route: POST /api/computer-use/launch_app
		{"POST", "/api/computer-use/launch_app"},
		// route: POST /api/computer-use/windows
		{"POST", "/api/computer-use/windows"},
		// route: POST /api/computer-use/snap
		{"POST", "/api/computer-use/snap"},
		// route: POST /api/computer-use/get_app_state
		{"POST", "/api/computer-use/get_app_state"},
		// route: POST /api/computer-use/click
		{"POST", "/api/computer-use/click"},
		// route: POST /api/computer-use/perform_secondary_action
		{"POST", "/api/computer-use/perform_secondary_action"},
		// route: POST /api/computer-use/drag
		{"POST", "/api/computer-use/drag"},
		// route: POST /api/computer-use/type
		{"POST", "/api/computer-use/type"},
		// route: POST /api/computer-use/type_text
		{"POST", "/api/computer-use/type_text"},
		// route: POST /api/computer-use/press
		{"POST", "/api/computer-use/press"},
		// route: POST /api/computer-use/press_key
		{"POST", "/api/computer-use/press_key"},
		// route: POST /api/computer-use/set_value
		{"POST", "/api/computer-use/set_value"},
		// route: POST /api/computer-use/select_text
		{"POST", "/api/computer-use/select_text"},
		// route: POST /api/computer-use/scroll
		{"POST", "/api/computer-use/scroll"},
		// route: POST /api/computer-use/lens
		{"POST", "/api/computer-use/lens"},
		// route: POST /api/computer-use/raise
		{"POST", "/api/computer-use/raise"},
		// route: POST /api/computer-use/shot
		{"POST", "/api/computer-use/shot"},
	}
	for _, q := range calls {
		var r *ctResp
		if q.method == "GET" {
			r = c.get(q.path)
		} else {
			r = c.post(q.path, map[string]any{})
		}
		// Off macOS the platform check answers before the helper lookup.
		if runtime.GOOS != "darwin" {
			r.Want(400)
			if o := r.Obj(); o["code"] != "unsupported_platform" || !strings.HasPrefix(fmt.Sprint(o["error"]), "computer-use is macOS only (v1).") {
				t.Errorf("%s %s = %v, want unsupported_platform", q.method, q.path, o)
			}
			continue
		}
		r.Want(500)
		o := r.Obj()
		if o["code"] != "helper_missing" || !strings.Contains(str(o["error"]), "Computer Use helper not found") {
			t.Errorf("%s %s = %v, want helper_missing", q.method, q.path, o)
		}
	}

	// Shutting down a daemon that never ran succeeds.
	// route: POST /api/computer-use/shutdown
	sd := c.post("/api/computer-use/shutdown", map[string]any{}).Want(200).Obj()
	assertShape(t, "shutdown", sd, obj{"shut_down": true})
}

// cuApproval returns the approval row for bundle, or nil.
func cuApproval(c *ctClient, bundle string) map[string]any {
	for _, a := range c.get("/api/computer-use/approvals").Want(200).Obj()["approvals"].([]any) {
		if m, _ := a.(map[string]any); m["bundleId"] == bundle {
			return m
		}
	}
	return nil
}

func TestComputerUseApprovals(t *testing.T) {
	c := newClient(t)
	bundle := "com.ct." + uniq("approve")
	t.Cleanup(func() { c.del("/api/computer-use/approvals/" + esc(bundle)) })

	// route: GET /api/computer-use/approvals
	assertShape(t, "approvals", c.get("/api/computer-use/approvals").Want(200).Obj(), obj{"approvals": arr{}})

	// route: POST /api/computer-use/approvals
	r := c.post("/api/computer-use/approvals", map[string]any{"app_name": "x"}).Want(400)
	if got := str(r.Obj()["error"]); got != "bundle_id required" {
		t.Errorf("approve without bundle error = %q", got)
	}
	ap := c.post("/api/computer-use/approvals", map[string]any{"bundle_id": bundle, "app_name": "CT App"}).Want(200).Obj()
	assertShape(t, "approve", ap, obj{"approved": true, "bundle_id": bundle})
	row := cuApproval(c, bundle)
	if row == nil {
		t.Fatalf("approved bundle not listed")
	}
	assertShape(t, "approval row", row, obj{"bundleId": bundle, "appName": "CT App", "approvedAt": "string", "revokedAt": "null", "useCount": 0.0, "lastUsedAt": "null"})

	// route: GET /api/computer-use/check_approval
	r = c.get("/api/computer-use/check_approval").Want(400)
	if got := str(r.Obj()["error"]); got != "bundle required" {
		t.Errorf("check without bundle error = %q", got)
	}
	ca := c.get("/api/computer-use/check_approval?bundle=" + esc(bundle)).Want(200).Obj()
	assertShape(t, "check approved", ca, obj{"approved": true, "strict_mode": "bool"})
	if _, auto := ca["auto_approved"]; auto {
		t.Errorf("explicitly approved app reported auto_approved: %v", ca)
	}
	row = cuApproval(c, bundle)
	if row["useCount"] != 1.0 || row["lastUsedAt"] == nil {
		t.Errorf("check did not bump usage: %v", row)
	}
	// Re-approving keeps the existing name when none is given.
	c.post("/api/computer-use/approvals", map[string]any{"bundle_id": bundle}).Want(200)
	if row = cuApproval(c, bundle); row["appName"] != "CT App" {
		t.Errorf("re-approve lost app name: %v", row)
	}

	// route: DELETE /api/computer-use/approvals/:bundle
	rv := c.del("/api/computer-use/approvals/" + esc(bundle)).Want(200).Obj()
	assertShape(t, "revoke", rv, obj{"revoked": true, "bundle_id": bundle})
	if row = cuApproval(c, bundle); row == nil || row["revokedAt"] == nil {
		t.Errorf("revoked row = %v, want revokedAt set (row kept)", row)
	}
	// Revoking an unknown bundle is not an error.
	c.del("/api/computer-use/approvals/" + esc("com.ct."+uniq("never"))).Want(200)

	// Strict mode: an unapproved (or revoked) app is refused.
	ctPatchSettingsReset(t, c, map[string]any{"computerUseStrictApproval": true}, map[string]any{"computerUseStrictApproval": false})
	ca = c.get("/api/computer-use/check_approval?bundle=" + esc(bundle)).Want(200).Obj()
	assertShape(t, "check strict", ca, obj{"approved": false, "strict_mode": true})
	if row = cuApproval(c, bundle); row["revokedAt"] == nil {
		t.Errorf("strict check re-approved the app: %v", row)
	}
	// Not strict: an unknown app is auto-approved (and recorded).
	c.put("/api/settings", map[string]any{"computerUseStrictApproval": false}).Want(200)
	ca = c.get("/api/computer-use/check_approval?bundle=" + esc(bundle) + "&app_name=Auto").Want(200).Obj()
	assertShape(t, "check auto", ca, obj{"approved": true, "auto_approved": true, "strict_mode": false})
	if row = cuApproval(c, bundle); row["revokedAt"] != nil || row["useCount"] != 2.0 {
		t.Errorf("auto-approved row = %v, want revokedAt null, useCount 2", row)
	}
}

func TestComputerUseActionLog(t *testing.T) {
	c := newClient(t)
	tool := uniq("ct_tool")

	// route: GET /api/computer-use/action_log
	assertShape(t, "action_log", c.get("/api/computer-use/action_log").Want(200).Obj(), obj{"entries": arr{}})

	// route: POST /api/computer-use/action_log
	ctPatchSettingsReset(t, c, map[string]any{"computerUseActionLogging": false}, map[string]any{"computerUseActionLogging": false})
	off := c.post("/api/computer-use/action_log", map[string]any{"tool_name": tool, "args": map[string]any{}}).Want(200).Obj()
	assertShape(t, "log disabled", off, obj{"logged": false, "reason": "logging_disabled"})

	c.put("/api/settings", map[string]any{"computerUseActionLogging": true}).Want(200)
	on := c.post("/api/computer-use/action_log", map[string]any{
		"tool_name": tool, "bundle_id": "com.ct.app", "pid": 77, "args": map[string]any{"x": 1.0},
		"duration_ms": 12, "screenshot_sha": "abc", "error_code": "E1",
	}).Want(200).Obj()
	assertShape(t, "log enabled", on, obj{"logged": true})
	// duration_ms defaults to 0; optional columns null.
	c.post("/api/computer-use/action_log", map[string]any{"tool_name": tool + "-2", "args": []any{}}).Want(200)
	// Missing tool_name/args violate NOT NULL.
	bad := c.post("/api/computer-use/action_log", map[string]any{}).Want(500)
	assertShape(t, "log missing fields", bad.Obj(), obj{"error": "string"})

	ents := c.get("/api/computer-use/action_log?limit=2").Want(200).Obj()["entries"].([]any)
	if len(ents) != 2 {
		t.Fatalf("limit=2 returned %d entries", len(ents))
	}
	// Newest first.
	assertShape(t, "entry 0", ents[0], obj{"id": "number", "loggedAt": "string", "toolName": tool + "-2", "bundleId": "null", "pid": "null", "args": arr{}, "durationMs": 0.0, "screenshotSha": "null", "errorCode": "null"})
	assertShape(t, "entry 1", ents[1], obj{"id": "number", "loggedAt": "string", "toolName": tool, "bundleId": "com.ct.app", "pid": 77.0, "args": obj{"x": 1.0}, "durationMs": 12.0, "screenshotSha": "abc", "errorCode": "E1"})
	if ents[0].(map[string]any)["id"].(float64) <= ents[1].(map[string]any)["id"].(float64) {
		t.Errorf("entries not newest first: %v", ents)
	}
	// limit is capped at 1000 (and non-numbers fall back to 100).
	if n := len(c.get("/api/computer-use/action_log?limit=5000").Want(200).Obj()["entries"].([]any)); n > 1000 {
		t.Errorf("limit=5000 returned %d entries, cap is 1000", n)
	}
	if n := len(c.get("/api/computer-use/action_log?limit=abc").Want(200).Obj()["entries"].([]any)); n > 100 {
		t.Errorf("limit=abc returned %d entries, default is 100", n)
	}
}
