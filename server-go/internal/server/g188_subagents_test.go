package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/tasks"
	"github.com/yetone/alma/server-go/internal/turns"
)

// G188: /api/subagents list, send and stop while Node is idle.
func TestG188SubagentsIdle(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_GEN_LAZY_SUBAGENTS", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_AGENTS", "")
	p := filepath.Join(t.TempDir(), "tasks.json")
	oldFile, oldLive, oldMeta, oldNow, oldCtl := idleTaskFile, subagentLiveIDs, subagentLiveMeta, subagentNow, subagentControlOp
	t.Cleanup(func() {
		idleTaskFile, subagentLiveIDs, subagentLiveMeta, subagentNow, subagentControlOp = oldFile, oldLive, oldMeta, oldNow, oldCtl
	})
	idleTaskFile = func() (string, error) { return p, nil }
	goLive := map[string]bool{}
	goMeta := map[string]turns.SubagentLiveMeta{}
	nowT := time.Date(2026, 12, 1, 0, 10, 0, 0, time.UTC)
	subagentNow = func() time.Time { return nowT }
	subagentLiveMeta = func() map[string]turns.SubagentLiveMeta { return goMeta }
	var ops []string
	subagentLiveIDs = func() []string {
		var ids []string
		for id := range goLive {
			ids = append(ids, id)
		}
		return ids
	}
	subagentControlOp = func(op, id, text string) bool {
		ops = append(ops, op+":"+id+":"+text)
		return goLive[id]
	}

	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	reg := router.New("")
	s.registerSubagentsIdle(reg)
	call := func(method, target, body string) (int, string) {
		t.Helper()
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, target, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(method, target, nil)
		}
		rt := reg.Lookup(req)
		if rt == nil {
			t.Fatal("no route", target)
		}
		w := httptest.NewRecorder()
		if err := rt.Handler(w, req, []byte(body), false); errors.Is(err, httpx.ErrDefer) {
			return 0, "defer"
		} else if err != nil {
			t.Fatal(err)
		}
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	expect := func(method, target, body string, code int, want string) {
		t.Helper()
		if c, got := call(method, target, body); c != code || got != want {
			t.Fatalf("%s %s: %d %s", method, target, c, got)
		}
	}

	expect("GET", "/api/subagents", "", 200, `{"subagents":[]}`)
	os.WriteFile(p, []byte(`[
		{"id":"a","description":"old","subagentType":"general","agentProfileName":"Ann","status":"completed","runInBackground":1,"parentThreadId":"t1","createdAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-01T00:00:01.000Z","result":{"success":true,"output":"x"},"messages":[1]},
		{"id":"b","status":"failed","updatedAt":"2026-12-02T00:00:00.000Z","result":{"success":false,"error":"boom"}},
		{"id":"c","status":"failed","result":{"success":false,"error":"Process terminated on app restart"}},
		{"id":"d","status":"completed","updatedAt":"2026-12-02T00:00:00.000Z","result":{"success":false}}
	]`), 0o644)
	expect("GET", "/api/subagents", "", 200, `{"subagents":[`+
		`{"id":"b","state":"failed","runInBackground":false,"updatedAt":"2026-12-02T00:00:00.000Z","lastActivityAt":"2026-12-02T00:00:00.000Z","error":"boom"},`+
		`{"id":"d","state":"failed","runInBackground":false,"updatedAt":"2026-12-02T00:00:00.000Z","lastActivityAt":"2026-12-02T00:00:00.000Z"},`+
		`{"id":"a","description":"old","subagentType":"general","agentName":"Ann","state":"completed","runInBackground":true,"parentThreadId":"t1","createdAt":"2026-12-01T00:00:00.000Z","startedAt":"2026-12-01T00:00:00.000Z","updatedAt":"2026-12-01T00:00:01.000Z","lastActivityAt":"2026-12-01T00:00:01.000Z","elapsedMs":1000,"elapsed":"1s"},`+
		`{"id":"c","state":"terminated","runInBackground":false,"error":"Process terminated on app restart"}]}`)

	// send: text first, then the record, then the run.
	expect("POST", "/api/subagents/a/send", `{"text":"  "}`, 400, `{"error":"text is required"}`)
	expect("POST", "/api/subagents/zz/send", `{"text":"hi"}`, 404, `{"error":"No subagent zz"}`)
	expect("POST", "/api/subagents/a/send", `{"text":" hi "}`, 409, `{"error":"Subagent a is not running. Continue it with the Task tool's resume and the new instructions."}`)
	expect("POST", "/api/subagents/zz/stop", "", 404, `{"error":"No subagent zz"}`)
	expect("POST", "/api/subagents/a/stop", "", 409, `{"error":"Subagent a is not running."}`)
	goLive["a"] = true
	goMeta["a"] = turns.SubagentLiveMeta{StartedAt: "2026-12-01T00:01:48.000Z", LastActivityAt: "2026-12-01T00:09:57.000Z"}
	expect("POST", "/api/subagents/a/send", `{"text":" hi "}`, 200, `{"ok":true,"delivered":"before its next step"}`)
	expect("POST", "/api/subagents/a/stop", "", 200, `{"ok":true}`)
	if strings.Join(ops, "|") != "send:a:hi|stop:a:|send:a:hi|stop:a:" {
		t.Fatal(ops)
	}
	if _, got := call("GET", "/api/subagents", ""); !strings.Contains(got, `{"id":"a","description":"old","subagentType":"general","agentName":"Ann","state":"running","runInBackground":true,"parentThreadId":"t1","createdAt":"2026-12-01T00:00:00.000Z","startedAt":"2026-12-01T00:01:48.000Z","updatedAt":"2026-12-01T00:00:01.000Z","lastActivityAt":"2026-12-01T00:09:57.000Z","elapsedMs":492000,"elapsed":"8m12s"}`) {
		t.Fatal(got)
	}
	delete(goMeta, "a")
	// Not a JSON body: Node's.
	if _, got := call("POST", "/api/subagents/a/send", ""); got != "defer" {
		t.Fatal(got)
	}
	// A stamp localeCompare might order otherwise, or a result that is no object.
	for _, bad := range []string{`[{"id":"x","updatedAt":"Dec 1"}]`, `[{"id":"x","updatedAt":5}]`, `[{"id":"x","status":"failed","result":"x"}]`} {
		os.WriteFile(p, []byte(bad), 0o644)
		if _, got := call("GET", "/api/subagents", ""); got != "defer" {
			t.Fatalf("%s: %s", bad, got)
		}
	}
	// A running record in tasks.json is Node's to settle (G22).
	os.WriteFile(p, []byte(`[{"id":"r","status":"running"}]`), 0o644)
	if _, got := call("GET", "/api/subagents", ""); got != "defer" {
		t.Fatal(got)
	}

	// Go's copy: a run Go owns is running; one that says running with
	// nothing behind it is terminated.
	s.taskMirror = &tasks.Mirror{}
	if !s.taskMirror.Seed([]tasks.Record{
		{ID: "r", Text: `{"id":"r","status":"running"}`, ListText: `{"id":"r","status":"running"}`},
		{ID: "o", Text: `{"id":"o","status":"running"}`, ListText: `{"id":"o","status":"running"}`},
	}) {
		t.Fatal("seed")
	}
	s.taskMirror.Own("o", true)
	expect("GET", "/api/subagents", "", 200, `{"subagents":[{"id":"r","state":"terminated","runInBackground":false},{"id":"o","state":"running","runInBackground":false}]}`)
	expect("POST", "/api/subagents/a/stop", "", 404, `{"error":"No subagent a"}`)

	// Node up: Node answers.
	t.Setenv("ALMA_NODE_GEN_LAZY_SUBAGENTS", "1")
	if _, got := call("GET", "/api/subagents", ""); got != "defer" {
		t.Fatal(got)
	}
}

func TestTaskByToolCallLookup(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), taskMirror: &tasks.Mirror{}}
	if !s.taskMirror.Seed([]tasks.Record{
		{ID: "t1", Text: `{"id":"t1","status":"running","parentMessageId":"m1","parentToolCallId":"c1","updatedAt":"2026-12-01T00:00:01.000Z"}`, ListText: `{"id":"t1","status":"running","parentMessageId":"m1","parentToolCallId":"c1","updatedAt":"2026-12-01T00:00:01.000Z"}`},
		{ID: "t2", Text: `{"id":"t2","status":"completed","parentMessageId":"m1","parentToolCallId":"c2","updatedAt":"2026-12-01T00:00:02.000Z"}`, ListText: `{"id":"t2","status":"completed","parentMessageId":"m1","parentToolCallId":"c2","updatedAt":"2026-12-01T00:00:02.000Z"}`},
	}) {
		t.Fatal("seed")
	}
	info, ok := s.taskByToolCall("m1", "c1")
	if !ok || info.ID != "t1" || info.Status != "running" || !info.Running {
		t.Fatalf("c1 = %+v %v", info, ok)
	}
	info, ok = s.taskByToolCall("m1", "c2")
	if !ok || info.ID != "t2" || info.Status != "completed" || info.Running {
		t.Fatalf("c2 = %+v %v", info, ok)
	}
	if _, ok := s.taskByToolCall("m1", "missing"); ok {
		t.Fatal("expected missing tool call to return false")
	}
}
