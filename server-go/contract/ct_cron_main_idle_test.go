//go:build contract

package contract

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// A main-mode routine fires on a conversation nobody has open: no client
// on /ws/threads, the thread never read since it was made (so Go's
// main-prepare leaves the read to Node, whose lazy activePath repair
// writes). The run still starts and replies in the conversation; it used
// to wait 180 s for the scheduler's own socket and fail "Timed out waiting
// for a connected backend" (yetone/alma-releases#789, Discord: cheer).
//
//	ALMA_GO_LAZY_NODE=1 CT_RUN='^TestCtCronMainNoClient$' sh server-go/scripts/contract.sh go
func TestCtCronMainNoClient(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	marker := uniq("cron-main-idle")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "routine says " + marker})
	conv := str(ctThread(t, c, map[string]any{"model": model})["id"])
	name := uniq("ct idle routine")
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "at", "schedule": ctCronDueSoon(3 * time.Second), "executionMode": "main",
		"payload": map[string]any{"systemEvent": "check " + marker, "threadId": conv},
	})
	run := ctCronFired(t, c, str(j["id"]))
	if str(run["result"]) != "routine says "+marker {
		t.Fatalf("main run: %v", run)
	}
	msgs := c.get("/api/threads/" + esc(conv) + "/messages").Want(200).Arr()
	if len(msgs) != 1 || assistantText(msgs[0]) != "routine says "+marker {
		t.Fatalf("conversation after the routine: %v", msgs)
	}
}
