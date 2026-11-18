package turns

// go-bridge(turnattemptcompletion): whether a chat turn runs Gemini's
// AttemptCompletion loop — usesAttemptCompletion (completionRecovery.ts) as
// prepareTurnRequest calls it (electron/turn-attempt-completion.ts). Node
// POSTs TurnAttemptCompletionRequest to AttemptCompletionPath and gets
// {"result": bool} or {"fallback": reason}. Injecting the tool stays in
// Node (builtInTools is Node memory); Go's runner reads the answer back as
// prepared.isGeminiTextModel.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

const (
	AttemptCompletionPath = "/__alma_go/turn/attempt-completion"
	AttemptCompletionEnv  = "ALMA_GO_TURN_ATTEMPT_COMPLETION_URL"
)

// AttemptCompletionChildEnv points the Node child at AttemptCompletionPath;
// ALMA_NODE_TURN_ATTEMPT_COMPLETION=1 keeps the decision in Node.
func AttemptCompletionChildEnv(env []string, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, AttemptCompletionEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_ATTEMPT_COMPLETION") != "1" {
		out = append(out, AttemptCompletionEnv+"="+url)
	}
	return out
}

// TurnAttemptCompletionRequest is the bridge body.
type TurnAttemptCompletionRequest struct {
	ModelID      string  `json:"modelId"`
	ProviderType *string `json:"providerType"`
	ImageOutput  bool    `json:"imageOutput"`
}

// UsesAttemptCompletion is usesAttemptCompletion; ok is false for a model id
// JS would lower-case differently (anything non-ASCII), which Node decides.
func UsesAttemptCompletion(req *TurnAttemptCompletionRequest) (uses, ok bool) {
	for i := 0; i < len(req.ModelID); i++ {
		if req.ModelID[i] >= 0x80 {
			return false, false
		}
	}
	acp := req.ProviderType != nil && *req.ProviderType == "acp"
	return strings.Contains(strings.ToLower(req.ModelID), "gemini") && !req.ImageOutput && !acp, true
}

// ServeAttemptCompletion is the bridge.
func ServeAttemptCompletion(w http.ResponseWriter, r *http.Request) {
	var req TurnAttemptCompletionRequest
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err == nil {
		err = json.Unmarshal(raw, &req)
	}
	if err != nil {
		http.Error(w, `{"error":"bad turn attempt completion request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	var body *jsjson.Object
	if uses, ok := UsesAttemptCompletion(&req); ok {
		body = jsjson.Obj("result", uses)
	} else {
		body = jsjson.Obj("fallback", "turnattemptcompletion: non-ASCII model id")
	}
	b, _ := jsjson.Marshal(body)
	_, _ = w.Write(b)
}
