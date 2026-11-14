//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestCtComputerUseB69 drives the daemon-backed /api/computer-use routes
// (B69) against contract/fakecu, a stand-in helper that answers each
// request with the command and arguments it got, so the golden holds what
// every route sends the daemon and how its answers and errors come back.
// contract.sh points ALMA_TEST_COMPUTER_USE_HELPER into the sandbox; the
// helper is there only while this test runs.
func TestCtComputerUseB69(t *testing.T) {
	data := os.Getenv("ALMA_CT_DATA")
	helper := os.Getenv("ALMA_TEST_COMPUTER_USE_HELPER")
	if data == "" || helper == "" || runtime.GOOS != "darwin" {
		t.Skip("needs the contract sandbox on macOS")
	}
	c := newClient(t)
	if c.get("/api/computer-use/status").Want(200).Obj()["available"] != false {
		t.Skip("a helper is already present")
	}
	if err := os.MkdirAll(filepath.Dir(helper), 0o755); err != nil {
		t.Fatal(err)
	}
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if out, err := exec.Command(gobin, "build", "-o", helper, "./fakecu").CombinedOutput(); err != nil {
		t.Fatalf("build fakecu: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		c.post("/api/computer-use/shutdown", map[string]any{})
		os.Remove(helper)
	})
	ctPipReset(t, c)

	var lines []string
	add := func(name string, r *ctResp) {
		body := strings.TrimSpace(string(r.Body))
		body = strings.ReplaceAll(body, helper, "<helper>")
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+r.Header.Get("Content-Type")+" "+body)
	}
	add("status", c.get("/api/computer-use/status"))
	for _, p := range []string{"ping", "permissions", "apps"} {
		// route: GET /api/computer-use/ping
		// route: GET /api/computer-use/permissions
		// route: GET /api/computer-use/apps
		add("GET "+p, c.get("/api/computer-use/"+p))
	}
	post := func(path, body string) {
		t.Helper()
		var b any = json.RawMessage(body)
		if body == "" {
			b = []byte{}
		}
		add("POST "+path+" "+body, c.post("/api/computer-use/"+path, b))
	}
	// route: POST /api/computer-use/grant
	post("grant", `{"a":1}`)
	// route: POST /api/computer-use/list_apps
	post("list_apps", `{"days":3}`)
	// route: POST /api/computer-use/launch_app
	post("launch_app", `{"bundle":"com.ct.x","activates":"yes"}`)
	post("launch_app", `{"activates":true}`)
	// route: POST /api/computer-use/windows
	post("windows", `{}`)
	// route: POST /api/computer-use/snap
	post("snap", `{"depth":2,"interactive_only":true}`)
	// route: POST /api/computer-use/get_app_state
	post("get_app_state", `{"bundle":"com.ct.app","threadId":"ct-cu-thread"}`)
	for _, it := range c.get("/api/pip/state").Want(200).Obj()["items"].([]any) {
		if m, _ := it.(map[string]any); m["kind"] == "computer" {
			b, _ := json.Marshal(map[string]any{"label": m["label"], "threadId": m["threadId"], "targetBundle": m["targetBundle"], "targetPid": m["targetPid"]})
			lines = append(lines, "pip after get_app_state: "+string(b))
		}
	}
	// route: POST /api/computer-use/click
	post("click", `{"x":1.0,"y":2,"b":[1e2]}`)
	// route: POST /api/computer-use/perform_secondary_action
	post("perform_secondary_action", `{"ref":"e2"}`)
	// route: POST /api/computer-use/drag
	post("drag", `{}`)
	// route: POST /api/computer-use/type
	post("type", `{}`)
	post("type", `{"ref":"e1","text":null,"replace":0,"show_cursor":false}`)
	// route: POST /api/computer-use/type_text
	post("type_text", `{"show_cursor":null,"ref":null,"pid":4,"text":"hi"}`)
	// route: POST /api/computer-use/press
	post("press", `{"key":"cmd+a"}`)
	// route: POST /api/computer-use/press_key
	post("press_key", `{"pid":2,"key":"esc","x":1}`)
	// route: POST /api/computer-use/set_value
	post("set_value", `{"ref":"r","value":false}`)
	// route: POST /api/computer-use/select_text
	post("select_text", `{"suffix":"s","ref":"r"}`)
	// route: POST /api/computer-use/scroll
	post("scroll", `{"pages":null,"direction":"up"}`)
	post("scroll", `{"pages":0}`)
	// route: POST /api/computer-use/lens
	post("lens", `{}`)
	post("lens", `{"enabled":null}`)
	// route: POST /api/computer-use/raise
	post("raise", `{"pid":12}`)
	// route: POST /api/computer-use/shot
	post("shot", `{"out":"/nowhere/x.png"}`)
	post("shot", ``)
	for _, f := range []string{
		`error:,"error":{"code":"invalid_arg","message":"bad ref","hint":"snap first"}`,
		`error:,"error":{"code":"ax_not_granted","message":"no","hint":null}`,
		`error:,"error":{"code":"weird","message":5}`,
		`error:,"error":{"code":7}`,
		`error:`,
		`error:,"error":null`,
		`error:,"error":false`,
		`nodata`,
		`close`,
	} {
		b, _ := json.Marshal(map[string]string{"fake": f})
		post("windows", string(b))
	}
	post("windows", `{"again":true}`)
	// route: POST /api/computer-use/shutdown
	add("shutdown", c.post("/api/computer-use/shutdown", map[string]any{}))
	os.Remove(helper)
	add("status after", c.get("/api/computer-use/status"))
	add("ping after", c.get("/api/computer-use/ping"))
	goldenCompare(t, "computer_use_b69.golden", lines)
}
