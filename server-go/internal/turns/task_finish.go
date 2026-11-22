package turns

// go-bridge(task-finish) (G3b): the end of a Task subagent run Go drives.
// When run-setup answers goFinish, executeAgent's tracing and usage are Go's:
//   - the subagent op of agent_op_traces (agentTracingService.start at the
//     record's start, recordStep per step, recordError per stream error and
//     the finalize of the run's end), surface 'subagent', with the model and
//     the AI SDK provider label Node read off the execution model;
//   - the run's aux_usage_records row (recordAuxUsage, purpose 'subagent');
//   - the failure's stack (goSubagentError's Error, cut at 12 lines; its
//     frames are Go's).
// The rest of finishRun (the rearview visits, the completed progress event,
// the failure's log line, the plugin hook) goes to Node as a pushed
// "finish" event, or the finish op when the push is off.
// ALMA_NODE_GEN_TASK_RUNTIME=1 (or _OWNER / _REGISTRY) leaves all of it to
// Node.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// taskFinish is a goFinish run's trace and usage.
type taskFinish struct {
	db          *sql.DB
	trace       *opTrace
	messageID   string
	model       any
	providerID  string
	usageModel  string
	usageThread *string
}

// takeFinish takes run-setup's goFinish: the record's start says so to
// Node, and startTrace begins the op after it.
func (r *taskRun) takeFinish(gf *nodebridge.TurnTaskGoFinish) bool {
	if gf == nil || r.r.DB == nil {
		return false
	}
	db := r.r.DB()
	if db == nil {
		return false
	}
	r.fin = &taskFinish{db: db, messageID: "sub_" + r.taskID, usageModel: gf.UsageModel, usageThread: gf.UsageThreadID}
	if gf.Model != nil {
		r.fin.model = *gf.Model
	}
	if gf.ProviderID != nil {
		r.fin.providerID = *gf.ProviderID
	}
	return true
}

// startTrace is startRun's agentTracingService.start.
func (r *taskRun) startTrace(in *SubagentRequest) {
	if r.fin == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.base, traceTimeout)
	defer cancel()
	r.fin.trace = startTraceOp(ctx, r.fin.db, r.fin.messageID, in.ThreadID, "subagent", r.fin.model, r.fin.providerID)
}

// recordStep is handleEvent's step.
func (f *taskFinish) recordStep(base context.Context, step any) {
	raw, err := jsjson.Marshal(step)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(base, traceTimeout)
	defer cancel()
	f.trace.recordStep(ctx, raw)
}

// recordStreamError is handleEvent's stream_error: recordError over
// goSubagentError(the wire error).
func (f *taskFinish) recordStreamError(base context.Context, v any) {
	var e nodebridge.TurnError
	if b, err := jsjson.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &e)
	}
	name := e.Name
	if name == "" {
		name = "Error"
	}
	msg := e.Message
	if msg == "" {
		msg = "Subagent failed"
	}
	log.Printf("[Subagent] Stream error: %s: %s", name, msg)
	f.trace.noteError()
	ctx, cancel := context.WithTimeout(base, traceTimeout)
	defer cancel()
	f.trace.writeError(ctx, name, msg+formatCauseChain(&e))
}

func (f *taskFinish) finalize(base context.Context, tf traceFinal) {
	ctx, cancel := context.WithTimeout(base, traceTimeout)
	defer cancel()
	finalizeTrace(ctx, f.db, f.trace, f.messageID, tf)
}

// recordUsage is finishRun's recordAuxUsage over the end's totalUsage.
func (f *taskFinish) recordUsage(base context.Context, rawEnd json.RawMessage) {
	type num = *float64
	var end struct {
		TotalUsage *struct {
			InputTokens       num `json:"inputTokens"`
			OutputTokens      num `json:"outputTokens"`
			InputTokenDetails *struct {
				CacheReadTokens  num `json:"cacheReadTokens"`
				CacheWriteTokens num `json:"cacheWriteTokens"`
			} `json:"inputTokenDetails"`
			OutputTokenDetails *struct {
				ReasoningTokens num `json:"reasoningTokens"`
			} `json:"outputTokenDetails"`
		} `json:"totalUsage"`
	}
	if json.Unmarshal(rawEnd, &end) != nil || end.TotalUsage == nil {
		return
	}
	n := func(p num) int64 {
		if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
			return 0
		}
		return int64(*p)
	}
	u := end.TotalUsage
	in, out := n(u.InputTokens), n(u.OutputTokens)
	if in == 0 && out == 0 {
		return
	}
	var cacheRead, cacheWrite, reasoning int64
	if d := u.InputTokenDetails; d != nil {
		cacheRead, cacheWrite = n(d.CacheReadTokens), n(d.CacheWriteTokens)
	}
	if d := u.OutputTokenDetails; d != nil {
		reasoning = n(d.ReasoningTokens)
	}
	total := in + out
	if total <= 0 {
		return
	}
	model := f.usageModel
	if model == "" {
		model = "unknown"
	}
	var providerID, thread any
	if i := strings.Index(model, ":"); i >= 0 {
		providerID = model[:i]
	}
	if f.usageThread != nil {
		thread = *f.usageThread
	}
	t := time.Now()
	ts := jsISO(t)
	id := "aux_" + strconv.FormatInt(t.UnixMilli(), 36) + "_" + auxRandBase36(8)
	ctx, cancel := context.WithTimeout(base, traceTimeout)
	defer cancel()
	if _, err := f.db.ExecContext(ctx, `INSERT INTO aux_usage_records (id, purpose, model, provider_id, thread_id, date,
		input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, total_tokens, timestamp, created_at)
		VALUES (?, 'subagent', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, model, providerID, thread, ts[:10], in, out, cacheRead, cacheWrite, reasoning, total, ts, ts); err != nil {
		log.Printf("[Subagent] Failed to record run usage: %v", err)
	}
}

func auxRandBase36(n int) string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, n)
	for i := range b {
		k, err := rand.Int(rand.Reader, big.NewInt(36))
		if err != nil {
			b[i] = '0'
			continue
		}
		b[i] = digits[k.Int64()]
	}
	return string(b)
}

// taskFailureStack is goSubagentError(cause).stack cut at 12 lines: V8's
// header (the Error's, before its name was set) and Go's frame.
func taskFailureStack(cause *nodebridge.TurnError) string {
	msg := cause.Message
	if msg == "" {
		msg = "Subagent failed"
	}
	lines := strings.Split("Error: "+msg+"\n    at runSubagent (server-go/internal/turns/subagent.go)", "\n")
	if len(lines) > 12 {
		lines = lines[:12]
	}
	return strings.Join(lines, "\n")
}

// finishOp hands Node the rest of finishRun: pushed as a "finish" event
// for a goFinish run, else (or when the push is off) the finish op, whose
// answer is returned.
func (r *taskRun) finishOp(req nodebridge.TurnTaskRunRequest) (json.RawMessage, error) {
	req.Op = "finish"
	if r.fin != nil {
		ev := jsjson.Obj("type", "finish")
		if end, err := jsjson.Decode(req.End); err == nil {
			ev.Set("end", end)
		}
		if req.Success {
			ev.Set("success", true)
			ev.Set("finalText", req.FinalText)
		}
		if len(req.Failure) > 0 {
			if failure, err := jsjson.Decode(req.Failure); err == nil {
				ev.Set("failure", failure)
			}
		}
		if req.Stack != "" {
			ev.Set("stack", req.Stack)
		}
		if raw, err := jsjson.Marshal(ev); err == nil && r.pushEvent(raw) {
			return nil, nil
		}
	}
	return r.op(r.base, req)
}
