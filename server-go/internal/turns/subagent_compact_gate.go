package turns

// G3c: a Go-driven subagent's compaction trigger in Go. createSubagentCompactionStep
// (subagentCompaction.ts) checks on every step after the first whether the
// next request would cross the auto-compact threshold, and only then
// compacts. That check is arithmetic over what Go has — the last step's
// usage and tool results, or the heuristic estimate of the step's
// messages, plus the fixed overhead run-setup measured (the system
// prompt's and the tool definitions' tokens) — so Go makes it and asks
// Node's step (call "compact") only when a compact is due, or too near
// the trigger to be sure (localGateMargin), or the messages hold a value
// Go cannot price as Node would.
//
// Node sends the gate in run-setup's request (compactGate) unless
// ALMA_NODE_GEN_TASK_RUNTIME=1 (or _OWNER / _REGISTRY); without it every
// step asks Node, as before.

import (
	"encoding/json"
	"log"
	"math"
	"strconv"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// subagentCompactGate is run-setup's compactGate: the compaction step's
// config.
type subagentCompactGate struct {
	ContextWindow float64  `json:"contextWindow"`
	OutputLimit   *float64 `json:"outputLimit"`
	Threshold     float64  `json:"threshold"`
	// Overhead is estimateTokensFromText(systemPrompt) + toolDefinitionTokens.
	Overhead float64 `json:"overhead"`
	// KeepRecent is the settings' keepRecentMessages (absent: Node decides
	// whether a due compact has anything to compact).
	KeepRecent *float64 `json:"keepRecent"`
}

// gateNum is a JS number's String() for the integers these logs print.
func gateNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// subagentCompactDue is the compaction step's decision up to its first
// `return undefined`: false when Go knows Node's step would not compact
// (and has logged the line Node's would have); true asks Node.
func subagentCompactDue(label string, g *subagentCompactGate, o ai.PrepareStepOptions) bool {
	if g == nil || g.ContextWindow <= 0 || math.IsNaN(g.ContextWindow) {
		return true
	}
	th := g.Threshold
	if th == 0 || math.IsNaN(th) {
		th = 80 // thresholdPercent || 80
	}
	gate := &compactGate{contextWindow: g.ContextWindow, threshold: th, outputLimit: g.OutputLimit, wireSafe: true}
	var usage ai.Usage
	tools := []ai.ModelMessage{}
	if n := len(o.Steps); n > 0 {
		ls := o.Steps[n-1]
		usage = ls.Usage
		for _, m := range ls.Response.Messages {
			if m.Role == "tool" {
				tools = append(tools, m)
			}
		}
	}
	v, ok := gate.decideFull(usage, tools, o.Messages, g.Overhead)
	if !ok || v.compact || v.current >= v.trigger*localGateMargin {
		return true
	}
	if v.known {
		log.Printf("[Agent:AutoCompact %s] Step %d: previous request measured %s tokens (in=%s, cacheRead=%s, out=%s) of %s",
			label, o.StepNumber, gateNum(v.measured), gateNum(v.in), gateNum(v.cacheRead), gateNum(v.out), gateNum(g.ContextWindow))
	}
	log.Printf("[task-run] subagent %s step %d: under the compaction trigger, decided in Go", label, o.StepNumber)
	return false
}

// subagentNothingToCompact is the compaction step past its trigger, up to
// compactModelMessages' null: when a compact is due and the split keeps
// every message (keepStart <= 0, typically a run still inside its first
// turn), Node's step only logs "nothing to compact" and sends the messages
// as they are. Go logs the same lines and skips the call; true means the
// step goes out uncompacted. Anything else (a real compact, an estimate Go
// cannot make) asks Node, whose step writes the summary.
func subagentNothingToCompact(label string, g *subagentCompactGate, o ai.PrepareStepOptions) bool {
	if g == nil || g.KeepRecent == nil || g.ContextWindow <= 0 || math.IsNaN(g.ContextWindow) || math.IsNaN(*g.KeepRecent) {
		return false
	}
	th := g.Threshold
	if th == 0 || math.IsNaN(th) {
		th = 80
	}
	gate := &compactGate{contextWindow: g.ContextWindow, threshold: th, outputLimit: g.OutputLimit, wireSafe: true}
	var usage ai.Usage
	tools := []ai.ModelMessage{}
	if n := len(o.Steps); n > 0 {
		ls := o.Steps[n-1]
		usage = ls.Usage
		for _, m := range ls.Response.Messages {
			if m.Role == "tool" {
				tools = append(tools, m)
			}
		}
	}
	v, ok := gate.decideFull(usage, tools, o.Messages, g.Overhead)
	if !ok || !v.compact {
		return false
	}
	raw, err := json.Marshal(o.Messages)
	if err != nil {
		return false
	}
	parsed, err := jsonx.Parse(raw)
	if err != nil {
		return false
	}
	all, ok := parsed.([]any)
	if !ok {
		return false
	}
	tokens := make([]int, len(all))
	sum := 0
	for i, m := range all {
		t, err := estimateModelMessageTokens(m, true)
		if err != nil {
			return false
		}
		tokens[i], sum = t, sum+t
	}
	keep := *g.KeepRecent // Math.max(config.keepRecentMessages || 4, 2)
	if keep == 0 {
		keep = 4
	}
	keep = math.Max(keep, 2)
	keepStart, _, err := compactSplit(all, tokens, keep, compactionTargetTokenLimit(g.ContextWindow, g.Overhead, 1), nil, nil)
	if err != nil || keepStart > 0 {
		return false
	}
	heuristic := float64(sum) + g.Overhead + 50
	previous := 0.0
	if v.known {
		previous = v.measured
		log.Printf("[Agent:AutoCompact %s] Step %d: previous request measured %s tokens (in=%s, cacheRead=%s, out=%s) of %s",
			label, o.StepNumber, gateNum(v.measured), gateNum(v.in), gateNum(v.cacheRead), gateNum(v.out), gateNum(g.ContextWindow))
	}
	log.Printf("[Agent:AutoCompact %s] Step %d: current=%s (heuristic %s), previous=%s, trigger=%s, contextWindow=%s; compacting %d messages...",
		label, o.StepNumber, gateNum(v.current), gateNum(heuristic), gateNum(previous), gateNum(v.trigger), gateNum(g.ContextWindow), len(all))
	log.Printf("[Agent:AutoCompact %s] Step %d: nothing to compact", label, o.StepNumber)
	return true
}
