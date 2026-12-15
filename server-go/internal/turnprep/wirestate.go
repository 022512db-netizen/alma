package turnprep

// G7 4.3 step 3, part 1: the presend fields Go borrowed from Node's wire,
// built in Go, each group shadowed (the whole wire is compared, as before)
// and behind its own kill switch (ALMA_NODE_GEN_OWNER and
// ALMA_NODE_GEN_REGISTRY imply each):
//
//   - ALMA_NODE_GEN_TOOL_TOKENS: decide.toolDefinitionTokens (and so
//     fixedOverheadTokens) is estimateTokensFromText(JSON.stringify(the
//     active selectedTools)), priced from Go's table (PriceTools) over the
//     turn's tools and initialActiveTools; the same numbers give
//     compactOverhead's systemPromptTokens and remembered (checkOverhead).
//   - ALMA_NODE_GEN_WIRE_RATIO: decide.wireRatio is wireRatioFor(threadId):
//     Go's own copy of Node's threadWireRatio map (RecordPresendState, fed by
//     every pre-send decision Node applies: compact-decide's answers and the
//     state Go's runner hands back), else the row's metadata.wireTokenRatio
//     when > 1, else 1.
//   - ALMA_NODE_GEN_PRESEND_LEFTOVERS: decide.thrash (the same copy of
//     compactionThrashState: Node only ever sets 'suspended' or deletes) and
//     the summary block (goPresendSpec: {providerId, modelId, provider:
//     publicProviderConfig(row), ...goSubagentModelFlags}); an aihubmix
//     summary model stays Node's (its Responses lookup is Node's cache).
//
// A field Go cannot build stays borrowed and is logged
// "[GoPrepare] thread …: presend borrows <field> (<why>)".

import (
	"bytes"
	"math"
	"os"
	"strings"
	"sync"
	"unicode"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// genKilled reports whether a G7 group's kill switch (or OWNER / REGISTRY) is on.
func genKilled(k string) bool {
	return os.Getenv(k) == "1" || os.Getenv("ALMA_NODE_GEN_OWNER") == "1" || os.Getenv("ALMA_NODE_GEN_REGISTRY") == "1"
}

type wireState struct {
	ratio       float64
	hasRatio    bool
	thrash      string  // "", "verify", or "suspended"
	suspendedAt float64 // token baseline when thrash == "suspended" (> 0 when known)
}

var wireStates = struct {
	sync.Mutex
	m map[string]wireState
}{m: map[string]wireState{}}

// RecordPresendState applies a pre-send decision to Go's copy of Node's
// per-thread state, as presendCompaction / applyPresendFromGo do:
// rememberWireRatio keeps the ratio rounded to hundredths; thrash
// "verify" or "suspended" sets the phase, "delete" clears it.
func RecordPresendState(threadID string, ratio float64, remember bool, thrash string) {
	RecordPresendStateWithBaseline(threadID, ratio, remember, thrash, 0)
}

// RecordPresendStateWithBaseline extends RecordPresendState with the token
// baseline at which thrash entered "suspended", so growth past that baseline
// can automatically re-arm auto-compaction (Discord: Fragile Heart).
func RecordPresendStateWithBaseline(threadID string, ratio float64, remember bool, thrash string, suspendedAt float64) {
	if threadID == "" {
		return
	}
	wireStates.Lock()
	defer wireStates.Unlock()
	s := wireStates.m[threadID]
	if remember {
		s.ratio, s.hasRatio = math.Round(ratio*100)/100, true
	}
	switch thrash {
	case "verify":
		s.thrash = "verify"
		s.suspendedAt = 0
	case "suspended":
		s.thrash = "suspended"
		if !math.IsNaN(suspendedAt) && !math.IsInf(suspendedAt, 0) && suspendedAt > 0 {
			s.suspendedAt = suspendedAt
		} else {
			s.suspendedAt = 0
		}
	case "delete":
		s.thrash = ""
		s.suspendedAt = 0
	}
	wireStates.m[threadID] = s
}

// WireRatioFor is wireRatioFor(threadId): the live ratio, else the row's
// stored one when a number > 1, else 1.
func WireRatioFor(threadID string, stored any) float64 {
	wireStates.Lock()
	s, ok := wireStates.m[threadID]
	wireStates.Unlock()
	if ok && s.hasRatio {
		return s.ratio
	}
	if f, ok := stored.(float64); ok && f > 1 {
		return f
	}
	return 1
}

// ThrashFor is compactionThrashState.get(threadId)?.phase ?? null.
func ThrashFor(threadID string) any {
	wireStates.Lock()
	defer wireStates.Unlock()
	if s := wireStates.m[threadID].thrash; s != "" {
		return s
	}
	return nil
}

// ThrashSuspendedAtFor returns the token baseline recorded when thrash entered
// "suspended" (0 if not suspended or no baseline was recorded).
func ThrashSuspendedAtFor(threadID string) float64 {
	wireStates.Lock()
	defer wireStates.Unlock()
	s := wireStates.m[threadID]
	if s.thrash == "suspended" && s.suspendedAt > 0 {
		return s.suspendedAt
	}
	return 0
}

// ModelTokenizerFamily classifies a model string into a coarse tokenizer
// family so switching e.g. Gemini -> Claude does not trust the old family's
// stored token count or wire/estimate ratio (Discord: iamguantik).
func ModelTokenizerFamily(model string) string {
	s := strings.TrimSpace(model)
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "claude"):
		return "claude"
	case strings.Contains(s, "gemini"):
		return "gemini"
	case strings.Contains(s, "deepseek"):
		return "deepseek"
	case strings.Contains(s, "qwen"):
		return "qwen"
	case strings.Contains(s, "glm"):
		return "glm"
	case strings.Contains(s, "gpt-") || strings.Contains(s, "codex") ||
		strings.HasPrefix(s, "o1") || strings.HasPrefix(s, "o3") || strings.HasPrefix(s, "o4"):
		return "openai"
	default:
		return ""
	}
}

// CrossModelFamily reports whether prevModel and nextModel belong to two
// distinct known tokenizer families.
func CrossModelFamily(prevModel, nextModel string) bool {
	pf, nf := ModelTokenizerFamily(prevModel), ModelTokenizerFamily(nextModel)
	return pf != "" && nf != "" && pf != nf
}

// resetWireStates is for tests.
func resetWireStates() { ForgetWireStates() }

// ForgetWireStates drops Go's copy when Node's bridge goes down: a Node
// that comes back has empty maps, so Go's copy would be stale.
func ForgetWireStates() {
	wireStates.Lock()
	wireStates.m = map[string]wireState{}
	wireStates.Unlock()
}

// seedWireState fills Go's copy for a thread it has no entry for from
// Node's (ratio, thrash) when they differ from what an empty copy gives:
// after a Go-only restart Node still holds the ratios and phases of the
// turns before it, which Go's memory-only copy lost. It reports whether
// it seeded; a thread Go already has an entry for is never seeded, so
// from the second compare on Go's copy is checked strictly.
func seedWireState(threadID string, stored, nodeRatio, nodeThrash any, nodeSuspendedAt ...any) bool {
	wireStates.Lock()
	defer wireStates.Unlock()
	if _, ok := wireStates.m[threadID]; ok || threadID == "" {
		return false
	}
	var s wireState
	seeded := false
	empty := 1.0
	if f, ok := stored.(float64); ok && f > 1 {
		empty = f
	}
	if f, ok := nodeRatio.(float64); ok && f != empty {
		s.ratio, s.hasRatio, seeded = f, true, true
	}
	if ph, ok := nodeThrash.(string); ok && (ph == "suspended" || ph == "verify") {
		s.thrash, seeded = ph, true
		if ph == "suspended" && len(nodeSuspendedAt) > 0 {
			if f, ok := nodeSuspendedAt[0].(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f > 0 {
				s.suspendedAt = f
			}
		}
	}
	wireStates.m[threadID] = s
	return seeded
}

// StoredWireRatio is a thread row's metadata.wireTokenRatio (nil when none).
func StoredWireRatio(thread *jsonx.Object) any {
	if thread == nil {
		return nil
	}
	md := thread.Val("metadata")
	if s, ok := md.(string); ok {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			return nil
		}
		md = v
	}
	o, ok := jsonx.AsObject(md)
	if !ok {
		return nil
	}
	return o.Val("wireTokenRatio")
}

// ToolDefinitionTokens is prepare's toolDefinitionTokens priced in Go: the
// turn's tools (their wire entries, in any order) filtered by
// initialActiveTools (nil: all), as estimateTokensFromText of their
// JSON.stringify. ok false with why when a tool cannot be priced.
func ToolDefinitionTokens(tools []nodebridge.TurnTool, active *[]string) (float64, string) {
	if len(tools) == 0 {
		return 0, "no tools"
	}
	entries, why := PriceTools(tools)
	if entries == nil {
		return 0, why
	}
	var in map[string]bool
	if active != nil {
		in = make(map[string]bool, len(*active))
		for _, n := range *active {
			in[n] = true
		}
	}
	units, cjk, n := 2, 0, 0 // the braces
	for _, e := range entries {
		if e.Units < 0 || (in != nil && !in[e.Name]) {
			continue
		}
		if n > 0 {
			units++ // the comma
		}
		units += e.Units
		cjk += e.CJK
		n++
	}
	return float64((cjk+1)/2 + (units-cjk+3)/4), ""
}

var providerPublicFields = []string{"id", "name", "type", "baseURL", "apiVersion", "isResponseAPI", "useMaxCompletionTokens", "apiFormat", "enabled"}

// PublicProviderConfig is go-turn-bridge.ts publicProviderConfig of a
// provider row (Drizzle's: every column present).
func PublicProviderConfig(row *jsonx.Object) *jsonx.Object {
	out := jsonx.NewObject()
	for _, k := range providerPublicFields {
		if v, ok := row.Get(k); ok {
			out.Set(k, v)
		}
	}
	h, _ := row.Val("customHeaders").(string)
	out.Set("hasCustomHeaders", jsTrim(h) != "")
	return out
}

// jsTrim is String.prototype.trim (white space, line terminators, BOM).
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) && r != 0x85 || r == 0xFEFF })
}

// PresendSummary is goPresendSpec's summary block for a database provider
// row: {providerId, modelId, provider, ...goSubagentModelFlags(type,
// modelId, false)}, or why Go leaves it Node's. aihubmixResponses is
// AIHubMix's catalog answer (G370); nil leaves an aihubmix model Node's.
func PresendSummary(providerID, modelID string, row *jsonx.Object, aihubmixResponses func(modelID string) bool) (*jsonx.Object, string) {
	if row == nil {
		return nil, "no provider row for the summary model"
	}
	pt, _ := row.Val("type").(string)
	if pt == "aihubmix" && aihubmixResponses == nil {
		return nil, "aihubmix summary model (the Responses lookup is Node's)"
	}
	o := jsonx.NewObject()
	o.Set("providerId", providerID)
	o.Set("modelId", modelID)
	o.Set("provider", PublicProviderConfig(row))
	if pt == "aihubmix" && aihubmixResponses(modelID) {
		o.Set("aihubmixResponses", true) // not preferred: no aihubmixNoOutput128k
	}
	return o, "" // google and custom: no flags when not preferred; others none
}

// checkOverhead (ALMA_NODE_GEN_TOOL_TOKENS) compares compactOverhead's
// systemPromptTokens and remembered (prepare's fixedOverheadTokens:
// estimateTokensFromText(systemPrompt) + toolDefinitionTokens) with Go's,
// and adopts them when they agree. The system prompt is the composed head:
// with the tail Node's, prepared.systemPrompt carries the tail as well.
func checkOverhead(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "overhead totals"}
	tdt, why := goToolDefinitionTokens(q, p)
	switch {
	case why != "":
		o.Why = why
		return o
	case q.HeadWhy != "" || q.Head == nil:
		o.Why = "head not composed"
		return o
	case p.SystemTailInGo == nil:
		o.Why = "system tail is Node's"
		return o
	}
	sys := float64(acpsession.EstimateTokens(q.Head.SystemPrompt))
	rem := sys + tdt
	totals := func(sys float64, rem *float64) []byte {
		t := jsonx.NewObject()
		t.Set("systemPromptTokens", sys)
		if rem == nil {
			t.Set("remembered", nil)
		} else {
			t.Set("remembered", *rem)
		}
		return jsonx.Marshal(t)
	}
	a, b := totals(sys, &rem), totals(p.CompactOverhead.SystemPromptTokens, p.CompactOverhead.Remembered)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.CompactOverhead.SystemPromptTokens, p.CompactOverhead.Remembered = sys, &rem // adopted
	return o
}
