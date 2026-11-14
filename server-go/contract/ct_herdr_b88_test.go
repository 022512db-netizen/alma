//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCtHerdrB88 records the B88 routes' answers with herdr offline (no
// test reaches a real herdr): every check before the hub, the offline
// answers, and the follow refusals. The Go port must answer the same bytes.
func TestCtHerdrB88(t *testing.T) {
	c := newClient(t)
	other := str(ctThread(t, c, nil)["id"])
	main := ctPersonalMain(t, c)
	info := c.get("/api/herdr/info").Want(200).Obj()
	restartPane := uniq("p")
	pairs := []string{other, "<thread>", main, "<main>", restartPane, "<pane>"}
	if h, ok := info["host"].(string); ok && h != "" {
		pairs = append(pairs, `"host":`+jsonPlain(h), `"host":"<host>"`)
	}
	if why, ok := info["offline_reason"].(string); ok && why != "" {
		pairs = append(pairs, jsonPlain(why), `"<why>"`)
	}
	if e, ok := info["herdr_error"].(string); ok && e != "" {
		pairs = append(pairs, jsonPlain(e), `"<herdr_error>"`)
	}
	mask := strings.NewReplacer(pairs...)
	var lines []string
	step := func(label, method, path string, body any) {
		t.Helper()
		if s, ok := body.(string); ok {
			body = json.RawMessage(s)
		}
		res := c.do(method, path, body)
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+mask.Replace(string(res.Body)))
	}
	tok := strings.Repeat("Ab", 32)
	// route: GET /api/herdr/info
	step("info", "GET", "/api/herdr/info", nil)
	// route: GET /api/herdr/workspaces
	step("workspaces", "GET", "/api/herdr/workspaces", nil)
	// route: PUT /api/herdr/live-activity
	step("activity none", "PUT", "/api/herdr/live-activity", `{}`)
	step("activity short", "PUT", "/api/herdr/live-activity", `{"token":"abc"}`)
	step("activity number", "PUT", "/api/herdr/live-activity", `{"token":7}`)
	step("activity array", "PUT", "/api/herdr/live-activity", `[1]`)
	step("activity", "PUT", "/api/herdr/live-activity", `{"token":"`+tok+`","environment":"development"}`)
	step("activity prod", "PUT", "/api/herdr/live-activity", `{"token":"`+tok+`","environment":"staging"}`)
	// route: DELETE /api/herdr/live-activity
	step("activity off", "DELETE", "/api/herdr/live-activity?token="+tok, nil)
	step("activity off all", "DELETE", "/api/herdr/live-activity", nil)
	// route: POST /api/herdr/task
	step("task bad agent", "POST", "/api/herdr/task", `{"text":"x","agent":"gemini"}`)
	step("task agent case", "POST", "/api/herdr/task", `{"text":"x","agent":" Claude "}`)
	step("task agent number", "POST", "/api/herdr/task", `{"text":"x","agent":3}`)
	step("task offline", "POST", "/api/herdr/task", `{"text":"hello","workspace":"w"}`)
	step("task empty", "POST", "/api/herdr/task", `{}`)
	// route: POST /api/herdr/answer
	step("answer none", "POST", "/api/herdr/answer", `{}`)
	step("answer blank", "POST", "/api/herdr/answer", `{"pane":"  "}`)
	step("answer number pane", "POST", "/api/herdr/answer", `{"pane":5}`)
	step("answer offline", "POST", "/api/herdr/answer", `{"pane":"p1","option":1}`)
	// route: POST /api/herdr/restart-agent
	step("restart none", "POST", "/api/herdr/restart-agent", `{"pane":"p1"}`)
	step("restart empty", "POST", "/api/herdr/restart-agent", `{"pane_id":""}`)
	step("restart offline", "POST", "/api/herdr/restart-agent", `{"pane_id":"`+restartPane+`"}`)
	// route: POST /api/herdr/follow
	step("follow none", "POST", "/api/herdr/follow", `{"thread_id":"x"}`)
	step("follow stop", "POST", "/api/herdr/follow", `{"pane":" p1 ","stop":true}`)
	step("follow stop string", "POST", "/api/herdr/follow", `{"pane":"p1","stop":"true"}`)
	step("follow no thread", "POST", "/api/herdr/follow", `{"pane":"p1","task":"t"}`)
	step("follow other", "POST", "/api/herdr/follow", `{"pane":"p1","thread_id":"`+other+`","task":"t"}`)
	step("follow padded thread", "POST", "/api/herdr/follow", `{"pane":"p1","thread_id":" `+main+`","task":"t"}`)
	step("follow no task", "POST", "/api/herdr/follow", `{"pane":"p1","thread_id":"`+main+`","task":"  "}`)
	step("follow unknown pane", "POST", "/api/herdr/follow", `{"pane":"p1","thread_id":"`+main+`","task":"fix the build"}`)
	goldenCompare(t, "herdr_b88.golden", lines)
}

// jsonPlain is JSON.stringify of a string (no HTML escapes).
func jsonPlain(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}
