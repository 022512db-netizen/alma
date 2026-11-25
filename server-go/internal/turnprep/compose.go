package turnprep

// G7 (d) step 1: the turn_run composed in Go. Compose fills a whole
// nodebridge.TurnPrepareResponse from Go's build of the send (q) alone,
// with no value read from Node's; CheckCompose shadows it key by key
// against the turn_run Node sent:
//
//	[GoCompose] mismatch <key>, thread …: <first difference>
//	[GoCompose] thread …: not composed <key> (<why>)
//	[GoCompose] thread …: <n> keys agree, <m> not composed, <k> mismatches
//
// Only once every key a turn carries is Go's may an idle Go run it without
// Node (later steps). ALMA_NODE_GEN_COMPOSE=1 (OWNER, REGISTRY) turns the
// shadow off.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

// ComposeEnabled reports whether Go composes (and shadows) the turn_run.
func ComposeEnabled() bool {
	return Enabled() && !genKilled("ALMA_NODE_GEN_COMPOSE")
}

// composeSkip are the keys never compared: clocks Go's runner stamps itself
// (stampGenerationRequested) and the prepare handshake with Node.
var composeSkip = map[string]bool{
	"generationRequestedAtMs": true,
	"goPrepare":               true,
}

// composeGated are keys Node sends only when its gate hands the part to Go
// (a kill switch keeps it Node's): absent from Node's turn_run, Go's is
// not compared.
var composeGated = map[string]bool{
	"maxOutputTokensInGo":   true,
	"providerOptionsInGo":   true,
	"historyInGo":           true,
	"systemTailInGo":        true,
	"attemptCompletionInGo": true,
	"presendInGo":           true,
	"turnContexts":          true,
	"mcpDirect":             true,
	"nativeTools":           true,
	"finalizeWindow":        true,
	"compactOverhead":       true,
}

// Composed is Go's turn_run and, for each key it leaves out, why.
type Composed struct {
	P *nodebridge.TurnPrepareResponse
	// Owned are the JSON keys Go composed (a zero value omitted included).
	Owned map[string]bool
	// Not is why a key is not composed.
	Not map[string]string
}

func (c *Composed) own(keys ...string) {
	for _, k := range keys {
		c.Owned[k] = true
		delete(c.Not, k)
	}
}

func (c *Composed) not(why string, keys ...string) {
	for _, k := range keys {
		if !c.Owned[k] {
			c.Not[k] = why
		}
	}
}

// Compose builds the turn_run of q's send in Go.
func Compose(q *Request) *Composed {
	p := &nodebridge.TurnPrepareResponse{Kind: "go", GoPrepare: &nodebridge.TurnGoPrepare{}}
	c := &Composed{P: p, Owned: map[string]bool{"kind": true}, Not: map[string]string{}}
	if q == nil {
		return c
	}
	composeLifecycle(q, c)
	composeBeginStream(q, c)
	composeModelWire(q, c)
	composeSelections(q, c)
	composeStream(q, c)
	composeCompaction(q, c)
	composeVision(q, c)
	composeSummary(q, c)
	composeHead(q, c)
	composeGated2(q, c)
	composeTools(q, c)
	composeFlags(q, c)
	composeProviderOptions(q, c)
	return c
}

func composeLifecycle(q *Request, c *Composed) {
	p := c.P
	keys := []string{"threadId", "turnId", "savedUserMessageId", "workspacePath", "workspaceHostId", "bgResume",
		"touchPush", "lazyContexts", "genFrames", "genDelete", "finishPush", "rowPush", "retryPush"}
	switch {
	case genKilled("ALMA_NODE_GEN_LIFECYCLE"):
		c.not("ALMA_NODE_GEN_LIFECYCLE", keys...)
		return
	case !q.RetryKnown:
		c.not("no history section", keys...)
		return
	}
	g, borrows := GoLifecycle(q, jsonx.NewObject())
	p.ThreadID, _ = g.Val("threadId").(string)
	p.TurnID, _ = g.Val("turnId").(string)
	p.SavedUserMessageID = optStr(g.Val("savedUserMessageId"))
	p.WorkspacePath = optStr(g.Val("workspacePath"))
	p.WorkspaceHostID = optStr(g.Val("workspaceHostId"))
	p.BgResume = g.Val("bgResume") == true
	p.TouchPush, p.LazyContexts, p.GenFrames, p.GenDelete = true, true, true, true
	p.FinishPush, p.RowPush, p.RetryPush = true, true, true
	c.own(keys...)
	for _, b := range borrows {
		for _, k := range strings.Split(b.field, ", ") {
			if c.Owned[k] {
				c.Owned[k] = false
			}
			c.Not[k] = b.why
		}
	}
	if su := q.SavedUser; su != nil && su.TurnStartedAtMs != 0 {
		p.TurnStartedAtMs = float64(su.TurnStartedAtMs)
		c.own("turnStartedAtMs")
	}
}

func composeBeginStream(q *Request, c *Composed) {
	p := c.P
	keys := []string{"uiMessageId", "messageStorageId", "traceByGo", "retryReplacementStorageId"}
	switch {
	case q.UIMessageID == "":
		c.not("no stream minted", keys...)
		return
	case !q.RetryKnown:
		c.not("no history section", keys...)
		return
	}
	p.UIMessageID = q.UIMessageID
	p.MessageStorageID = q.ThreadID + "--" + q.UIMessageID
	p.TraceByGo = q.TraceByGo
	if q.RetryOf != "" {
		s := p.MessageStorageID
		p.RetryReplacementStorageID = &s
	}
	c.own(keys...)
}

func composeModelWire(q *Request, c *Composed) {
	p := c.P
	keys := []string{"providerId", "modelId", "provider", "effectiveProviderType", "hasCalledOtherToolsInSession", "disableParallelToolCalls"}
	if genKilled("ALMA_NODE_GEN_MODEL_WIRE") {
		c.not("ALMA_NODE_GEN_MODEL_WIRE", keys...)
		return
	}
	in := q.ModelWire
	if in != nil {
		x := *in
		x.Tools, x.ToolsKnown = len(q.Tools), q.ToolsWhy == "" && q.Tools != nil
		in = &x
	}
	g, borrows, why := GoModelWire(in, jsonx.NewObject())
	if g == nil {
		c.not(why, keys...)
		return
	}
	p.ProviderID, _ = g.Val("providerId").(string)
	p.ModelID, _ = g.Val("modelId").(string)
	var tp nodebridge.TurnProvider
	if json.Unmarshal(jsonx.Marshal(g.Val("provider")), &tp) == nil {
		p.Provider = &tp
	}
	p.EffectiveProviderType, _ = g.Val("effectiveProviderType").(string)
	p.HasCalledOtherToolsInSession = g.Val("hasCalledOtherToolsInSession") == true
	p.DisableParallelToolCalls = g.Val("disableParallelToolCalls") == true
	c.own(keys...)
	for _, b := range borrows {
		c.Owned[b.field] = false
		c.Not[b.field] = b.why
	}
}

func composeSelections(q *Request, c *Composed) {
	p := c.P
	// Tools picked by hand: gateChosenTools after the keys (turn-tool-set.ts)
	// narrows the active list and the effective keys to its catalog.
	chosenWhy := ""
	var gated, gatedActive []string
	if g := q.Chosen; g != nil {
		switch {
		case q.Provider == nil:
			chosenWhy = orWhy(q.ProviderWhy, "no provider (an ACP turn skips gateChosenTools)")
		case q.Provider.Val("type") == "acp":
			chosenWhy = "an ACP turn's tool keys are Node's"
		case q.Artifacts == nil:
			chosenWhy = "no thread row (gateChosenTools' artifacts)"
		case q.ActiveTools != nil:
			gated, gatedActive = turntools.GateChosenTools(g.Catalog, q.ActiveTools, g.ToolKeys, g.SkillRequired, *q.Artifacts)
		}
	}
	switch {
	case q.KeysWhy != "" || q.Keys == nil:
		c.not(orWhy(q.KeysWhy, "no turn_tools"), "effectiveToolKeys")
	case q.ActiveToolsWhy != "":
		c.not(q.ActiveToolsWhy, "effectiveToolKeys")
	case chosenWhy != "":
		c.not(chosenWhy, "effectiveToolKeys")
	default:
		p.EffectiveToolKeys = []string{}
		for _, k := range q.Keys {
			if gated == nil || slices.Contains(gated, k) { // no initialActiveTools: no gate
				p.EffectiveToolKeys = append(p.EffectiveToolKeys, k)
			}
		}
		c.own("effectiveToolKeys")
	}
	switch {
	case q.KeysWhy != "" || q.Keys == nil:
		c.not(orWhy(q.KeysWhy, "no turn_tools"), "initialActiveTools")
	case q.ActiveToolsWhy != "":
		c.not(q.ActiveToolsWhy, "initialActiveTools")
	case chosenWhy != "":
		c.not(chosenWhy, "initialActiveTools")
	case q.ActiveTools == nil:
		c.not("the PM-011 guard is Node's", "initialActiveTools")
	case q.Attempt == nil:
		c.not("no attempt section", "initialActiveTools")
	case composeMayAddAttemptCompletion(q.Attempt):
		c.not("a Gemini text model's AttemptCompletion is Node's", "initialActiveTools")
	default:
		l := append([]string{}, q.ActiveTools...)
		if q.Chosen != nil {
			l = gatedActive
		}
		p.InitialActiveTools = &l
		c.own("initialActiveTools")
	}
	if q.SkillsWhy != "" || q.SkillIDs == nil {
		c.not(orWhy(q.SkillsWhy, "no skills section"), "effectiveSkillIds")
	} else {
		p.EffectiveSkillIDs = append([]string{}, q.SkillIDs...)
		c.own("effectiveSkillIds")
	}
	if q.MemoriesWhy != "" || q.Memories == nil {
		c.not(orWhy(q.MemoriesWhy, "memory retrieval not asked of Go"), "usedMemories")
	} else {
		p.UsedMemories = jsonx.Marshal(q.Memories)
		c.own("usedMemories")
	}
}

func composeStream(q *Request, c *Composed) {
	p := c.P
	keys := []string{"modelSupportsReasoning", "modelServiceTiers", "streamTimeoutMs", "toolTimeoutMs", "chattyTimeoutMs", "requestHeaders", "overflowDir"}
	if q.StreamWhy != "" || q.Stream == nil {
		c.not(orWhy(q.StreamWhy, "no history section"), keys...)
		return
	}
	p.ModelSupportsReasoning = q.Stream.Val("modelSupportsReasoning") == true
	if l, ok := stringList(q.Stream.Val("modelServiceTiers")); ok {
		p.ModelServiceTiers = l
	}
	p.StreamTimeoutMs = jsonx.ToNumber(q.Stream.Val("streamTimeoutMs"))
	p.ToolTimeoutMs = jsonx.ToNumber(q.Stream.Val("toolTimeoutMs"))
	if v, ok := q.Stream.Val("chattyTimeoutMs").(float64); ok {
		p.ChattyTimeoutMs = &v
	}
	if h, ok := jsonx.AsObject(q.Stream.Val("requestHeaders")); ok && h.Len() > 0 {
		p.RequestHeaders = map[string]string{}
		for _, k := range h.Keys() {
			s, _ := h.Val(k).(string)
			p.RequestHeaders[k] = s
		}
	}
	p.OverflowDir, _ = q.Stream.Val("overflowDir").(string)
	c.own(keys...)
	if q.MCPDirect != nil {
		m := *q.MCPDirect
		p.MCPDirect = &m
		c.own("mcpDirect")
	}
}

// composeVision is prepareTurnRequest's turnVisionInput: the model's
// merged vision capability. Node's imageRejectingModels (a model that
// refused images this session reads false) is filled by its image retry,
// which Go does not run yet: Go's turns never record one.
// composeSummary is hasSummaryModel (!!summaryAiModel) and
// compactSummaryInGo (go-turn-bridge.ts: the summary model is the turn's own
// database-provider model, and the turn is neither ACP nor a plugin's, which
// a database summary provider that is not "acp" already rules out).
func composeSummary(q *Request, c *Composed) {
	switch {
	case !q.SummaryRead:
		c.not("no history section", "hasSummaryModel", "compactSummaryInGo")
	case q.SummaryWhy != "":
		c.not(q.SummaryWhy, "hasSummaryModel", "compactSummaryInGo")
	default:
		c.P.HasSummaryModel = q.SummaryHas
		c.P.CompactSummaryInGo = q.SummaryHas && q.SummaryIsTurn
		c.own("hasSummaryModel", "compactSummaryInGo")
	}
}

func composeVision(q *Request, c *Composed) {
	switch {
	case !q.VisionRead:
		c.not("no history section", "turnVisionInput")
	case q.VisionWhy != "":
		c.not(q.VisionWhy, "turnVisionInput")
	default:
		if q.Vision != nil {
			v := *q.Vision
			c.P.TurnVisionInput = &v
		}
		c.own("turnVisionInput")
	}
}

func composeCompaction(q *Request, c *Composed) {
	p := c.P
	if q.Compact == nil {
		c.not("no history section", "autoCompactSettings", "contextWindow")
	} else {
		if q.Compact.SettingsWhy != "" {
			c.not(q.Compact.SettingsWhy, "autoCompactSettings")
		} else {
			p.AutoCompactSettings = jsonx.Marshal(q.Compact.Settings)
			c.own("autoCompactSettings")
		}
		if q.Compact.WindowWhy != "" {
			c.not(q.Compact.WindowWhy, "contextWindow")
		} else {
			if q.Compact.Window != nil {
				v := *q.Compact.Window
				p.ContextWindow = &v
			}
			c.own("contextWindow")
		}
	}
	if q.InsertWhy != "" || q.Insert == nil {
		c.not(orWhy(q.InsertWhy, "no thread read"), "insertOptions")
	} else {
		p.InsertOptions = jsonx.Marshal(q.Insert)
		c.own("insertOptions")
	}
}

func composeHead(q *Request, c *Composed) {
	p := c.P
	if q.HeadWhy != "" || q.Head == nil {
		c.not(orWhy(q.HeadWhy, "head not composed"), "systemPrompt")
		return
	}
	p.SystemPrompt = q.Head.SystemPrompt
	c.own("systemPrompt")
}

// composeGated2 is the parts Node hands Go by gate (composeGated).
func composeGated2(q *Request, c *Composed) {
	p := c.P
	if q.MaxOutWhy != "" || q.MaxOut == nil {
		c.not(orWhy(q.MaxOutWhy, "no history section"), "maxOutputTokensInGo")
	} else {
		p.MaxOutputTokensInGo = jsonx.Marshal(q.MaxOut)
		c.own("maxOutputTokensInGo")
	}
	if q.TailWhy != "" || q.Tail == nil {
		c.not(orWhy(q.TailWhy, "no history section"), "systemTailInGo")
	} else {
		t := *q.Tail
		p.SystemTailInGo = &t
		c.own("systemTailInGo")
	}
	if q.AttemptWhy != "" || q.Attempt == nil {
		c.not(orWhy(q.AttemptWhy, "no history section"), "attemptCompletionInGo")
	} else {
		p.AttemptCompletionInGo = jsonx.Marshal(q.Attempt)
		c.own("attemptCompletionInGo")
	}
	if w, why := buildContexts(q, p); w == nil {
		c.not(why, "turnContexts")
	} else {
		p.TurnContexts = w
		c.own("turnContexts")
	}
}

// composeTools is the tool list as Node's toolSchemas sends it for a turn
// whose tools are all catalog built-ins (each by its catalog key) and
// run_script (its recorded wire entry), with the native tags over Go's
// nativeTools config.
func composeTools(q *Request, c *Composed) {
	p := c.P
	switch {
	case q.ToolsWhy != "" || q.Tools == nil:
		c.not(orWhy(q.ToolsWhy, "no turn_tools"), "tools", "nativeTools")
		return
	case q.Native == nil && q.NativeWhy == "":
		c.not("no history section", "tools", "nativeTools")
		return
	}
	hashline := q.Native != nil && q.Native.Hashline
	tools := make([]nodebridge.TurnTool, 0, len(q.Tools))
	for i, n := range q.Tools {
		key := n
		if n == "Edit" && hashline {
			key = turntools.HashlineEditKey
		}
		if n == "run_script" {
			// injectPtcExecutor's tool, over the tools before it (its siblings).
			d, ok := turntools.RunScriptDef(q.Tools[:i])
			if !ok {
				c.not("run_script is not as recorded", "tools", "nativeTools")
				return
			}
			tools = append(tools, nodebridge.TurnTool{Name: n, Type: d.Type, Description: *d.Description, InputSchema: d.InputSchema})
			continue
		}
		if _, ok := turntools.Builtin(key); !ok {
			c.not(n+" is not a catalog built-in", "tools", "nativeTools")
			return
		}
		tools = append(tools, nodebridge.TurnTool{Name: n, Builtin: key})
	}
	if q.NativeWhy != "" {
		c.not(q.NativeWhy, "tools", "nativeTools")
		return
	}
	in := *q.Native
	in.Root, in.HostID = "", ""
	if p.WorkspacePath != nil {
		in.Root = *p.WorkspacePath
	}
	if p.WorkspaceHostID != nil {
		in.HostID = *p.WorkspaceHostID
	}
	if !c.Owned["workspacePath"] || !c.Owned["workspaceHostId"] {
		c.not("the workspace is Node's", "tools", "nativeTools")
		return
	}
	in.Catalog = append([]string{}, q.Tools...)
	cfg, _ := BuildNative(in, nil)
	// The blocks BuildNative takes from Node's config when Node has them.
	_, borrowed := BuildNative(in, nativeSentinel)
	if len(borrowed) > 0 {
		c.not("Node's "+strings.Join(borrowed, ", "), "tools", "nativeTools")
		return
	}
	tags := NativeTags(tools, cfg, in.Hashline, in.GOOS)
	for i := range tools {
		tools[i].Native = tags[i]
	}
	p.Tools, p.NativeTools = tools, cfg
	c.own("tools", "nativeTools")
}

// composeFlags is prepare's flags that follow from Node's gates (its env,
// which Go set), the provider and the model's image output, and the
// history Go read: preparedForWire's compactionArchive, isAcpProvider,
// promptCacheInGo/thoughtSignaturesInGo (and systemWithCache, [] while the
// markers are Go's), aiModelInGo (and useWireSafeBinaryCompactionEstimate,
// left true for the runner), maxOutputTokens (unset while Go works it
// out), compactOutputLimit and uiMessagesForCompaction.
func composeFlags(q *Request, c *Composed) {
	p := c.P
	if q.Compact != nil && q.Compact.WindowWhy == "" && q.Compact.OutputWhy == "" {
		if q.Compact.OutputLimit != nil {
			v := *q.Compact.OutputLimit
			p.CompactOutputLimit = &v
		}
		c.own("compactOutputLimit")
	} else if q.Compact != nil {
		c.not(orWhy(q.Compact.WindowWhy, q.Compact.OutputWhy), "compactOutputLimit")
	}
	if q.MessagesWhy == "" && q.Messages != nil {
		p.UIMessagesForCompaction = jsonx.Marshal(q.Messages)
		c.own("uiMessagesForCompaction")
	} else {
		c.not(orWhy(q.MessagesWhy, "no history section"), "uiMessagesForCompaction")
	}
	envKeys := []string{"compactionArchive", "isAcpProvider", "promptCacheInGo", "thoughtSignaturesInGo", "systemWithCache",
		"aiModelInGo", "useWireSafeBinaryCompactionEstimate", "maxOutputTokens"}
	if q.Native == nil || q.Native.Getenv == nil {
		c.not(orWhy(q.NativeWhy, "no history section"), envKeys...)
		return
	}
	env := q.Native.Getenv
	if home := env("HOME"); home != "" {
		p.CompactionArchive = &nodebridge.CompactionArchive{Root: ArchiveRoot(home), Enabled: env("ALMA_COMPACTION_ARCHIVE") != "0"}
		c.own("compactionArchive")
	}
	if env("ALMA_GO_TURN_MAX_OUTPUT_IN_RUNNER") == "1" && c.Owned["maxOutputTokensInGo"] {
		p.MaxOutputTokens = nil
		c.own("maxOutputTokens")
	}
	if !c.Owned["provider"] || p.Provider == nil {
		c.not(orWhy(c.Not["provider"], "no provider"), envKeys...)
		return
	}
	typ := p.Provider.Type
	p.IsAcpProvider = typ == "acp"
	c.own("isAcpProvider")
	if q.Attempt != nil && q.AttemptWhy == "" {
		img := q.Attempt.Val("imageOutput") == true
		geminiImage := typ == "google" && img
		p.ThoughtSignaturesInGo = env("ALMA_GO_TURN_THOUGHT_SIGNATURES") == "1" && geminiImage
		p.PromptCacheInGo = env("ALMA_GO_TURN_PROMPT_CACHE") == "1" && (!geminiImage || p.ThoughtSignaturesInGo)
		c.own("promptCacheInGo", "thoughtSignaturesInGo")
		if p.PromptCacheInGo {
			p.SystemWithCache = json.RawMessage(`[]`)
			c.own("systemWithCache")
		} else {
			c.not("the prompt cache is Node's", "systemWithCache")
		}
	} else {
		c.not(orWhy(q.AttemptWhy, "no image output"), "promptCacheInGo", "thoughtSignaturesInGo", "systemWithCache")
	}
	if typ == "acp" && env("ALMA_GO_ACP_URL") != "" {
		c.not("an ACP agent", "aiModelInGo", "useWireSafeBinaryCompactionEstimate")
		return
	}
	p.AIModelInGo = env("ALMA_GO_TURN_AI_MODEL") == "1" && GoTurnProviderType(typ, env) &&
		!(typ == "azure" && p.Provider.BaseURL == "")
	c.own("aiModelInGo")
	if p.AIModelInGo {
		p.UseWireSafeBinaryCompactionEstimate = true // the runner works it out
		c.own("useWireSafeBinaryCompactionEstimate")
	} else {
		c.not("Node's model (sendsNativeToolResultImages)", "useWireSafeBinaryCompactionEstimate")
	}
}

// GoTurnProviderType is APIServer.GO_TURN_PROVIDER_TYPES: the provider
// types whose getAIModel Go reproduces (claude-subscription and copilot only
// while Go owns their tokens, by Node's env).
func GoTurnProviderType(typ string, env func(string) string) bool {
	switch typ {
	case "custom", "openai", "anthropic", "google", "deepseek", "azure", "openrouter", "moonshot", "volcengine",
		"zai-coding-plan", "kimi-coding-plan", "ollama", "cloudflare-ai-gateway", "opencode-go", "aihubmix":
		return true
	case "claude-subscription":
		return env("ALMA_GO_CLAUDE_SUB_URL") != ""
	case "copilot":
		return env("ALMA_GO_COPILOT_URL") != ""
	}
	return false
}

// nativeSentinel has every block BuildNative may borrow.
var nativeSentinel = &nodebridge.TurnNativeTools{
	Task:       &nodebridge.TurnNativeTask{Setup: json.RawMessage(`{}`)},
	RunScript:  &nodebridge.TurnNativeRunScript{PTC: &nodebridge.TurnNativePTC{}},
	Skills:     &nodebridge.TurnNativeSkills{},
	ToolSearch: &nodebridge.TurnNativeToolSearch{},
	Remote:     &nodebridge.TurnNativeRemote{},
	Bash:       &nodebridge.TurnNativeBash{},
}

func orWhy(why, d string) string {
	if why != "" {
		return why
	}
	return d
}

// composeKeys is v's top-level keys and their JSON.
func composeKeys(b []byte) (map[string][]byte, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return nil, false
	}
	out := make(map[string][]byte, len(m))
	for k, v := range m {
		// Re-marshalled through jsonx so key order and number forms are Go's on both sides.
		x, err := jsonx.Parse(v)
		if err != nil {
			return nil, false
		}
		out[k] = jsonx.Marshal(x)
	}
	return out, true
}

// CompareCompose compares Go's composition with node (Node's turn_run as
// the struct carries it, marshalled before Check adopted anything) key by
// key. Each key Go owns or Node carries yields an Outcome.
func CompareCompose(c *Composed, node []byte) []Outcome {
	goKeys, ok1 := composeKeys(mustMarshal(c.P))
	nodeKeys, ok2 := composeKeys(node)
	if !ok1 || !ok2 {
		return []Outcome{{Part: "turn_run", Why: "not a JSON object"}}
	}
	all := map[string]bool{}
	for k := range goKeys {
		all[k] = true
	}
	for k := range nodeKeys {
		all[k] = true
	}
	for k := range c.Owned {
		all[k] = true
	}
	for k := range c.Not {
		all[k] = true
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var outs []Outcome
	for _, k := range keys {
		if composeSkip[k] {
			continue
		}
		o := Outcome{Part: k}
		nv, nodeHas := nodeKeys[k]
		gv, goHas := goKeys[k]
		switch {
		case !c.Owned[k]:
			if !nodeHas {
				continue
			}
			o.Why = c.Not[k]
			if o.Why == "" {
				o.Why = "no Go builder"
			}
		case composeGated[k] && !nodeHas:
			continue // Node keeps the part
		case !nodeHas && !goHas:
			o.Agrees = true
		case !nodeHas:
			o.Diff = fmt.Sprintf("go %s, node absent", clipJSON(gv))
		case !goHas:
			o.Diff = fmt.Sprintf("go absent, node %s", clipJSON(nv))
		case !bytes.Equal(gv, nv):
			o.Diff = firstDiff(gv, nv)
		default:
			o.Agrees = true
		}
		outs = append(outs, o)
	}
	return outs
}

func clipJSON(b []byte) string {
	if len(b) > 60 {
		return string(b[:60]) + "…"
	}
	return string(b)
}

func mustMarshal(p *nodebridge.TurnPrepareResponse) []byte {
	b, _ := json.Marshal(p)
	return b
}

// CheckCompose composes q's turn_run and shadows it against node (Node's,
// marshalled before Check), logging each key.
func CheckCompose(q *Request, threadID string, node []byte) []Outcome {
	if q == nil {
		log.Printf("[GoCompose] thread %s: not composed turn_run (no build)", threadID)
		return nil
	}
	outs := CompareCompose(Compose(q), node)
	agree, notc, mm := 0, 0, 0
	for _, o := range outs {
		switch {
		case o.Why != "":
			notc++
			log.Printf("[GoCompose] thread %s: not composed %s (%s)", threadID, o.Part, o.Why)
		case o.Agrees:
			agree++
		default:
			mm++
			log.Printf("[GoCompose] mismatch %s, thread %s: %s", o.Part, threadID, o.Diff)
		}
	}
	log.Printf("[GoCompose] thread %s: %d keys agree, %d not composed, %d mismatches", threadID, agree, notc, mm)
	return outs
}

// composeMayAddAttemptCompletion: usesAttemptCompletion (turns, a "gemini"
// model id) may add AttemptCompletion to Node's initialActiveTools; a
// non-ASCII model id is Node's to lower-case.
func composeMayAddAttemptCompletion(a *jsonx.Object) bool {
	id, _ := a.Val("modelId").(string)
	for i := 0; i < len(id); i++ {
		if id[i] >= 0x80 {
			return true
		}
	}
	return strings.Contains(strings.ToLower(id), "gemini")
}

// composeProviderOptions is providerOptionsInGo: the request when Node's
// gate (ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER, not acp or openrouter,
// turnProviderOptionsGoExact) hands the options to Go's runner.
func composeProviderOptions(q *Request, c *Composed) {
	switch {
	case q.ProvOptsWhy != "" || q.ProvOpts == nil:
		c.not(orWhy(q.ProvOptsWhy, "no history section"), "providerOptionsInGo")
		return
	case q.Native == nil || q.Native.Getenv == nil:
		c.not(orWhy(q.NativeWhy, "no Node env"), "providerOptionsInGo")
		return
	}
	block, _ := jsonx.AsObject(q.ProvOpts.Val("provider"))
	typ := ""
	if block != nil {
		typ, _ = block.Val("type").(string)
	}
	if q.Native.Getenv("ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER") != "1" || typ == "acp" || typ == "openrouter" || !ProviderOptsGoExact(q.ProvOpts) {
		c.not("Node builds the provider options", "providerOptionsInGo")
		return
	}
	c.P.ProviderOptionsInGo = json.RawMessage(jsonx.Marshal(q.ProvOpts))
	c.own("providerOptionsInGo")
}

// ProviderOptsGoExact is turnProviderOptionsGoExact for a request Go built
// (its wireExact types hold by construction): an ASCII model id, no lone
// surrogate (invalid UTF-8 here), no user providerOptions, an opencode-go
// catalog without nulls, and no "__proto__" provider name.
func ProviderOptsGoExact(req *jsonx.Object) bool {
	id, _ := req.Val("modelId").(string)
	for i := 0; i < len(id); i++ {
		if id[i] >= 0x80 {
			return false
		}
	}
	if !utf8.Valid(jsonx.Marshal(req)) {
		return false
	}
	switch u := req.Val("userProviderOptions").(type) {
	case nil:
	case *jsonx.Object:
		if len(u.Keys()) > 0 {
			return false
		}
	default:
		return false
	}
	block, _ := jsonx.AsObject(req.Val("provider"))
	if block == nil {
		return true
	}
	if block.Val("type") == "opencode-go" {
		switch l := block.Val("availableModels").(type) {
		case nil:
		case []any:
			for _, m := range l {
				if m == nil {
					return false
				}
			}
		default:
			return false
		}
	}
	name, _ := block.Val("name").(string)
	return strings.TrimSpace(strings.SplitN(name, ".", 2)[0]) != "__proto__"
}
