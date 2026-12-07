package turns

// G32e: a Node-less turn's Task, Go's whole. The begin is Go's (taskBegin,
// TaskResolve), the run's request is Go's build (localTaskSetup over
// goTaskTemplate), and Node's side of the run is localTaskSide (G32c,
// G32d). Whether the run can be Go's is decided before the task's record
// or crew context is written: a run any part of which needs Node (a tool
// Go does not run, run_script while the turn's own is not Go's (G33d), a
// model Go does not build, a summary model other than the subagent's, an
// agent the template does not cover) runs whole on Node's tool shell, as
// before (G31). ALMA_NODE_NODELESS_TASK=1 keeps every Node-less Task there.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func nodeLessTaskInGo() bool { return os.Getenv("ALMA_NODE_NODELESS_TASK") != "1" }

// taskSetupPre is a run's setup built before its record was written.
type taskSetupPre struct {
	setup *nodebridge.TurnTaskResponse
	ev    *jsjson.Object
}

// nodeLessTaskSetup is the run's setup when the whole run can be Go's, else
// nil.
func (t *turn) nodeLessTaskSetup(ctx context.Context, rec *jsjson.Object, taskID, toolCallID string) *taskSetupPre {
	why := func(s string) *taskSetupPre {
		log.Printf("[turns] Node-less Task %s runs on Node's tool shell: %s", taskID, s)
		return nil
	}
	if _, ok := t.taskRunsInGo(rec); !ok {
		return why("not a run Go drives")
	}
	setup, ev := t.localTaskSetup(ctx, rec, taskID, toolCallID, nil)
	if setup == nil || ev == nil {
		return why("no setup built in Go")
	}
	var in SubagentRequest
	if err := json.Unmarshal(setup.Request, &in); err != nil || in.RunID != taskID {
		return why("bad request")
	}
	if _, err := t.r.subagentModel(&in); err != nil {
		return why("model: " + err.Error())
	}
	if in.Compaction {
		if sm := autoCompactSummaryModel(t.p.AutoCompactSettings); sm != "" && sm != in.ProviderID+":"+in.ModelID {
			return why("the summary model is not the subagent's")
		}
	}
	return &taskSetupPre{setup: setup, ev: ev}
}

// localTaskBridge is a Node-less turn's TaskBridge: every op is Node's, so
// each falls back (begin) or fails (a run past the point of no return,
// which nodeLessTaskSetup keeps from happening).
type localTaskBridge struct{ t *turn }

var _ TaskBridge = localTaskBridge{}

func (b localTaskBridge) TurnTask(_ context.Context, req nodebridge.TurnTaskRequest) (*nodebridge.TurnTaskResponse, error) {
	if req.Op == "begin" || req.Op == "run-setup" {
		return &nodebridge.TurnTaskResponse{Fallback: true}, nil
	}
	return nil, errors.New("this Task run needs Alma's Node side, which this turn does not have")
}
