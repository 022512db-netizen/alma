package turns

// go-bridge(turnaimodel): a Go-driven turn's AI model instance is resolved
// here only (dbModel, which the runner built anyway) instead of also in
// prepareTurnRequest (server.ts getAIModel, from Node 760af9375). With
// ALMA_GO_TURN_AI_MODEL=1 in Node's env (unless ALMA_NODE_TURN_AI_MODEL=1) a
// goDriven prepare for a database provider of a type Go streams skips
// getAIModel and sends aiModelInGo; the model context it registers for the
// Task tool builds Node's model on first use. The runner then works out what
// prepare derived from the model — the wire-safe binary compaction estimate
// (sendsNativeToolResultImages) — and prints getAIModel's log lines. A
// prepare Node ends up streaming builds the model at streamTurn's start.

import (
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

const AIModelEnv = "ALMA_GO_TURN_AI_MODEL"

// AIModelChildEnv tells the Node child Go resolves a Go-driven turn's model;
// ALMA_NODE_TURN_AI_MODEL=1 keeps getAIModel in Node's prepare.
func AIModelChildEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, AIModelEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_AI_MODEL") != "1" {
		out = append(out, AIModelEnv+"=1")
	}
	return out
}

// sendsNativeToolResultImages is context-compactor.ts's: whether the SDK
// converter behind a model (its provider id) sends tool-result media as
// native blocks, so prepare's useWireSafeBinaryCompactionEstimate is its
// negation.
func sendsNativeToolResultImages(providerID string) bool {
	return strings.HasSuffix(providerID, ".responses") ||
		strings.HasPrefix(providerID, "anthropic") ||
		strings.HasPrefix(providerID, "google.") ||
		strings.HasPrefix(providerID, "vertex.") ||
		strings.HasPrefix(providerID, "amazon-bedrock")
}

// getAIModelLogLines are the lines server.ts getAIModel prints while it
// builds a turn's model of these types (its baseURL as Node's provider row
// has it, or the type's default).
func getAIModelLogLines(p *nodebridge.TurnPrepareResponse) []string {
	if p.Provider == nil {
		return nil
	}
	pr, id := p.Provider, p.ModelID
	base := func(def string) string {
		if pr.BaseURL != "" {
			return pr.BaseURL
		}
		return def
	}
	switch pr.Type {
	case "openai":
		if strings.HasPrefix(strings.ToLower(id), "gpt-5") {
			return []string{"[openai] Using Responses API for model: " + id}
		}
	case "aihubmix":
		if (pr.IsResponseAPI != nil && *pr.IsResponseAPI) || p.AihubmixResponses {
			return []string{"[aihubmix] Using Responses API for model: " + id}
		}
	case "moonshot":
		return []string{"[Moonshot] Using baseURL: " + base("https://api.moonshot.cn/v1") + ", model: " + id}
	case "zai-coding-plan":
		return []string{"[Z.AI Coding Plan] Using baseURL: " + base("https://api.z.ai/api/coding/paas/v4") + ", model: " + id}
	case "kimi-coding-plan":
		return []string{"[Kimi Coding Plan] Using baseURL: " + base(kimiCodingPlanBaseURL) + ", model: " + id}
	}
	return nil
}

// adoptAIModel is what prepare derived from the model it no longer builds:
// the compaction estimate's wire-safe flag, and getAIModel's log lines.
func adoptAIModel(p *nodebridge.TurnPrepareResponse, providerID string) {
	p.UseWireSafeBinaryCompactionEstimate = !sendsNativeToolResultImages(providerID)
	for _, l := range getAIModelLogLines(p) {
		log.Print(l)
	}
	log.Printf("[turnaimodel] resolved the turn's model in Go: %s (wire-safe estimate %t)", providerID, p.UseWireSafeBinaryCompactionEstimate)
}
