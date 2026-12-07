package server

// G22: taskManager's records (electron/tools/taskManager.ts) while the lazy
// Node child is idle. A Node started now would load tasks.json once
// (loadTasks) and list what it holds; Go reads the same file the same way
// for GET /api/agents, /api/agents/tasks/:id and the other readers of
// s.agentTasks. A file with a running, created or resumed task (the
// startup cleanup's zombies: Go settles them at a Node-less launch,
// g29_taskcleanup.go, so one left is Node's to settle), a record Go cannot
// reproduce byte for byte or a file Node's JSON.parse might read otherwise
// goes to Node, as before. Kill switch
// ALMA_NODE_GEN_LAZY_AGENTS=1.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// idleTaskFile is TASKS_FILE (join(homedir(), '.config', 'alma', 'tasks',
// 'tasks.json')); tests replace it.
var idleTaskFile = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("no home folder")
	}
	return filepath.Join(home, ".config", "alma", "tasks", "tasks.json"), nil
}

// loneSurrogateEsc: JSON.stringify escapes only lone surrogates, which a
// Go string cannot carry.
var loneSurrogateEsc = regexp.MustCompile(`\\u[dD][89a-fA-F]`)

// idleTask is one loaded record: JSON.stringify of it, and of it without
// messages (op 'list').
type idleTask struct{ id, text, listText string }

// readIdleTaskFile is loadTasks()'s Map read from the file: each record
// in the place its id was first seen, a later duplicate's value replacing
// it. ok=false when Go cannot be sure Node reads the file alike.
func readIdleTaskFile() (path string, ids []string, recs []*jsonx.Object, ok bool) {
	p, err := idleTaskFile()
	if err != nil {
		return "", nil, nil, false
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil, nil, true // !existsSync(TASKS_FILE)
	}
	if err != nil || loneSurrogateEsc.Match(data) {
		return "", nil, nil, false
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return "", nil, nil, false // Node logs and keeps none; Go cannot be sure it fails alike
	}
	arr, ok := v.([]any)
	if !ok {
		return p, nil, nil, true // !Array.isArray(data)
	}
	at := map[string]int{}
	for _, e := range arr {
		t, ok := jsonx.AsObject(e)
		if !ok {
			return "", nil, nil, false // t.id on a non-object: null throws, others JS reads
		}
		idv, has := t.Get("id")
		if !has || idv == nil || idv == false || idv == "" {
			continue
		}
		id, ok := idv.(string)
		if !ok {
			return "", nil, nil, false // a number or object key: not a record Go keys
		}
		if i, seen := at[id]; seen {
			recs[i] = t // Map.set keeps the first place
			continue
		}
		at[id] = len(recs)
		ids = append(ids, id)
		recs = append(recs, t)
	}
	return p, ids, recs, true
}

// taskZombie is the startup cleanup's test: a record a restart cut off
// (resumed too, de2cfbc6d).
func taskZombie(t *jsonx.Object) bool {
	st, _ := t.Val("status").(string)
	return st == "running" || st == "created" || st == "resumed"
}

// loadIdleTasks is loadTasks() plus the startup cleanup's check; ok=false
// leaves the read to Node. Go settles the cut-off records itself at a
// Node-less launch (g29_taskcleanup.go); one left (that cleanup off or
// unable) is Node's to settle.
func loadIdleTasks() ([]idleTask, bool) {
	_, ids, recs, ok := readIdleTaskFile()
	if !ok {
		return nil, false
	}
	out := make([]idleTask, 0, len(recs))
	for i, t := range recs {
		if taskZombie(t) {
			return nil, false
		}
		rest := t.Clone()
		rest.Delete("messages")
		out = append(out, idleTask{id: ids[i], text: jsonx.MarshalString(t), listText: jsonx.MarshalString(rest)})
	}
	return out, true
}

// idleAgentTasks is op 'list' while Node is idle.
func (s *Server) idleAgentTasks() (string, bool) {
	if !s.idleFor("AGENTS") {
		return "", false
	}
	recs, ok := loadIdleTasks()
	if !ok {
		return "", false
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, r := range recs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(r.listText)
	}
	b.WriteByte(']')
	return b.String(), true
}

// idleAgentTask is op 'get' while Node is idle; ok=false asks Node.
func (s *Server) idleAgentTask(id string) (text string, found, ok bool) {
	if !s.idleFor("AGENTS") {
		return "", false, false
	}
	recs, ok := loadIdleTasks()
	if !ok {
		return "", false, false
	}
	for _, r := range recs {
		if r.id == id {
			return r.text, true, true
		}
	}
	return "", false, true
}
