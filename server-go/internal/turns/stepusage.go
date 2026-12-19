package turns

import (
	"math"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// stepContextUsage is the context_usage_update a finished step's own usage
// tells, measured as the turn-end one is (computeTotalContextTokens against
// the turn's window). The gauge used to learn the context only when the turn
// ended, so through an agent turn of dozens of tool calls it stayed on the
// estimate it had before the turn (Discord: tangcuyu, 607 tokens and 0%
// after 70 tool calls). ok is false when the step reported no input count
// or the window is unknown.
func stepContextUsage(threadID string, u ai.Usage, window *float64) (any, bool) {
	if threadID == "" || window == nil || *window <= 0 || u.InputTokens == nil || *u.InputTokens <= 0 {
		return nil, false
	}
	out, cache := 0, 0
	if u.OutputTokens != nil {
		out = *u.OutputTokens
	}
	if u.InputTokenDetails.CacheReadTokens != nil {
		cache = *u.InputTokenDetails.CacheReadTokens
	}
	total := computeTotalContextTokens(float64(*u.InputTokens), float64(out), float64(cache))
	percent := math.Round(total / *window * 100 * 10) / 10
	return jsjson.Obj("threadId", threadID, "usagePercent", percent, "totalTokens", total, "contextWindow", *window), true
}

// pendingContextUsage is the context_usage_update sent as a mid-turn
// compaction starts. The gauge keeps the provider's measured size of the
// previous request (measured); what that step's tool results add is only
// Alma's character estimate, so it goes out on its own as pendingTokens and
// the popover says that adding it crosses the line. Folding the estimate
// into the number made the gauge leap from 80% to 136% as compaction began
// (Discord: tangcuyu) — Codex and pi show the measured size only, too.
// Without a measured size (the provider reported no usage) the estimate is
// all there is, as in GET context-usage. ok is false without a window or a
// size.
func pendingContextUsage(threadID string, measured, current, window float64) (any, bool) {
	if measured <= 0 {
		measured = current
	}
	if threadID == "" || window <= 0 || measured <= 0 {
		return nil, false
	}
	percent := math.Round(measured/window*100*10) / 10
	pending := math.Max(0, math.Round(current-measured))
	return jsjson.Obj("threadId", threadID, "usagePercent", percent, "totalTokens", measured, "contextWindow", window, "pendingTokens", pending), true
}

// emptyStep: a step that answered nothing (no text, reasoning, tool call or
// file). The turn retries it or gives up on it, and the reply is never
// saved, so its usage is not the thread's context: the gauge keeps what it
// had, as Node's (which has no per-step gauge) does then.
func emptyStep(s *ai.StepResult) bool {
	return strings.TrimSpace(s.Text()) == "" && strings.TrimSpace(s.ReasoningText()) == "" &&
		len(s.ToolCalls()) == 0 && len(s.Files()) == 0
}
