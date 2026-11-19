//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(compactpersist) C8: a compaction's writes — the rows it marks
// and the indicator it appends to the path — commit in ONE transaction on
// the Go server (threadshttp.ServeCompactPersist); Node indexes and
// broadcasts from the committed rows. A thread of four turns is compacted
// by hand (POST /api/threads/:id/compact): the message_updated and
// message_added frames, byte for byte (ids, times, token counts and the
// archive path masked), and the thread as GET /api/threads/:id serves it
// after the compaction are the same in node and go modes
// (contract/testdata/c8-persist.golden.txt, recorded in node mode). In go
// mode the log shows Go wrote it; with ALMA_NODE_COMPACT_PERSIST=1, that it
// did not.

// c8Tokens are the run-varying token counts (the injected context moves
// them).
var c8Tokens = regexp.MustCompile(`"(originalTokens|compactedTokens|fixedOverheadTokens|timeToFirstTokenMs|streamingDurationMs|tokensPerSecond)":[\d.]+`)

// c8Racy are run-varying values: the snapshot and workspace ids, and the
// memory extraction that may land before or after the compaction.
var c8Racy = regexp.MustCompile(`"(snapshotId|workspaceId)":"[^"]*"|"memoryExtracted":true,"memoryExtractedAt":"[^"]*",`)

// c8Skills are the auto-selected skills' ids, a hash of where the bundled
// skills are installed (they differ from machine to machine).
var c8Skills = regexp.MustCompile(`"autoSelectedSkills":\[[^\]]*\]`)

// c8Marked is a frame of the compaction's: a row it marked or its indicator.
var c8Marked = regexp.MustCompile(`"(isCompacted|compactedPartsBefore|isCompactionIndicator)":`)

func c8InGo() bool {
	return strings.HasPrefix(ctServer(), "go") && os.Getenv("ALMA_NODE_COMPACT_PERSIST") != "1" && os.Getenv("ALMA_NODE_COMPACT") != "1"
}

func TestC8CompactionPersist(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-c8", map[string]any{"apiFormat": "openai-chat"})
	provider, _, _ := strings.Cut(model, ":")
	b6WindowModel(t, c, model, 200000)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	for i := 0; i < 4; i++ {
		text := fmt.Sprintf("ct-c8-seed-%d", i)
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && strings.Contains(q.LastUserText(), text) && !strings.Contains(q.LastUserText(), "full conversation to compact")
		}, mockllm.Reply{Text: text + "-reply" + c7Pad, Usage: &mockllm.Usage{Input: 1000 * (i + 1), Output: 20}})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text+c7Pad), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}
	llm.Once(func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}, mockllm.Reply{Text: "## ct-c8-summary"})

	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	mark := ws.mark()
	ans := c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{}).Want(200).Obj()
	if ans["success"] != true {
		t.Fatalf("compact: %v", ans)
	}
	ws.waitFor(mark, 30*time.Second, "context_compacted", func(m map[string]any) bool {
		return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
	})

	n := newB22Norm()
	n.add(tid, "<thread>")
	var th map[string]any
	raw := c.get("/api/threads/" + esc(tid)).Want(200).Body
	if err := json.Unmarshal(raw, &th); err != nil {
		t.Fatal(err)
	}
	n.learn(th)
	norm := func(s string) string {
		s = c4Saved.ReplaceAllString(s, "Tokens: <counts>")
		s = c4Archive.ReplaceAllString(s, "<archive>")
		s = c8Tokens.ReplaceAllString(s, `"$1":<n>`)
		s = c4Context.ReplaceAllString(s, "[Context: <context>]")
		s = c8Racy.ReplaceAllStringFunc(s, func(m string) string {
			if k, _, ok := strings.Cut(m, ":"); ok && !strings.HasPrefix(m, `"memory`) {
				return k + `:"<v>"`
			}
			return ""
		})
		s = c8Skills.ReplaceAllString(s, `"autoSelectedSkills":<ids>`)
		s = strings.ReplaceAll(s, provider, "<provider>")
		return c3Stamp.ReplaceAllString(n.str(s), "<time>")
	}
	var lines []string
	for _, f := range ws.rawSince(mark) {
		var m map[string]any
		if json.Unmarshal([]byte(f), &m) != nil {
			continue
		}
		typ := str(m["type"])
		if (typ != "message_updated" && typ != "message_added") || str(dig(m, "data", "threadId")) != tid || !c8Marked.MatchString(f) {
			continue
		}
		lines = append(lines, "frame "+norm(f))
	}
	if len(lines) < 3 {
		t.Fatalf("frames: %v", lines)
	}
	lines = append(lines, "thread "+norm(string(raw)))

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		got := strings.Count(log, "[compactpersist] thread "+tid+":")
		if c8InGo() && got != 1 {
			t.Errorf("Go wrote the compaction %d times, want 1", got)
		}
		if !c8InGo() && got != 0 {
			t.Errorf("Go wrote the compaction %d times with the writes in Node", got)
		}
		if strings.Contains(log, "[GoCompactPersist]") {
			t.Errorf("the bridge fell back")
		}
	}
	goldenCompare(t, "c8-persist.golden.txt", lines)
}
