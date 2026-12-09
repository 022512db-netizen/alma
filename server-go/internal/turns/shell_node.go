package turns

// Node's way to the background shells Go's native Bash started.
//
// A shell started in a Go turn lives in this process (bashShells), but the
// turn that later reads it can be Node's: Node's background resume
// (flushBgResume) and its other automated turns (steering follow-up, loop,
// goal) run in Node, as does a turn Go hands back. Node's BashOutput looked
// only in its own shellManager, answered "Background shell … not found",
// and the model, told its task had finished but unable to read the result,
// ran the whole command again (X: @JonahFu, 0.4.2011: "后台任务会被重复吊起再执行").
// Node now asks here for a shell it does not hold (shellManager.ts
// readGoShell / killGoShell):
//
//	POST ShellNodePath {"op":"output","id":"…","waitMs":30000}
//	  -> {"found":false} | {"found":true,"shell":{…BackgroundShellSnapshot}}
//	POST ShellNodePath {"op":"kill","id":"…"}
//	  -> {"found":false} | {"found":true,"killed":bool,"signal":string|null}
//
// "output" waits for the shell's exit up to waitMs (at most 60 s, as
// BashOutput's own bound), returns the raw buffers (Node filters and clips
// them as it does its own) and records the read watermark, as a BashOutput
// in a Go turn does.

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// ShellNodePath is Node's way into the background shells Go started.
const ShellNodePath = "/__alma_go/bash/shell"

// shellNodeMaxWait is bashOutput.ts's bound on one read's wait.
const shellNodeMaxWait = 60 * time.Second

// ServeShellNode is ShellNodePath.
func ServeShellNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op     string  `json:"op"`
		ID     string  `json:"id"`
		WaitMs float64 `json:"waitMs"`
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "bad request"})
		return
	}
	s := getBashShell(req.ID)
	if s == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"found": false})
		return
	}
	switch req.Op {
	case "output":
		wait := time.Duration(req.WaitMs * float64(time.Millisecond))
		if wait > shellNodeMaxWait {
			wait = shellNodeMaxWait
		}
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-s.done:
			case <-timer.C:
			case <-r.Context().Done():
				timer.Stop()
				return // Node's read was cancelled (the turn stopped): nothing read
			}
			timer.Stop()
		}
		snap := s.snapshot()
		s.mu.Lock()
		s.readOut, s.readErr = s.outLen, s.errLen
		s.mu.Unlock()
		o := jsjson.NewObject()
		o.Set("id", s.id)
		o.Set("command", s.command)
		if s.description != "" {
			o.Set("description", s.description)
		}
		o.Set("stdout", snap.stdout)
		o.Set("stderr", snap.stderr)
		o.Set("stdoutTruncated", snap.outTrunc)
		o.Set("stderrTruncated", snap.errTrunc)
		o.Set("running", snap.running)
		if snap.exitCode != nil {
			o.Set("exitCode", float64(*snap.exitCode))
		}
		if snap.signal != "" {
			o.Set("signal", snap.signal)
		}
		o.Set("startedAt", snap.startedAt)
		if snap.finishedAt != "" {
			o.Set("finishedAt", snap.finishedAt)
		}
		o.Set("timedOut", snap.timedOut)
		_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "shell": o})
	case "kill":
		in := jsjson.NewObject()
		in.Set("shell_id", req.ID)
		res, err := nativeKillShell(in)
		out, ok := res.(*jsjson.Object)
		if err != nil || !ok {
			_ = json.NewEncoder(w).Encode(map[string]any{"found": false})
			return
		}
		sig, _ := out.Get("signal")
		killed, _ := out.Get("killed")
		_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "killed": killed == true, "signal": sig})
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "unknown op"})
	}
}
