//go:build contract

package contract

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// TestCtComputerUseB68 pins the edge cases of the computer-use approval and
// action-log routes (B68): bodies with absent or null fields, the limit
// coercion, and check_approval in both modes. Timestamps and ids are left
// out of the golden.
func TestCtComputerUseB68(t *testing.T) {
	// route: GET /api/computer-use/approvals
	// route: POST /api/computer-use/approvals
	// route: DELETE /api/computer-use/approvals/:bundle
	// route: GET /api/computer-use/check_approval
	// route: GET /api/computer-use/action_log
	// route: POST /api/computer-use/action_log
	c := newClient(t)
	var lines []string
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}
	bundle := "com.ct.b68." + uniq("app")
	t.Cleanup(func() { c.del("/api/computer-use/approvals/" + esc(bundle)) })
	row := func(name string) {
		m := cuApproval(c, bundle)
		if m != nil {
			m["approvedAt"] = m["approvedAt"] != nil
			m["revokedAt"] = m["revokedAt"] != nil
			m["lastUsedAt"] = m["lastUsedAt"] != nil
			m["bundleId"] = "<bundle>"
		}
		b, _ := json.Marshal(m)
		lines = append(lines, name+": "+string(b))
	}
	sub := func(r *ctResp) *ctResp {
		r.Body = []byte(strings.ReplaceAll(string(r.Body), bundle, "<bundle>"))
		return r
	}

	add("approve no body", c.post("/api/computer-use/approvals", nil))
	add("approve empty object", c.post("/api/computer-use/approvals", map[string]any{}))
	add("approve null", c.post("/api/computer-use/approvals", map[string]any{"bundle_id": nil}))
	add("approve null name", sub(c.post("/api/computer-use/approvals", map[string]any{"bundle_id": bundle, "app_name": nil})))
	row("row")
	add("approve named", sub(c.post("/api/computer-use/approvals", map[string]any{"bundle_id": bundle, "app_name": "B68"})))
	row("row named")
	add("revoke", sub(c.del("/api/computer-use/approvals/"+esc(bundle))))
	row("row revoked")
	add("check empty bundle", c.get("/api/computer-use/check_approval?bundle="))
	ctPatchSettingsReset(t, c, map[string]any{"computerUseStrictApproval": true, "computerUseActionLogging": true},
		map[string]any{"computerUseStrictApproval": false, "computerUseActionLogging": false})
	add("check strict revoked", c.get("/api/computer-use/check_approval?bundle="+esc(bundle)))
	add("check strict unknown", c.get("/api/computer-use/check_approval?bundle="+esc(bundle+".none")))
	c.put("/api/settings", map[string]any{"computerUseStrictApproval": false}).Want(200)
	add("check auto", c.get("/api/computer-use/check_approval?bundle="+esc(bundle)+"&app_name="))
	row("row auto")
	add("check approved", c.get("/api/computer-use/check_approval?bundle="+esc(bundle)))
	row("row used")

	tool := uniq("ct_b68")
	add("log full", c.post("/api/computer-use/action_log", map[string]any{
		"tool_name": tool, "args": map[string]any{"k": "é", "n": []any{1, 2.5, true, nil}}, "bundle_id": bundle, "pid": 9,
		"duration_ms": nil, "screenshot_sha": nil, "error_code": "E",
	}))
	add("log null args", c.post("/api/computer-use/action_log", map[string]any{"tool_name": tool, "args": nil, "pid": nil}))
	add("log string args", c.post("/api/computer-use/action_log", map[string]any{"tool_name": tool, "args": "s", "duration_ms": -3}))
	mine := func(q string) []string {
		var out []string
		ents := c.get("/api/computer-use/action_log" + q).Want(200).Obj()["entries"].([]any)
		for _, e := range ents {
			m := e.(map[string]any)
			if m["toolName"] != tool {
				continue
			}
			delete(m, "id")
			m["loggedAt"] = m["loggedAt"] != nil
			m["toolName"] = "<tool>"
			if m["bundleId"] == bundle {
				m["bundleId"] = "<bundle>"
			}
			b, _ := json.Marshal(m)
			out = append(out, string(b))
		}
		return out
	}
	for _, q := range []string{"", "?limit=1", "?limit=%202%20", "?limit=0", "?limit=x", "?limit=-1", "?limit=1e1", "?limit=0x2"} {
		lines = append(lines, "log"+q+": "+strings.Join(mine(q), " | "))
	}
	goldenCompare(t, "computer_use_b68.golden", lines)
}
