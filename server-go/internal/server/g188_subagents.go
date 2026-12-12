package server

// G188: /api/subagents (`alma subagent list|send|stop`, server.ts
// listSubagents / sendSubagent / stopSubagentRoute over subagentControl.ts)
// while the Node child is idle. Node holds no run then, so the live runs
// are the ones Go drives (turns.LiveSubagents, and the records Go owns),
// and a send or stop reaches them the way Node's goControl would. The
// records are Go's copy (the mirror) or tasks.json read as G22 reads it.
// With Node up, or a record Go cannot read alike, Node answers.
// Kill switch ALMA_NODE_GEN_LAZY_SUBAGENTS=1.

import (
	"net/http"
	"regexp"
	"sort"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/turns"
)

func (s *Server) registerSubagentsIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/subagents", g22IdleGroup, false, s.subagentsListIdle)
	r.Handle(http.MethodPost, "/api/subagents/:taskId/send", g22IdleGroup, true, s.subagentSendIdle)
	r.Handle(http.MethodPost, "/api/subagents/:taskId/stop", g22IdleGroup, false, s.subagentStopIdle)
}

// subagentLiveIDs and subagentControlOp are Go's runs (tests replace them).
var (
	subagentLiveIDs   = turns.LiveSubagents
	subagentControlOp = turns.ControlSubagent
)

// subagentRestartMarker is subagentControl.ts RESTART_MARKER.
const subagentRestartMarker = "Process terminated on app restart"

// subagentStamp is a toISOString() stamp: localeCompare orders two of them
// as their bytes do.
var subagentStamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

// subagentRecordsIdle is listTaskRecords() while Node is idle; ok=false
// asks Node.
func (s *Server) subagentRecordsIdle() ([]*jsonx.Object, bool) {
	recs, why := s.subagentRecordsIdleWhy()
	return recs, why == ""
}

// subagentRecordsIdleWhy is subagentRecordsIdle with why it asks Node (a
// fixed phrase, G431).
func (s *Server) subagentRecordsIdleWhy() ([]*jsonx.Object, string) {
	var text string
	if s.taskMirror.Ready() {
		text = s.taskMirror.List()
	} else {
		t, why := s.idleAgentTasksWhy()
		if why != "" {
			return nil, why
		}
		text = t
	}
	if loneSurrogateEsc.MatchString(text) {
		return nil, "task list lone surrogate"
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return nil, "task list not JSON"
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, "task list not an array"
	}
	recs := make([]*jsonx.Object, 0, len(arr))
	for _, e := range arr {
		o, ok := jsonx.AsObject(e)
		if !ok {
			return nil, "task record not an object"
		}
		recs = append(recs, o)
	}
	return recs, ""
}

// subagentLiveIdle is liveSubagentIds() with Node idle, and isAgentRunning.
func (s *Server) subagentLiveIdle(recs []*jsonx.Object) map[string]bool {
	live := map[string]bool{}
	for _, id := range subagentLiveIDs() {
		live[id] = true
	}
	if s.taskMirror.Ready() {
		for _, t := range recs {
			if id, ok := t.Val("id").(string); ok && s.taskMirror.Running(id) {
				live[id] = true
			}
		}
	}
	return live
}

// subagentStateOf is subagentState(t, live).
func subagentStateOf(t *jsonx.Object, live map[string]bool) string {
	if id, ok := t.Val("id").(string); ok && live[id] {
		return "running"
	}
	switch t.Val("status") {
	case "running", "resumed", "created":
		return "terminated"
	}
	res := t.Val("result")
	ro, isObj := jsonx.AsObject(res)
	if isObj && ro.Val("error") == subagentRestartMarker {
		return "terminated"
	}
	if jsonx.Truthy(res) && !(isObj && jsonx.Truthy(ro.Val("success"))) {
		return "failed"
	}
	return "completed"
}

// subagentRow is listSubagents' row; ok=false when Node's would differ.
func subagentRow(t *jsonx.Object, live map[string]bool) (*jsonx.Object, bool) {
	row := jsonx.NewObject()
	if _, ok := t.Val("id").(string); !ok {
		return nil, false // live.has(t.id) of a non-string id
	}
	copyKey := func(to, from string) {
		if v, has := t.Get(from); has {
			row.Set(to, v)
		}
	}
	copyKey("id", "id")
	copyKey("description", "description")
	copyKey("subagentType", "subagentType")
	copyKey("agentName", "agentProfileName")
	row.Set("state", subagentStateOf(t, live))
	row.Set("runInBackground", jsonx.Truthy(t.Val("runInBackground")))
	copyKey("parentThreadId", "parentThreadId")
	copyKey("createdAt", "createdAt")
	copyKey("updatedAt", "updatedAt")
	res := t.Val("result")
	if jsonx.Truthy(res) {
		ro, isObj := jsonx.AsObject(res)
		if !isObj {
			return nil, false
		}
		if !jsonx.Truthy(ro.Val("success")) {
			if v, has := ro.Get("error"); has {
				row.Set("error", v)
			}
		}
	}
	return row, true
}

// subagentSortKey is (t.updatedAt || ”); ok=false for one localeCompare
// would throw on or order otherwise than its bytes.
func subagentSortKey(t *jsonx.Object) (string, bool) {
	v := t.Val("updatedAt")
	if !jsonx.Truthy(v) {
		return "", true
	}
	s, ok := v.(string)
	if !ok || !subagentStamp.MatchString(s) {
		return "", false
	}
	return s, true
}

func (s *Server) subagentsListIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("SUBAGENTS") {
		return httpx.ErrDefer
	}
	recs, ok := s.subagentRecordsIdle()
	if !ok {
		return httpx.ErrDefer
	}
	live := s.subagentLiveIdle(recs)
	type keyed struct {
		row *jsonx.Object
		key string
	}
	rows := make([]keyed, 0, len(recs))
	for _, t := range recs {
		row, ok := subagentRow(t, live)
		if !ok {
			return httpx.ErrDefer
		}
		key, ok := subagentSortKey(t)
		if !ok {
			return httpx.ErrDefer
		}
		rows = append(rows, keyed{row, key})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].key > rows[j].key })
	list := make([]any, len(rows))
	for i, k := range rows {
		list[i] = k.row
	}
	o := jsonx.NewObject()
	o.Set("subagents", list)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// subagentKnownIdle is !!getTaskRecord(id) while Node is idle; ok=false
// asks Node.
func (s *Server) subagentKnownIdle(id string) (found, ok bool) {
	if s.taskMirror.Ready() {
		_, found = s.taskMirror.Get(id)
		return found, true
	}
	_, found, ok = s.idleAgentTask(id)
	return found, ok
}

func (s *Server) subagentSendIdle(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if !s.idleFor("SUBAGENTS") {
		return httpx.ErrDefer
	}
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	id := router.Param(r, "taskId")
	text := ""
	if v, ok := in.Val("text").(string); ok {
		text = jsonx.TrimJS(v)
	}
	if text == "" {
		httpx.Error(w, r, http.StatusBadRequest, "text is required")
		return nil
	}
	found, ok := s.subagentKnownIdle(id)
	if !ok {
		return httpx.ErrDefer
	}
	if !found {
		httpx.Error(w, r, http.StatusNotFound, "No subagent "+id)
		return nil
	}
	if !subagentControlOp("send", id, text) {
		httpx.Error(w, r, http.StatusConflict, "Subagent "+id+" is not running. Continue it with the Task tool's resume and the new instructions.")
		return nil
	}
	o := jsonx.NewObject()
	o.Set("ok", true)
	o.Set("delivered", "before its next step")
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Server) subagentStopIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("SUBAGENTS") {
		return httpx.ErrDefer
	}
	id := router.Param(r, "taskId")
	found, ok := s.subagentKnownIdle(id)
	if !ok {
		return httpx.ErrDefer
	}
	if !found {
		httpx.Error(w, r, http.StatusNotFound, "No subagent "+id)
		return nil
	}
	if !subagentControlOp("stop", id, "") {
		httpx.Error(w, r, http.StatusConflict, "Subagent "+id+" is not running.")
		return nil
	}
	o := jsonx.NewObject()
	o.Set("ok", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
