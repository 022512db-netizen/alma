//go:build contract

package contract

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(memory-status): memoryService.isReady() answered in Go. The
// memory reads answer Node's 503 while a rebuild runs and serve again once
// it ended; GET /api/memories/status follows. The rebuild is held on its
// first embedding (mockllm.HoldEmbeddings), so the window is certain.
//
// In go mode the server log proves Go asked Node at most once in this test
// (before the change: once per memory read); ALMA_NODE_MEMORY_STATUS=1
// asks Node every time and logs nothing.
func TestCtMemoryStatusGo(t *testing.T) {
	// route: GET /api/memories/status
	c := newClient(t)
	llm, _ := ctMemoryEmbedder(t, c)
	for _, w := range []string{uniq("ct memstatus one"), uniq("ct memstatus two")} {
		ctMemory(t, c, map[string]any{"content": w})
	}
	logFrom := len(b24Log(t))
	port := regexp.MustCompile(`127\.0\.0\.1:\d+|localhost:\d+`)
	counts := regexp.MustCompile(`"(total|current|count|totalMemories|[a-zA-Z]*Count)":\d+`)
	var lines []string
	add := func(name string, r *ctResp, body bool) {
		l := name + ": " + strconv.Itoa(r.Status)
		if body {
			l += " " + counts.ReplaceAllString(port.ReplaceAllString(strings.TrimSpace(string(r.Body)), "HOST"), `"$1":N`)
		}
		lines = append(lines, l)
	}
	reads := func(phase string, body bool) {
		add(phase+" status", c.get("/api/memories/status"), true)
		add(phase+" list", c.get("/api/memories?limit=1"), body)
		add(phase+" stats", c.get("/api/memories/stats"), body)
		add(phase+" search", c.post("/api/memories/search", map[string]any{"query": "memstatus", "rewriteQuery": false, "limit": 1}), body)
	}
	reads("before", false)

	release := llm.HoldEmbeddings()
	defer release()
	before := len(llm.RequestsOf(mockllm.KindEmbeddings))
	done := make(chan *ctResp, 1)
	go func() { done <- c.post("/api/memories/rebuild", map[string]any{}) }()
	eventually(t, 10*time.Second, "the rebuild's first embedding", func() bool {
		return len(llm.RequestsOf(mockllm.KindEmbeddings)) > before
	})
	reads("rebuilding", true)
	release()
	select {
	case r := <-done:
		add("rebuild", r, true)
	case <-time.After(20 * time.Second):
		t.Fatal("rebuild did not finish")
	}
	reads("after", false)

	if ctServer() == "go" && b24HasLog(t) {
		all := b24Log(t)
		window := all[logFrom:]
		asks := strings.Count(window, "[GoMemoryStatus] asked Node")
		if os.Getenv("ALMA_NODE_MEMORY_STATUS") == "1" {
			if strings.Contains(all, "[GoMemoryStatus]") {
				t.Errorf("ALMA_NODE_MEMORY_STATUS=1: Go answered readiness itself")
			}
		} else {
			if asks > 1 {
				t.Errorf("go mode: Go asked Node for memory-status %d times in this test", asks)
			}
			if !strings.Contains(all, "readiness answered in Go") {
				t.Errorf("go mode: readiness never latched")
			}
			t.Logf("memory-status asks: %d in this test, %d since boot", asks, strings.Count(all, "[GoMemoryStatus] asked Node"))
		}
	}
	t.Logf("lines:\n%s", strings.Join(lines, "\n"))
	goldenCompare(t, "memory-status-go.golden.txt", lines)
}
