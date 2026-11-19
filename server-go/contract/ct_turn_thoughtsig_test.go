//go:build contract

package contract

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnthoughtsig): a Gemini image-output turn's dummy thought
// signatures (Go's injectThoughtSignaturesForGemini in go mode,
// prepareTurnRequest's in node mode). Each leg imports a short history (a
// user text + image, an assistant text) and runs one turn; the golden is
// every part of the request's contents with its keys and thoughtSignature.
// The text-only leg is the control (no signatures).
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnThoughtSignatures sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnThoughtSignatures sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_THOUGHT_SIGNATURES=1 CT_RUN=TestTurnThoughtSignatures sh server-go/scripts/contract.sh go
func TestTurnThoughtSignatures(t *testing.T) {
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	inGo := os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_NODE_TURN_THOUGHT_SIGNATURES") != "1"
	injectedInGo := func() int {
		return strings.Count(b24Log(t), "[ThoughtSignature] Injected dummy thought signatures for Gemini image generation model: gemini-ct-image (Go)")
	}
	c := newClient(t)
	llm := ctLLM(t)
	var lines []string
	for _, leg := range []struct {
		label, model string
		image        bool
	}{
		{"image", "gemini-ct-image", true},
		{"text", "gemini-ct-text", false},
	} {
		model := b6Provider(t, c, "google", llm.URL+"/v1beta", leg.model, nil)
		pid := strings.SplitN(model, ":", 2)[0]
		c.put("/api/providers/"+esc(pid)+"/models", map[string]any{"models": []string{leg.model}, "availableModels": []any{
			map[string]any{"id": leg.model, "capabilityOverrides": map[string]any{"functionCalling": true, "imageOutput": leg.image}},
		}}).Want(200)
		tag := uniq("ct-tts")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := uniq("ct-tts-thread")
		msgs := []any{
			mcMsg(tid+"-u1", "", "user", mcText("draw a dot"),
				map[string]any{"type": "file", "mediaType": "image/png", "filename": "dot.png", "url": "data:image/png;base64," + png}),
			mcMsg(tid+"-a1", tid+"-u1", "assistant", map[string]any{"type": "step-start"}, mcText("Here it is.")),
		}
		for i, m := range msgs {
			m.(map[string]any)["_createdAt"] = fmt.Sprintf("2026-01-02T03:04:%02d.000Z", i)
		}
		mcImportThread(t, c, map[string]any{"id": tid, "model": model, "messages": msgs})
		c.get("/api/threads/" + esc(tid)).Want(200) // lays the activePath down
		before := injectedInGo()
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "again "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: did not complete; types %v", leg.label, evTypes(evs))
		}
		if got := injectedInGo() - before; leg.image && inGo && got == 0 {
			t.Fatalf("%s: Go did not inject the signatures (no [ThoughtSignature] ... (Go) line)", leg.label)
		} else if (!leg.image || !inGo) && got != 0 {
			t.Fatalf("%s: Go injected signatures", leg.label)
		}
		var req *mockllm.Request
		reqs := llm.RequestsOf(mockllm.KindGoogle)
		for i := range reqs {
			r := &reqs[i]
			if r.IsGeneration() && strings.Contains(r.LastUserText(), "again "+tag) {
				n, _ := r.JSON["contents"].([]any)
				if req == nil || len(n) > len(req.JSON["contents"].([]any)) {
					req = r
				}
			}
		}
		if req == nil {
			t.Fatalf("%s: no google request", leg.label)
		}
		contents, _ := req.JSON["contents"].([]any)
		var parts []string
		for i, ct := range contents {
			cm, _ := ct.(map[string]any)
			ps, _ := cm["parts"].([]any)
			for j, p := range ps {
				pm, _ := p.(map[string]any)
				var keys []string
				for k := range pm {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				sig, _ := pm["thoughtSignature"].(string)
				parts = append(parts, fmt.Sprintf("%d.%d:%v:%s:%s", i, j, cm["role"], strings.Join(keys, ","), sig))
			}
		}
		lines = append(lines, fmt.Sprintf("%s %s", leg.label, strings.Join(parts, " ")))
	}
	goldenCompare(t, "turn-thoughtsig.golden.txt", lines)
}
