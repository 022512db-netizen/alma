package personal

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type textHost struct{ *fakeHost }

func (h textHost) MessageText(context.Context, string) string {
	return "All done: the report is shipped."
}

func newTurnAgent(t *testing.T, st string) (*Agent, *fakeHost, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(st), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{threads: map[string]bool{"main": true, "other": true}}
	a := New(dir, textHost{h})
	a.now = func() time.Time { return fixedNow }
	a.sleep = func(time.Duration) {}
	return a, h, dir
}

func waitFor(t *testing.T, h *fakeHost, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		h.mu.Lock()
		ok := cond()
		h.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestDispatchProgressAndReport(t *testing.T) {
	a, h, dir := newTurnAgent(t, `{"settings":{"threadId":"main","reportResults":true}}`)
	s := &Service{Agent: a}
	if code, body := serve(t, s, "POST", "/api/personal/dispatch", `{"task":"  "}`); code != 400 || body != `{"error":"task is required"}` {
		t.Fatal(code, body)
	}
	code, body := serve(t, s, "POST", "/api/personal/dispatch", `{"title":"Write report","task":"Write the weekly report"}`)
	if code != 200 || !strings.Contains(body, `"status":"running","startedAt":"2026-11-12T10:00:00.000Z","costUsd":0,"kind":"dispatch","title":"Write report"`) || !strings.Contains(body, `"threadId":"bg1"`) {
		t.Fatal(code, body)
	}
	waitFor(t, h, func() bool { return len(h.turns) == 1 })
	if !strings.HasPrefix(h.turns[0], "bg1|p:m|dispatch|Write the weekly report\n\n[Dispatched from the user's main conversation.") {
		t.Fatal(h.turns[0])
	}
	if code, body := serve(t, s, "POST", "/api/personal/progress", `{"text":"x"}`); code != 400 || body != `{"error":"threadId is required (run this inside a background run)"}` {
		t.Fatal(code, body)
	}
	if code, body := serve(t, s, "POST", "/api/personal/progress", `{"threadId":"other","text":"x"}`); code != 404 || body != `{"error":"This thread is not a running background run"}` {
		t.Fatal(code, body)
	}
	if code, body := serve(t, s, "POST", "/api/personal/progress", `{"threadId":"bg1","text":"  found   the numbers "}`); code != 200 || !strings.Contains(body, `"milestone":"found the numbers"`) {
		t.Fatal(code, body)
	}
	if len(h.notices) != 1 || !strings.HasPrefix(h.notices[0], `main|found the numbers|{"type":"message","status":"progress"`) {
		t.Fatal(h.notices)
	}
	data := obj("threadId", "bg1", "assistantMessageId", "m9")
	a.ThreadEvent(context.Background(), "generation_completed", data)
	run := a.GetRun(sv(a.st.runs[0], "id"))
	if run.Val("status") != "done" || run.Val("summary") != "All done: the report is shipped." || run.Val("reportMessageId") != "n2" {
		t.Fatal(jsonx.MarshalString(run))
	}
	if len(h.notices) != 2 || !strings.HasPrefix(h.notices[1], "main|All done: the report is shipped.|") {
		t.Fatal(h.notices)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if !strings.Contains(string(raw), `"reportMessageId":"n2"`) {
		t.Fatal(string(raw))
	}
}

func TestNoticeWaitsForBusyThread(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","reportResults":true}}`)
	h.busy = true
	a.mu.Lock()
	a.notifyLocked(context.Background(), "hello", obj("type", "message"), nil, "", nil)
	queued := len(a.st.queue)
	a.mu.Unlock()
	if queued != 1 || len(h.notices) != 0 {
		t.Fatal(queued, h.notices)
	}
	h.mu.Lock()
	h.busy = false
	h.mu.Unlock()
	a.mu.Lock()
	a.flushLocked(context.Background())
	queued = len(a.st.queue)
	a.mu.Unlock()
	if queued != 0 || len(h.notices) != 1 {
		t.Fatal(queued, h.notices)
	}
}

func TestGateHoldsForApproval(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","permissions":{"send":"ask","spend":"never"}}}`)
	ctx := context.Background()
	if got := a.Gate(ctx, "Bash", map[string]any{"command": "ls"}, "main", ""); got != "" {
		t.Fatal(got)
	}
	run, err := a.Dispatch(ctx, DispatchInput{Task: "do it"})
	if err != nil {
		t.Fatal(err)
	}
	th := sv(run, "threadId")
	waitFor(t, h, func() bool { return len(h.turns) == 1 })
	in := jsonx.NewObject()
	in.Set("command", "alma personal approve a1")
	if got := a.Gate(ctx, "Bash", in, th, "dispatch"); !strings.HasPrefix(got, "[Blocked] Background runs cannot approve") {
		t.Fatal(got)
	}
	if got, _ := a.ContextFor(ctx, th, "dispatch"); got == "" {
		t.Fatal("no background rules")
	}
	if _, ok := a.ContextFor(ctx, "other", ""); ok {
		t.Fatal("context for a plain thread")
	}
	if len(a.PendingApprovals()) != 0 {
		t.Fatal("approval without a send")
	}
}

func TestInboundRoute(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","routing":{"autoHandle":true}}}`)
	h.small = `{"action":"notify","interrupt":false,"summary":"Bob says hi","reason":"personal"}`
	s := &Service{Agent: a}
	code, body := serve(t, s, "POST", "/api/personal/inbound", `{"from":" bob ","text":"hi there"}`)
	if code != 200 || !strings.Contains(body, `"kind":"inbound"`) || !strings.Contains(body, `"decision":{"action":"notify"`) {
		t.Fatal(code, body)
	}
	if !strings.Contains(body, `"source":"external"`) {
		t.Fatal(body)
	}
}

func TestCronObserver(t *testing.T) {
	a, _, _ := newTurnAgent(t, `{"settings":{"threadId":"main","reportResults":true}}`)
	ctx := context.Background()
	if _, skip := a.BeforeRoutine(ctx); skip {
		t.Fatal("skipped under budget")
	}
	a.OnRoutineStart("j1", "Morning", "cr1", "t1")
	job := obj("id", "j1", "name", "Morning", "payload", obj("threadId", "main"))
	a.OnRoutineEnd(ctx, job, "cr1", sp("Weather is fine."), nil, "t1")
	runs := a.ListRuns(50, "routine")
	if len(runs) != 1 {
		t.Fatal(runs)
	}
	r := runs[0].(*jsonx.Object)
	if r.Val("status") != "done" || r.Val("summary") != "Weather is fine." || r.Val("cronRunId") != "cr1" {
		t.Fatal(jsonx.MarshalString(r))
	}
	a.OnRoutineEnd(ctx, job, "cr2", nil, sp("[Skipped] Busy"), "")
	if sv(a.runForCronLocked("cr2"), "status") != "skipped" || sv(a.runForCronLocked("cr2"), "summary") != "Busy" {
		t.Fatal(jsonx.MarshalString(a.runForCronLocked("cr2")))
	}
}

func TestCheckInSync(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main","proactive":true}}`)
	a.AttachCron(context.Background())
	if strings.Join(h.cron, ",") == "" || h.cron[0] != "listJobs" {
		t.Fatal(h.cron)
	}
}

func TestServeNode(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"settings":{"threadId":"main","dailyBudgetUsd":2}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var ops []string
	host := &NodeHost{Call: func(_ context.Context, body any, long bool) (any, error) {
		o := body.(*jsonx.Object)
		op := sv(o, "op")
		mu.Lock()
		ops = append(ops, op)
		mu.Unlock()
		switch op {
		case "threadExists":
			return o.Val("threadId") == "main", nil
		case "threadMetadata":
			return obj("title", "Main"), nil
		case "pollNotifications":
			return obj("status", "on", "apps", []any{}), nil
		}
		return nil, nil
	}}
	s := &Service{Node: host}
	call := func(body string) string {
		w := httptest.NewRecorder()
		s.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return strings.TrimSpace(w.Body.String())
	}
	if got := call(`{"op":"contextFor","threadId":"main"}`); got != `{"result":null}` {
		t.Fatal(got)
	}
	if got := call(`{"op":"start","dir":` + jsonx.MarshalString(dir) + `}`); !strings.HasPrefix(got, `{"result":{"settings":{"threadId":"main"`) || !strings.Contains(got, `"overBudget":false,"budgetText":"2.00"`) {
		t.Fatal(got)
	}
	if got := call(`{"op":"contextFor","threadId":"main"}`); !strings.HasPrefix(got, `{"result":"`) {
		t.Fatal(got)
	}
	if got := call(`{"op":"inbound","text":"  "}`); !strings.Contains(got, `"status":400`) {
		t.Fatal(got)
	}
	if got := call(`{"op":"nope"}`); got != `{"error":"unknown op nope","status":400}` {
		t.Fatal(got)
	}
	if code, body := serve(t, s, "POST", "/api/personal/notifications/check", ""); code != 200 || !strings.Contains(body, `"notifications":{"status":"on","apps":[]}`) {
		t.Fatal(code, body)
	}
	goos = "linux"
	defer func() { goos = "darwin" }()
	if code, body := serve(t, s, "POST", "/api/personal/notifications/open-access", ""); code != 400 || body != `{"error":"Only on macOS"}` {
		t.Fatal(code, body)
	}
	goos = "darwin"
	if code, body := serve(t, s, "POST", "/api/personal/notifications/open-access", ""); code != 200 || body != `{"ok":true}` {
		t.Fatal(code, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(ops, ","), "openAccess") {
		t.Fatal(ops)
	}
}

// voiceReply: only a reply to the user in the main conversation.
func TestVoiceReplyHook(t *testing.T) {
	a, h, _ := newTurnAgent(t, `{"settings":{"threadId":"main"}}`)
	for _, d := range []*jsonx.Object{
		obj("threadId", "main", "assistantMessageId", "m1"),
		obj("threadId", "main", "assistantMessageId", "m2", "source", "steering-followup"),
		obj("threadId", "main", "assistantMessageId", "m3", "source", "cron"),
		obj("threadId", "other", "assistantMessageId", "m4"),
		obj("threadId", "main"),
	} {
		a.ThreadEvent(context.Background(), "generation_completed", d)
	}
	a.ThreadEvent(context.Background(), "generation_error", obj("threadId", "main", "assistantMessageId", "m5"))
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.Join(h.voices, ",") != "main|m1,main|m2" {
		t.Fatal(h.voices)
	}
}
