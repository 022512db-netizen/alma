package server

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/tasks"
)

// tasksChildEnv tells the Node child to push taskManager's records to Go
// (tasks.MirrorPath). ALMA_NODE_TASKS=1 keeps Go asking Node for them.
func tasksChildEnv(env []string, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, tasks.Env+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TASKS") != "1" {
		out = append(out, tasks.Env+"=http://127.0.0.1:"+strconv.Itoa(port))
	}
	return out
}

// agentTasks is listTasks() without messages: Go's copy once Node's
// snapshot is in, go-bridge(b35) before that.
func (s *Server) agentTasks(ctx context.Context) (string, error) {
	if s.taskMirror.Ready() {
		return s.taskMirror.List(), nil
	}
	return s.Bridge.AgentTasks(ctx)
}

// agentTask is getTask(id), the same way.
func (s *Server) agentTask(ctx context.Context, id string) (string, bool, error) {
	if s.taskMirror.Ready() {
		text, found := s.taskMirror.Get(id)
		return text, found, nil
	}
	return s.Bridge.AgentTask(ctx, id)
}
