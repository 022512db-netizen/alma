//go:build contract

package contract

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B76: the memory sleep cycle end to end, recorded once in node mode and
// shared by every mode: Layer 1 (exact duplicates per namespace, expired
// temporaries), Layer 2 (a similarity merge), Layer 3 (an LLM merge with a
// synthesis, its prompt, the synthesized row's metadata), the dry-run
// preview of each, the run records, the archive and the /ws/memory events.
// Ids, run ids and timestamps are replaced by names.
func TestCtMemoriesSleepB76(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	// The cycle reads every memory: start from none.
	c.del("/api/memories").Want(200)
	sleep := func(s map[string]any) {
		t.Helper()
		ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": model, "toolModel": model, "sleep": s}})
	}
	ws := wsDial(t, "/ws/memory")

	names := map[string]string{}
	name := func(id any, n string) { names[str(id)] = n }
	isoRE := regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z`)
	dateRE := regexp.MustCompile(`"nextRunDate":"\d{4}-\d\d-\d\d"`)
	genIDRE := regexp.MustCompile(`\b[0-9a-z]{17,20}\b`)
	// mockllm counts tokens by length, and Node's ids vary in length.
	tokRE := regexp.MustCompile(`"(input|output)Tokens":[1-9]\d*`)
	norm := func(s string) string {
		keys := make([]string, 0, len(names))
		for k := range names {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
		for _, k := range keys {
			s = strings.ReplaceAll(s, k, names[k])
		}
		s = isoRE.ReplaceAllString(s, "<TS>")
		s = dateRE.ReplaceAllString(s, `"nextRunDate":"<DATE>"`)
		s = tokRE.ReplaceAllString(s, `"${1}Tokens":<N>`)
		return genIDRE.ReplaceAllString(s, "<ID>")
	}
	var lines []string
	line := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, norm(label+" -> "+itoa(res.Status)+" "+string(res.Body)))
	}
	events := func(label string, mark int) {
		t.Helper()
		ws.waitFor(mark, 10*time.Second, label+" completed", isType("memory-sleep-completed"))
		for _, m := range ws.since(mark) {
			typ := str(m["type"])
			if !strings.HasPrefix(typ, "memory-sleep-") {
				continue
			}
			b, _ := json.Marshal(m["data"])
			lines = append(lines, norm("  ws "+typ+" "+string(b)))
		}
	}
	runOf := func(res *ctResp) string {
		t.Helper()
		id := str(dig(res.Obj(), "run", "id"))
		if id == "" {
			t.Fatalf("run: %s", res.Body)
		}
		return id
	}
	archiveOf := func(label, runID string) {
		t.Helper()
		ar := c.get("/api/memories/archive?runId=" + esc(runID)).Want(200).Obj()
		items, _ := ar["items"].([]any)
		var rows []string
		for _, it := range items {
			m := it.(map[string]any)
			b, _ := json.Marshal(map[string]any{
				"originalId": m["originalId"], "content": m["content"], "reason": m["archivedReason"],
				"mergedInto": m["mergedInto"], "userId": m["userId"], "metadata": m["metadata"],
			})
			rows = append(rows, norm(string(b)))
		}
		sort.Strings(rows)
		for _, r := range rows {
			lines = append(lines, "  "+label+" "+r)
		}
	}
	alive := func(label string, ids ...string) {
		t.Helper()
		var out []string
		for _, id := range ids {
			out = append(out, names[id]+"="+itoa(c.get("/api/memories/"+esc(id)).Status))
		}
		lines = append(lines, label+" "+strings.Join(out, " "))
	}

	// Layer 1 and 2: per-namespace exact duplicates, an expired temporary
	// and a similarity merge (every pair is "similar" at -2).
	sleep(map[string]any{"enabled": true, "dailyTime": "23:59", "llmEnabled": false, "similarityMergeThreshold": -2, "llmMergeLow": -2, "dedupAcrossUserIds": false})
	u, v := "ct-b76-u", "ct-b76-v"
	mk := func(n string, body map[string]any) string {
		t.Helper()
		m := ctMemory(t, c, body)
		name(m["id"], n)
		return str(m["id"])
	}
	a := mk("A", map[string]any{"content": "User likes green tea", "userId": u, "metadata": map[string]any{"importance": 0.9}})
	b := mk("B", map[string]any{"content": "User likes  green tea ", "userId": u, "metadata": map[string]any{"importance": 0.2}})
	cc := mk("C", map[string]any{"content": "User drinks tea every morning", "userId": u, "metadata": map[string]any{"importance": 0.4}})
	d := mk("D", map[string]any{"content": "User likes green tea", "userId": v})
	e := mk("E", map[string]any{"content": "User has a dentist visit", "userId": v, "metadata": map[string]any{"durability": "temporary", "expiresAt": "2001-01-01T00:00:00.000Z"}})

	// A scheduled cycle the server may have started at boot finishes first
	// (23:59 keeps the scheduler from starting another).
	eventually(t, 60*time.Second, "no sleep cycle running", func() bool {
		return c.get("/api/memories/sleep/status").Want(200).Obj()["sleeping"] == false
	})
	// route: GET /api/memories/sleep/status
	st := c.get("/api/memories/sleep/status").Want(200).Obj()
	delete(st, "lastRun") // whether the boot-time scheduler ran depends on the hour
	stb, _ := json.Marshal(st)
	lines = append(lines, norm("status -> "+string(stb)))
	// route: POST /api/memories/sleep/preview
	line("preview layer 1+2", c.post("/api/memories/sleep/preview", map[string]any{}))
	alive("after preview", a, b, cc, d, e)
	mark := ws.mark()
	// route: POST /api/memories/sleep/run
	res := c.post("/api/memories/sleep/run", map[string]any{})
	run1 := runOf(res)
	name(run1, "<RUN1>")
	line("run layer 1+2", res)
	events("run layer 1+2", mark)
	alive("after run", a, b, cc, d, e)
	archiveOf("archived", run1)

	// Layer 3: an LLM merge that deletes two memories into one synthesis.
	c.del("/api/memories").Want(200)
	sleep(map[string]any{"enabled": true, "dailyTime": "23:59", "llmEnabled": true, "dedupAcrossUserIds": true, "similarityMergeThreshold": 1.5, "llmMergeLow": -2})
	p := mk("P", map[string]any{"content": "User's GitHub username is ct-dev", "userId": u, "metadata": map[string]any{"tags": []any{"identity"}, "importance": 0.7}})
	q := mk("Q", map[string]any{"content": "User's Discord username is ctdev99", "userId": u, "metadata": map[string]any{"tags": []any{"identity", "chat"}, "accessCount": 3}})
	r := mk("R", map[string]any{"content": "User likes dark mode", "userId": u})
	reply := `{"delete": ["` + p + `", "` + q + `", "nope"], "synthesize": [{"content": "User's GitHub: ct-dev. Discord: ctdev99.", "durability": "permanent"}, {"content": "  "}]}`
	llm.Reset()
	llm.On(bodyHas("memory consolidation assistant"), mockllm.Reply{Text: "Sure:\n" + reply + "\nDone."})
	line("preview layer 3", c.post("/api/memories/sleep/preview", map[string]any{}))
	alive("after preview", p, q, r)
	gens := llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses)
	if len(gens) != 1 {
		t.Fatalf("%d merge requests in the preview, want 1", len(gens))
	}
	msgs, _ := json.Marshal(gens[0].JSON["messages"])
	lines = append(lines, norm("  llm messages "+string(msgs)))
	mark = ws.mark()
	res = c.post("/api/memories/sleep/run", map[string]any{})
	run2 := runOf(res)
	name(run2, "<RUN2>")
	line("run layer 3", res)
	events("run layer 3", mark)
	alive("after run", p, q, r)
	archiveOf("archived", run2)
	all := c.get("/api/memories").Want(200).Arr()
	for _, m := range all {
		o := m.(map[string]any)
		if names[str(o["id"])] != "" {
			continue
		}
		name(o["id"], "<SYN>")
		t.Cleanup(func() { c.del("/api/memories/" + esc(str(o["id"]))) })
		b, _ := json.Marshal(map[string]any{"content": o["content"], "metadata": o["metadata"], "userId": o["userId"], "threadId": o["threadId"]})
		lines = append(lines, norm("synthesized "+string(b)))
	}

	// A failed merge leaves the cluster alone.
	llm.Reset()
	llm.On(bodyHas("memory consolidation assistant"), mockllm.Reply{Status: 500, ErrorMessage: "ct-b76 down"})
	line("preview llm down", c.post("/api/memories/sleep/preview", map[string]any{}))

	// Disabled, and a dailyTime that is not a string.
	sleep(map[string]any{"enabled": false, "dailyTime": "23:59", "llmEnabled": true, "dedupAcrossUserIds": true, "similarityMergeThreshold": 1.5, "llmMergeLow": -2})
	line("preview disabled", c.post("/api/memories/sleep/preview", map[string]any{}))
	sleep(map[string]any{"enabled": true, "dailyTime": 7, "llmEnabled": true, "dedupAcrossUserIds": true, "similarityMergeThreshold": 1.5, "llmMergeLow": -2})
	// Node's TypeError names a minified variable: only its shape is compared.
	bad := c.get("/api/memories/sleep/status")
	lines = append(lines, "status bad dailyTime -> "+itoa(bad.Status)+" "+regexp.MustCompile(`\w+\.trim is not a function`).ReplaceAllString(str(bad.Obj()["error"]), "<x>.trim is not a function"))
	// route: POST /api/memories/sleep/cancel
	line("cancel idle", c.post("/api/memories/sleep/cancel", map[string]any{}))
	runs := c.get("/api/memories/sleep/runs").Want(200).Obj()
	for i, x := range runs["runs"].([]any) {
		if i >= 2 {
			break
		}
		b, _ := json.Marshal(x)
		lines = append(lines, norm("run record "+string(b)))
	}
	goldenCompare(t, "memories_sleep_b76.golden.txt", lines)
}
