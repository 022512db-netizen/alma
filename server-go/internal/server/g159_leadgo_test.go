package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/lead"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const g159Schema = crystalReadsSchema + `
CREATE TABLE workspaces (id TEXT PRIMARY KEY NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, remote_host_id TEXT,
 is_temporary INTEGER DEFAULT 0, created_at TEXT, updated_at TEXT);
`

func newG159Server(t *testing.T) *Server {
	t.Helper()
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	data := t.TempDir()
	db := routetest.DB(t, g159Schema)
	s := &Server{db: db, cfg: Config{DataDir: data}, herdrRT: &herdr.Runtime{}, herdrSvc: &herdr.Service{DataDir: data}}
	s.leadGoRegister(router.New(""))
	if s.leads == nil {
		t.Fatal("not built")
	}
	t.Cleanup(s.leads.Stop)
	return s
}

func TestG159LeadGoRegister(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	data := t.TempDir()
	// No Go herdr: Node keeps leads.
	off := &Server{cfg: Config{DataDir: data}}
	off.leadGoRegister(router.New(""))
	if off.leads != nil || off.leadGoNodeEnv() != nil {
		t.Fatal("built without Go's herdr")
	}

	s := &Server{cfg: Config{DataDir: data}, herdrRT: &herdr.Runtime{}, herdrSvc: &herdr.Service{DataDir: data}}
	t.Setenv(leadsNodeKey, "1")
	s.leadGoRegister(router.New(""))
	if s.leads != nil {
		t.Fatal("kill switch ignored")
	}
	os.Unsetenv(leadsNodeKey)

	reg := router.New("")
	reg.Handle("GET", "/api/lead/all", g22IdleGroup, false, nil)   // G155's idle reader
	reg.Handle("GET", "/api/lead/links", g22IdleGroup, false, nil) // G156's
	s.leadGoRegister(reg)
	if s.leads == nil || strings.Join(s.leadGoNodeEnv(), " ") != "ALMA_GO_LEADS=1" {
		t.Fatal("not built")
	}
	t.Cleanup(s.leads.Stop)
	for _, p := range []string{"GET /api/lead/all", "GET /api/lead/links", "GET /api/lead/status", "GET /api/lead/read", "GET /api/lead/targets",
		"POST /api/lead/start", "POST /api/lead/stop", "POST /api/lead/goal", "POST /api/lead/spawn", "POST /api/lead/send",
		"POST /api/lead/wait", "POST /api/lead/attach", "POST /api/lead/archive", "POST /api/lead/handoff", "POST /api/lead/gate"} {
		method, path, _ := strings.Cut(p, " ")
		rt := reg.Lookup(httptest.NewRequest(method, path, nil))
		if rt == nil || rt.Group != herdr.Group || rt.Handler == nil {
			t.Fatal("route", p, rt)
		}
	}
	// The store lives with the user's data, as Node's did.
	if want := filepath.Join(os.Getenv("ALMA_USER_DATA_DIR"), "leads"); !strings.HasPrefix(filepath.Join(userConfigDir("leads"), "leads.json"), want) {
		t.Fatal("store outside", want)
	}
}

func TestG159LeadNodeOps(t *testing.T) {
	s := newG159Server(t)
	ctx := context.Background()
	op := func(kv ...any) *jsonx.Object {
		b := jsonx.NewObject()
		for i := 0; i+1 < len(kv); i += 2 {
			b.Set(kv[i].(string), kv[i+1])
		}
		return s.leadNodeOp(ctx, b)
	}
	if got := op("op", "isLead", "threadId", "t1").String(); got != `{"value":false}` {
		t.Fatal(got)
	}
	if got := op("op", "context", "threadId", "t1").String(); got != `{"value":null}` {
		t.Fatal(got)
	}
	if got := op("op", "nope").String(); got != `{"error":{"status":400,"message":"unknown op"}}` {
		t.Fatal(got)
	}
	body := jsonx.NewObject()
	body.Set("ref", "alma:missing")
	if got := op("op", "start", "body", body).String(); got != `{"error":{"status":404,"message":"Thread not found"}}` {
		t.Fatal(got)
	}
	if got := op("op", "start").String(); !strings.HasPrefix(got, `{"error":{"status":400,`) {
		t.Fatal(got)
	}

	// Over HTTP: a body that is not an object.
	rec := httptest.NewRecorder()
	s.serveLeadNode(rec, httptest.NewRequest(http.MethodPost, leadNodePath, strings.NewReader("[1]")))
	if rec.Code != http.StatusBadRequest {
		t.Fatal(rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.serveLeadNode(rec, httptest.NewRequest(http.MethodPost, leadNodePath, strings.NewReader(`{"op":"isLead","threadId":"x"}`)))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"value":false}` {
		t.Fatal(rec.Code, rec.Body.String())
	}

	none := &Server{}
	if got := none.leadNodeOp(ctx, jsonx.NewObject()).String(); got != `{"error":{"status":503,"message":"leads are not running"}}` {
		t.Fatal(got)
	}
}

func TestG159LeadErrStatus(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{&lead.Error{Status: 409, Msg: "x"}, 409},
		{&lead.RPCError{Code: "herdr_unavailable", Message: "x"}, 503},
		{&lead.RPCError{Code: "pane_not_found", Message: "x"}, 400},
		{errors.New("x"), 500},
	} {
		if got := leadErrStatus(c.err); got != c.want {
			t.Fatal(c.err, got)
		}
	}
}

func TestG159LeadHostReads(t *testing.T) {
	s := newG159Server(t)
	db := s.DB()
	ctx := context.Background()
	h := &leadHost{s: s}
	mustExec(t, db, `INSERT INTO workspaces (id, path, name) VALUES ('w1', '/src/app', 'app')`)
	mustExec(t, db, `INSERT INTO workspaces (id, path, name, remote_host_id) VALUES ('w2', '/remote', 'r', 'h1')`)
	mustExec(t, db, `INSERT INTO workspaces (id, path, name, is_temporary) VALUES ('w3', '/tmp/x', 't', 1)`)
	crThread(t, db, "t1", false,
		user("Fix the login bug"),
		`{"role":"assistant","parts":[{"type":"text","text":"  Looking.  "},{"type":"tool-bash"},{"type":"text","text":"Done "}]}`,
		`{"role":"assistant","parts":[{"type":"text","text":"from a subagent"}]}`,
		`{"role":"system","parts":[{"type":"text","text":"sys"}]}`,
		`{"role":"assistant","parts":[{"type":"reasoning","text":"hmm"}]}`,
	)
	mustExec(t, db, `UPDATE chat_messages SET parent_tool_call_id = 'call1' WHERE id = 't1-2'`)
	for id, ws := range map[string]string{"t1": "w1", "t2": "w2", "t3": "w3"} {
		if id != "t1" {
			crThread(t, db, id, false)
		}
		mustExec(t, db, `UPDATE chat_threads SET workspace_id = ? WHERE id = ?`, ws, id)
	}

	if th := h.Thread(ctx, "t1"); th == nil || th.Title != "T t1" || th.ProjectID != "w1" || th.Cwd != "/src/app" {
		t.Fatal(th)
	}
	for _, id := range []string{"t2", "t3"} {
		if th := h.Thread(ctx, id); th == nil || th.Cwd != "" {
			t.Fatal(id, th)
		}
	}
	if h.Thread(ctx, "gone") != nil {
		t.Fatal("a missing thread")
	}

	got := h.AlmaMessages(ctx, "t1", 10)
	if len(got) != 2 || got[0] != (lead.Message{Role: "user", Text: "Fix the login bug"}) || got[1] != (lead.Message{Role: "assistant", Text: "Looking.  \nDone"}) {
		t.Fatalf("%+v", got)
	}
	if got := h.AlmaMessages(ctx, "t1", 1); len(got) != 1 || got[0].Role != "assistant" {
		t.Fatalf("%+v", got)
	}
	if h.AlmaMessages(ctx, "gone", 10) != nil {
		t.Fatal("a missing thread")
	}

	// Without the desktop app, no other computers.
	if list, err := h.Computers(ctx); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	status, body, err := h.Remote(ctx, "c1", "GET", "panes", nil)
	if err != nil || status != 503 || !strings.Contains(jsonx.MarshalString(body), "isn't connected") {
		t.Fatal(status, body, err)
	}
	if ok, err := h.WaitsOnUser(ctx, "t1"); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestG159LeadsNodeSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "server.ts"))
	if err != nil {
		t.Skip(err)
	}
	s := string(src)
	for _, want := range []string{
		"process.env.ALMA_GO_LEADS === '1' && GO_PLUGIN_SET_URL",
		"const leads = goLeads ? null : new LeadService(",
		"'" + leadNodePath + "'",
		"this.app.post('/__alma_go/lead-host'",
		"goLeadProxy ? await goLeadProxy.contextFor(threadId)",
	} {
		if !strings.Contains(s, want) {
			t.Fatal("server.ts lacks", want)
		}
	}
	if strings.Count(s, "new LeadService(") != 1 || strings.Count(s, "registerLeadRoutes(this.app, leads)") != 1 {
		t.Fatal("Node builds a LeadService under ALMA_GO_LEADS=1")
	}
}
