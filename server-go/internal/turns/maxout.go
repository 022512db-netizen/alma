package turns

// go-bridge(turnmaxout): the maxOutputTokens a chat turn sends
// (electron/turn-max-output-tokens.ts computeTurnMaxOutputTokens, the
// "Set maxOutputTokens from model capabilities" block of
// prepareTurnRequest). Node POSTs TurnMaxOutputTokensRequest to
// MaxOutputTokensPath and gets {"result": {maxOutputTokens, explicit}} or
// {"fallback": reason}. Node sends only a capability that is absent or a
// finite number; anything else is answered as a fallback here too.

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

const (
	MaxOutputTokensPath = "/__alma_go/turn/max-output-tokens"
	MaxOutputTokensEnv  = "ALMA_GO_TURN_MAX_OUTPUT_TOKENS_URL"
)

// MaxOutputTokensChildEnv points the Node child at MaxOutputTokensPath;
// ALMA_NODE_TURN_MAX_OUTPUT_TOKENS=1 keeps it in Node.
func MaxOutputTokensChildEnv(env []string, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, MaxOutputTokensEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_MAX_OUTPUT_TOKENS") != "1" {
		out = append(out, MaxOutputTokensEnv+"="+url)
	}
	return out
}

// TurnMaxOutputTokensRequest is the bridge body.
type TurnMaxOutputTokensRequest struct {
	ModelID               string          `json:"modelId"`
	HasProvider           bool            `json:"hasProvider"`
	ProviderType          *string         `json:"providerType"`
	EffectiveProviderType string          `json:"effectiveProviderType"`
	OverrideSet           bool            `json:"overrideSet"`
	CapsMaxOutputTokens   json.RawMessage `json:"capsMaxOutputTokens"`
}

// providersNeedingExplicitMaxTokens is PROVIDERS_NEEDING_EXPLICIT_MAX_TOKENS.
var providersNeedingExplicitMaxTokens = []string{"anthropic", "claude-subscription"}

type errMaxOutNode string

func (e errMaxOutNode) Error() string { return string(e) }

// ComputeMaxOutputTokens is computeTurnMaxOutputTokens: the value (nil =
// undefined) and whether it was set explicitly.
func ComputeMaxOutputTokens(req *TurnMaxOutputTokensRequest) (*float64, bool, error) {
	var caps *float64
	if raw := strings.TrimSpace(string(req.CapsMaxOutputTokens)); raw != "" {
		var f float64
		if raw == "null" {
			return nil, false, errMaxOutNode("turnmaxout: capability is null")
		}
		if err := json.Unmarshal(req.CapsMaxOutputTokens, &f); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, false, errMaxOutNode("turnmaxout: capability is not a finite number")
		}
		caps = &f
	}
	explicit := req.OverrideSet
	if req.HasProvider {
		for _, p := range providersNeedingExplicitMaxTokens {
			if req.EffectiveProviderType == p {
				explicit = true
			}
		}
	}
	var out *float64
	if explicit {
		out = caps
	}
	// opencode copilot.ts chat.params: no maxOutputTokens for Copilot GPT models.
	if req.ProviderType != nil && *req.ProviderType == "copilot" && strings.Contains(req.ModelID, "gpt") {
		out = nil
	}
	return out, explicit, nil
}

// ServeMaxOutputTokens is the bridge.
func ServeMaxOutputTokens(w http.ResponseWriter, r *http.Request) {
	var req TurnMaxOutputTokensRequest
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err == nil {
		err = json.Unmarshal(raw, &req)
	}
	if err != nil {
		http.Error(w, `{"error":"bad turn max output tokens request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	n, explicit, err := ComputeMaxOutputTokens(&req)
	var body *jsjson.Object
	if err != nil {
		body = jsjson.Obj("fallback", err.Error())
	} else {
		var v any
		if n != nil {
			v = *n
		}
		body = jsjson.Obj("result", jsjson.Obj("maxOutputTokens", v, "explicit", explicit))
	}
	b, err := jsjson.Marshal(body)
	if err != nil {
		b, _ = jsjson.Marshal(jsjson.Obj("fallback", "turnmaxout: encode"))
	}
	_, _ = w.Write(b)
}
