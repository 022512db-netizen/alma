//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G10b: a main-session routine's prompt (main-prepare: the routine, its
// instructions, the conversation written to a snapshot file), its reply
// posted into the conversation (post), and a Telegram delivery (deliver,
// against the Bot API mock: chunks split at 4000 UTF-16 units without
// breaking a surrogate pair, Telegram's receipt checked). The transcript is
// compared with testdata/cron-g10b.golden.txt, recorded from Node; in go
// mode the Go server answers every one of those ops.

var (
	g10bISO  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`)
	g10bSnap = regexp.MustCompile(`/\S*/conversation-snapshots/[^ ']+\.md`)
	g10bRunA = regexp.MustCompile(`a{50,}`)
)

// g10bRun runs a job now and returns its newest finished run.
func g10bRun(t *testing.T, c *ctClient, id string, n int) map[string]any {
	t.Helper()
	assertShape(t, "run", c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200).Obj(), obj{"ok": true})
	var run map[string]any
	eventually(t, 60*time.Second, "the run to complete", func() bool {
		runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
		if len(runs) == n && dig(runs, 0, "completedAt") != nil {
			run = runs[0].(map[string]any)
			return true
		}
		return false
	})
	assertShape(t, "run record", run, cronRunShape)
	return run
}

func TestCtCronG10b(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	m := ctAuthServer(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	var names []string
	t.Cleanup(func() {
		seen := map[string]bool{}
		for _, msg := range ws.since(mark) {
			tid := str(dig(msg, "data", "threadId"))
			if tid == "" || seen[tid] {
				continue
			}
			seen[tid] = true
			r := c.get("/api/threads/" + esc(tid))
			for _, n := range names {
				if r.Status == 200 && strings.Contains(string(r.Body), "⏰ Cron: "+n) {
					c.del("/api/threads/" + esc(tid))
				}
			}
		}
	})

	var lines []string
	var subs []string
	norm := func(s string) string {
		s = g10bSnap.ReplaceAllString(s, "<snapshot>")
		s = g10bISO.ReplaceAllString(s, "<ts>")
		for i := len(subs) - 2; i >= 0; i -= 2 {
			s = strings.ReplaceAll(s, subs[i], subs[i+1])
		}
		return g10bRunA.ReplaceAllStringFunc(s, func(a string) string { return fmt.Sprintf("a×%d", len(a)) })
	}
	rec := func(label string, v any) {
		s, ok := v.(string)
		if !ok {
			s = string(mustJSON(v))
		}
		lines = append(lines, label+" "+norm(s))
	}

	// --- main session: the prompt, the snapshot, the posted reply ---
	marker := uniq("g10b-main")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "routine says " + marker})
	conv := str(ctThread(t, c, map[string]any{"model": model})["id"])
	q := t2Inject(t, c, conv, "user", t2Text("  earlier question "+marker+" "))
	a := t2Inject(t, c, conv, "assistant", t2Text("earlier answer"))
	// The conversation as the app has it: opened once (Node's first read
	// repairs its path and marks it; Go's reads then need no write).
	c.get("/api/threads/" + esc(conv)).Want(200)
	name := uniq("ct g10b routine")
	names = append(names, name)
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "every", "schedule": "1h", "executionMode": "main", "enabled": false,
		"payload": map[string]any{"systemEvent": "check " + marker, "threadId": conv,
			"replyTo": map[string]any{"messageId": q, "threadId": conv, "role": "user", "excerpt": "earlier question"}},
	})
	id := str(j["id"])
	subs = append(subs, conv, "<conv>", q, "<q>", a, "<a>", id, "<job>", name, "<name>", marker, "<marker>")
	run := g10bRun(t, c, id, 1)
	subs = append(subs, str(run["id"]), "<run>")
	rec("main run", map[string]any{"result": run["result"], "error": run["error"]})

	// route: GET /api/threads/:id/messages
	msgs := c.get("/api/threads/" + esc(conv) + "/messages").Want(200).Arr()
	if len(msgs) != 3 {
		t.Fatalf("conversation after the routine: %v", msgs)
	}
	posted := msgs[2]
	side := str(dig(posted, "metadata", "personal", "threadId"))
	if side == "" || side == conv {
		t.Fatalf("posted reply: %v", posted)
	}
	pid := str(dig(posted, "id"))
	subs = append(subs, side, "<side>", pid, "<posted>")
	if i := strings.LastIndex(pid, "--"); i >= 0 {
		subs = append(subs, pid[i+2:], "<posted-ui>")
	}
	rec("posted message", dig(posted, "message"))
	rec("posted metadata", dig(posted, "metadata"))
	rec("posted parent", dig(posted, "parentId"))
	rec("active path", t2ActivePath(t, c, conv))
	added := ws.waitFor(mark, 10*time.Second, "the posted message_added", func(msg map[string]any) bool {
		return msg["type"] == "message_added" && dig(msg, "data", "id") == pid
	})
	rec("message_added", map[string]any{"message": dig(added, "data", "message"), "metadata": dig(added, "data", "metadata"), "parentId": dig(added, "data", "parentId")})

	smsgs := c.get("/api/threads/" + esc(side) + "/messages").Want(200).Arr()
	prompt := str(dig(smsgs, 0, "message", "parts", 0, "text"))
	rec("side prompt", prompt)
	file := g10bSnap.FindString(prompt)
	if file == "" {
		t.Fatalf("no snapshot in the prompt: %q", prompt)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	base := file[strings.LastIndex(file, "/")+1:]
	rec("snapshot name", regexp.MustCompile(`^`+regexp.QuoteMeta(conv)+`-\d{13}\.md$`).MatchString(base))
	rec("snapshot", string(b))

	// --- Telegram deliveries against the Bot API mock ---
	const token = "321:ct-g10b"
	const api = "/api.telegram.org/bot" + token + "/sendMessage"
	sends := 700
	m.on("POST", api, func(w http.ResponseWriter, _ *http.Request, body string) {
		if strings.Contains(body, `"chat_id":"404"`) {
			ctAuthWrite(w, 400, map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: chat not found"})
			return
		}
		if strings.Contains(body, `"chat_id":"-555"`) {
			ctAuthWrite(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": 0}})
			return
		}
		sends++
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": sends}})
	})
	ctPatchSettingsUndo(t, c, map[string]any{"telegram": map[string]any{"enabled": false, "botToken": token}})
	tg := uniq("g10b-tg")
	subs = append(subs, tg, "<tg>")
	// 3999 units, then a pair the 4000 cut would split, then a tail.
	llm.On(mockllm.MatchUserText(tg), mockllm.Reply{Text: strings.Repeat("a", 3999) + "😀 tail " + tg})
	job := func(target string) string {
		n := uniq("ct g10b tg")
		names = append(names, n)
		subs = append(subs, n, "<tg-name>")
		j := ctCronJob(t, c, map[string]any{
			"name": n, "scheduleType": "every", "schedule": "1h", "enabled": false,
			"payload": map[string]any{"agentTurn": "send " + tg, "model": model, "deliverTo": target, "deliveryPlatform": "telegram"},
		})
		return str(j["id"])
	}
	okJob := job("-100777")
	r := g10bRun(t, c, okJob, 1)
	rec("telegram run", r["error"])
	for _, q := range m.take() {
		rec("telegram >", ctAuthNormalize(q.String()))
	}
	r = g10bRun(t, c, job("404"), 1)
	rec("chat not found run", r["error"])
	for _, q := range m.take() {
		rec("chat not found >", ctAuthNormalize(q.String()))
	}
	r = g10bRun(t, c, job("-555"), 1)
	rec("no receipt run", r["error"])
	m.take()
	c.put("/api/settings", map[string]any{"telegram": map[string]any{"enabled": false, "botToken": ""}}).Want(200)
	r = g10bRun(t, c, okJob, 2)
	rec("no token run", r["error"])
	if q := m.take(); len(q) != 0 {
		t.Fatalf("a send without a token: %v", q)
	}
	goldenCompare(t, "cron-g10b.golden.txt", lines)
}
