//go:build contract

package contract

import (
	"regexp"
	"runtime"
	"testing"
	"time"
)

// TestCtRefsB44 checks the reference kinds list, the calendar read's checks
// and the per-thread reindex with real data (B44): a message naming a
// project twice, a prompt and a token that is not one, reindexed, with the
// backlinks read before and after. Node, Go and go-proxy share one golden.
var b44Cut = regexp.MustCompile(`(and @\[)[^"\]]*…`)

func TestCtRefsB44(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	n := newB22Norm()
	var lines []string
	step := func(name string, r *ctResp) *ctResp {
		// The excerpt's cut falls after the workspace id, whose length varies
		// by a character or so: the cut text is written as …
		lines = append(lines, name+" "+itoa(r.Status)+" "+b44Cut.ReplaceAllString(n.str(string(r.Body)), "${1}…"))
		return r
	}

	// route: GET /api/refs/kinds
	step("kinds", c.get("/api/refs/kinds"))

	// route: GET /api/refs/date-calendar
	step("calendar none", c.get("/api/refs/date-calendar"))
	step("calendar reversed", c.get("/api/refs/date-calendar?rangeId="+esc("2031-07-02..2031-07-01~UTC")))
	step("calendar zone", c.get("/api/refs/date-calendar?rangeId="+esc("2031-07-01..2031-07-02~Not/AZone")))
	step("calendar year+", c.get("/api/refs/date-calendar?rangeId="+esc("2031-01-01..2032-01-03~Asia/Shanghai")))
	// On macOS Node runs the CalTool helper; elsewhere native Calendar is
	// unsupported. The golden is recorded on darwin, so this line is checked
	// here rather than recorded.
	if runtime.GOOS != "darwin" {
		got := string(c.get("/api/refs/date-calendar?rangeId=" + esc("2031-07-01..2031-07-08~UTC")).Want(200).Body)
		if want := `{"status":"unsupported","events":[],"error":"Connect a calendar plugin on this host; native Calendar is macOS-only."}`; got != want {
			t.Errorf("calendar off macOS = %s, want %s", got, want)
		}
	}

	w := ctWorkspace(t, c, ctTempDir(t))
	wid := str(w["id"])
	n.add(wid, "<ws>")
	puri := "alma://project/" + wid
	tid := refThread(t, c, ws, model, "ct-b44: @[Proj]("+puri+") then @[Again](ALMA://project/"+wid+"), @[Rule](alma://prompt/ct-b44-rule), @[Bad](alma://nosuch/x) and @[two\nlines]("+puri+").", nil)
	n.learn(c.get("/api/threads/" + esc(tid)).Want(200).Obj())

	var before map[string]any
	eventually(t, 10*time.Second, "the message's backlink", func() bool {
		before = c.get("/api/refs/backlinks?uri=" + esc(puri)).Want(200).Obj()
		bl, _ := before["backlinks"].([]any)
		return len(bl) > 0
	})
	step("backlinks", c.get("/api/refs/backlinks?uri="+esc(puri)))

	// route: POST /api/refs/reindex
	step("reindex", c.post("/api/refs/reindex", map[string]any{"threadId": tid}))
	step("reindex array", c.post("/api/refs/reindex", map[string]any{"threadId": []any{tid}}))
	step("reindex unknown", c.post("/api/refs/reindex", map[string]any{"threadId": "ct-b44-no-such-thread"}))
	step("backlinks after", c.get("/api/refs/backlinks?uri="+esc(puri)))
	step("prompt backlinks", c.get("/api/refs/backlinks?uri="+esc("alma://prompt/ct-b44-rule")))
	goldenCompare(t, "refs_b44.golden", lines)
}
