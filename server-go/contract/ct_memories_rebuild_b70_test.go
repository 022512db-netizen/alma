//go:build contract

package contract

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtMemoriesRebuildB70 covers the embedding rebuild (B70): exact bodies,
// every /ws/memory progress event in order, the state the progress and
// status routes report afterwards, a rebuild whose first embedding fails
// (the old vector table is kept) and the search that works after it. The
// memories other tests left behind are counted in, so totals are relative.
func TestCtMemoriesRebuildB70(t *testing.T) {
	// route: POST /api/memories/rebuild
	// route: POST /api/memories/cancel-rebuild
	// route: GET /api/memories/status
	// route: GET /api/memories/rebuild-progress
	c := newClient(t)
	llm, _ := ctMemoryEmbedder(t, c)
	ws := wsDial(t, "/ws/memory")
	var lines []string
	port := regexp.MustCompile(`127\.0\.0\.1:\d+|localhost:\d+`)
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+port.ReplaceAllString(strings.TrimSpace(string(r.Body)), "HOST"))
	}
	words := []string{uniq("ct b70 alpha"), uniq("ct b70 beta"), uniq("ct b70 gamma")}
	for _, w := range words {
		ctMemory(t, c, map[string]any{"content": w})
	}
	total := int(c.get("/api/memories/stats").Want(200).Obj()["total"].(float64))
	norm := func(s string) string {
		s = strings.ReplaceAll(s, `"total":`+strconv.Itoa(total), `"total":N`)
		return strings.ReplaceAll(s, `"current":`+strconv.Itoa(total)+"}", `"current":N}`)
	}
	events := func(mark int) {
		t.Helper()
		ws.waitFor(mark, 10*time.Second, "rebuild end", func(e map[string]any) bool {
			s := dig(e, "data", "status")
			return isType("memory-rebuild-progress")(e) && (s == "completed" || s == "error")
		})
		var seq []string
		for _, e := range ws.since(mark) {
			if !isType("memory-rebuild-progress")(e) {
				continue
			}
			d := e["data"].(map[string]any)
			cur := int(d["current"].(float64))
			label := fmt.Sprint(d["status"], " ", cur)
			if cur == total && cur > 1 {
				label = fmt.Sprint(d["status"], " N")
			} else if cur > 1 {
				label = fmt.Sprint(d["status"], " k")
			}
			if len(seq) > 0 && seq[len(seq)-1] == label && label == "rebuilding k" {
				continue
			}
			if d["total"] != float64(total) {
				label += " total=" + fmt.Sprint(d["total"])
			}
			if e, ok := d["error"]; ok {
				label += " error=" + port.ReplaceAllString(fmt.Sprint(e), "HOST")
			}
			seq = append(seq, label)
		}
		lines = append(lines, "  ws: "+strings.Join(seq, ", "))
	}

	add("cancel idle", c.post("/api/memories/cancel-rebuild", map[string]any{}))
	before := len(llm.RequestsOf(mockllm.KindEmbeddings))
	mark := ws.mark()
	add("rebuild", c.post("/api/memories/rebuild", map[string]any{}))
	events(mark)
	lines = append(lines, fmt.Sprintf("  embedding requests = memories: %v", len(llm.RequestsOf(mockllm.KindEmbeddings))-before == total))
	lines = append(lines, "progress: "+norm(string(c.get("/api/memories/rebuild-progress").Want(200).Body)))
	add("status", c.get("/api/memories/status"))
	hit := c.post("/api/memories/search", map[string]any{"query": words[1], "rewriteQuery": false, "limit": 50}).Want(200).Body
	lines = append(lines, fmt.Sprintf("search finds it after the rebuild: %v", strings.Contains(string(hit), words[1])))

	dead := uniq("ct-custom-dead")
	c.post("/api/providers", map[string]any{
		"id": dead, "name": "CT dead", "type": "custom", "apiKey": "ct-key", "apiFormat": "openai-chat",
		"baseURL": ctLoopbackURL(ctClosedPort(t)) + "/v1", "enabled": true, "models": []string{"mock-dead"},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(dead)) })
	model := str(c.get("/api/memories/embedding-model").Want(200).Obj()["model"])
	patch := map[string]any{
		"memory":  map[string]any{"embeddingModel": dead + ":mock-dead"},
		"network": map[string]any{"retryAttempts": 0.0},
	}
	restore := undoPatch(c.get("/api/settings").Want(200).Obj(), patch)
	c.put("/api/settings", patch).Want(200)
	undo := func() { c.put("/api/settings", restore).Want(200) }
	mark = ws.mark()
	add("rebuild dead", c.post("/api/memories/rebuild", map[string]any{}))
	events(mark)
	lines = append(lines, "progress: "+norm(port.ReplaceAllString(string(c.get("/api/memories/rebuild-progress").Want(200).Body), "HOST")))
	lines = append(lines, fmt.Sprintf("stored model kept: %v", str(c.get("/api/memories/embedding-model").Want(200).Obj()["model"]) == model))
	undo()
	hit = c.post("/api/memories/search", map[string]any{"query": words[2], "rewriteQuery": false, "limit": 50}).Want(200).Body
	lines = append(lines, fmt.Sprintf("old vectors kept: %v", strings.Contains(string(hit), words[2])))
	add("status after error", c.get("/api/memories/status"))
	goldenCompare(t, "memories_rebuild_b70.golden", lines)
}
