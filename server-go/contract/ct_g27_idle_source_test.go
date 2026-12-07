//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G27, a cron run's send of an idle thread runs as a Node-less turn
// (threads/entry.go idleSources, server/idledrive.go): on a fresh lazy
// server Node never starts. The frame is CronService's (source "cron", the
// run's ids in userMessageMetadata, no tools picked): the user row is the
// run's (source "cron"), the completion names the run; then a held turn
// that a stop naming another attempt leaves running and one naming its own
// stops (cronowner.go). Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG27IdleSource$' sh server-go/scripts/contract.sh go
func TestCtG27IdleSource(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || logPath == "" {
		t.Skip("idle source: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	cronSend := func(text, run, attempt string) int {
		return tfSend(sock, "generate_response", map[string]any{
			"threadId": tid, "model": model, "source": "cron",
			"userMessage":         map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
			"userMessageMetadata": map[string]any{"sentAtTimeZone": "UTC", "cronRunId": run, "cronAttemptId": attempt},
		})
	}

	// 1. A run that answers.
	llm.On(tfStream("ct-g27 run one"), mockllm.Reply{Text: "Cron answer"})
	evs := turnEvents(t, sock, cronSend(`[System Event - CronJob "ct-g27"] ct-g27 run one`, "run-1", "att-1"), tid)
	done := indexOf(evs, 0, isType("generation_completed"))
	if done < 0 {
		t.Fatalf("run: types %v", evTypes(evs))
	}
	if dig(evs[done], "data", "source") != "cron" || dig(evs[done], "data", "cronRunId") != "run-1" || dig(evs[done], "data", "cronAttemptId") != "att-1" {
		t.Fatalf("run: completion %v", evs[done]["data"])
	}
	g21NoNode(t, logPath, "run")
	users := tfAdded(evs, "user")
	if len(users) != 1 {
		t.Fatalf("run: user rows %v", users)
	}
	_, rows := tfRows(t, c, tid)
	var md map[string]any
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		if dig(m, "id") == users[0] {
			md, _ = dig(m, "metadata").(map[string]any)
		}
	}
	if md["source"] != "cron" || md["cronRunId"] != "run-1" || md["cronAttemptId"] != "att-1" {
		t.Fatalf("run: user row metadata %v", md)
	}
	if a := str(dig(evs[done], "data", "assistantMessageId")); assistantText(rows[a]) != "Cron answer" {
		t.Fatalf("run: answer %q", assistantText(rows[a]))
	}

	// 2. A held run: a stop naming another attempt leaves it, its own stops it.
	llm.On(tfStream("ct-g27 run two"), mockllm.Reply{Text: "Held cron answer", Hold: true})
	mark := cronSend("ct-g27 run two", "run-2", "att-2")
	sock.waitFor(mark, 30*time.Second, "the held run's text", threadEvent("message_delta", tid))
	smark := tfSend(sock, "stop_generation", map[string]any{"threadId": tid, "expectedCronGeneration": map[string]any{"cronRunId": "run-2", "cronAttemptId": "att-1"}})
	if _, stopped := sock.tryWaitFor(smark, 2*time.Second, threadEvent("generation_stopped", tid)); stopped {
		t.Fatal("a stop naming another attempt stopped the run")
	}
	if full := c.get("/api/threads/" + esc(tid)).Want(200).Obj(); full["isGenerating"] != true {
		t.Fatalf("the held run is not generating: %v", full["isGenerating"])
	}
	smark = tfSend(sock, "stop_generation", map[string]any{"threadId": tid, "expectedCronGeneration": map[string]any{"cronRunId": "run-2", "cronAttemptId": "att-2"}})
	evs = turnEvents(t, sock, smark, tid)
	if indexOf(evs, 0, isType("generation_stopped")) < 0 {
		t.Fatalf("own stop: types %v", evTypes(evs))
	}
	tfIdle(t, c, tid)

	// 3. A job's run, end to end: CronService's own socket and frame.
	cronReady(t, c)
	marker := uniq("ct-g27-job")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "cron job says hi " + marker})
	j := ctCronJob(t, c, map[string]any{
		"name": uniq("ct g27 cron"), "scheduleType": "every", "schedule": "1h", "enabled": false,
		"payload": map[string]any{"agentTurn": "please " + marker, "model": model},
	})
	id := str(j["id"])
	c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200)
	var run map[string]any
	eventually(t, 60*time.Second, "the job's run to complete", func() bool {
		runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
		if len(runs) == 1 && dig(runs, 0, "completedAt") != nil {
			run = runs[0].(map[string]any)
			return true
		}
		return false
	})
	if run["error"] != nil || !strings.Contains(str(run["result"]), "cron job says hi "+marker) {
		t.Fatalf("job run: %v", run)
	}
	g21NoNode(t, logPath, "job run")

	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d idle sends went to Node", n)
	}
	time.Sleep(500 * time.Millisecond)
	g21NoNode(t, logPath, "after the runs")
}
