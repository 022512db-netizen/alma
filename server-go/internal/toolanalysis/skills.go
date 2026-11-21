package toolanalysis

// go-bridge(skill-analysis): the turn's auto skill selection
// (analyzeSkillsForMessage in electron/skill-analysis.ts) runs here. Node
// resolves the tool model string and lists the skills as before; Go builds
// the model, asks it and resolves the ids it names.
//
// Wire: POST SkillBridgePath answers NDJSON events, in order:
//
//	{"type":"progress","stage":…,"message":…,"selectedSkills"?:[…]}
//	{"type":"result","result":SkillAnalysisResult}
//	{"type":"fallback","reason":…}   (Go cannot run it: Node does)

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// SkillBridgePath is the route Node posts a skill analysis to.
const SkillBridgePath = "/__alma_go/skill-analysis"

// SkillEnv tells the Node child Go runs skill analyses;
// ALMA_NODE_SKILL_ANALYSIS=1 keeps them in Node.
const SkillEnv = "ALMA_GO_SKILL_ANALYSIS_URL"

// SkillChildEnv sets SkillEnv to url (Go's own address).
func SkillChildEnv(env []string, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, SkillEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_SKILL_ANALYSIS") != "1" {
		out = append(out, SkillEnv+"="+url)
	}
	return out
}

// SkillInfo is skill-analysis.ts SkillInfo.
type SkillInfo struct {
	ID, Name, Description string
}

// SkillInput is analyzeSkillsForMessage's arguments, the model resolved.
type SkillInput struct {
	Message  string
	Skills   []SkillInfo
	Context  []ContextMessage
	Model    string
	Parse    func(model string) (providerID, modelID string, ok bool)
	Progress func(stage, message string, selected []string)
}

// SkillResult is SkillAnalysisResult; Reasoning nil is undefined (any
// other JSON value the model gave passes through).
type SkillResult struct {
	SkillIDs  []string
	Reasoning any
	hasReason bool
}

// JSON is the result as the TypeScript object serializes.
func (r *SkillResult) JSON() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("skillIds", strs(r.SkillIDs))
	if r.hasReason {
		o.Set("reasoning", r.Reasoning)
	}
	return o
}

func skillEmpty(reason string) *SkillResult {
	return &SkillResult{SkillIDs: []string{}, Reasoning: reason, hasReason: true}
}

// BuildSkillPrompt is buildSkillAnalysisPrompt.
func BuildSkillPrompt(skills []SkillInfo) string {
	lines := make([]string, len(skills))
	for i, s := range skills {
		lines[i] = "- " + s.Name + " (id: " + s.ID + "): " + s.Description
	}
	return `You are a skill selection assistant. Your task is to analyze the user's message and determine which skills would be helpful for the AI assistant to complete the user's request.

Available skills:
` + strings.Join(lines, "\n") + `

Based on the user's message, select the skills that are most relevant to helping with the user's request. Return your response as a JSON object with:
- "skillIds": an array of skill IDs that should be enabled
- "reasoning": a brief explanation of why these skills were selected (optional)

Guidelines:
1. Only select skills that are clearly relevant to the user's request
2. For simple chat/questions that don't require specialized knowledge, return an empty array
3. Be conservative - only include skills that are likely needed
4. Match skills based on their description and what the user is asking for
5. If the user mentions a skill by name (e.g., "/commit" or "use the commit skill"), include that skill

Example responses:
- User asks "Hello, how are you?": {"skillIds": [], "reasoning": "Simple conversation, no skills needed"}
- User asks to create a commit: {"skillIds": ["<commit-skill-id>"], "reasoning": "User wants to create a git commit"}
- User asks about creating a presentation: {"skillIds": ["<pptx-skill-id>"], "reasoning": "User needs help with presentations"}`
}

// BuildSkillUserPrompt is the prompt analyzeSkillsForMessage sends.
func BuildSkillUserPrompt(message string, context []ContextMessage) string {
	if len(context) > 0 {
		parts := make([]string, len(context))
		for i, m := range context {
			parts[i] = m.Role + ": " + m.Text
		}
		return "Previous conversation context:\n" + strings.Join(parts, "\n\n") + "\n\nCurrent user message: \"" + message +
			"\"\n\nAnalyze the current user message (considering the conversation context) and return the appropriate skills as JSON."
	}
	return "User message: \"" + message + "\"\n\nAnalyze this message and return the appropriate skills as JSON."
}

// errSkillThrow is a TypeError the TypeScript's try block would throw
// while reading the parsed answer: its catch reports the failure.
var errSkillThrow = errors.New("skill analysis: the answer throws")

// jsLowerFull is String.prototype.toLowerCase for text without Σ (whose
// final-sigma rule Go lacks): İ becomes "i̇", as JS's SpecialCasing has.
func jsLowerFull(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i̇"))
}

// sigma reports a capital or small sigma, where JS and Go lowercasing part.
func sigma(s string) bool { return strings.ContainsAny(s, "Σσς") }

// skillSuffix is id.split(':').pop().
func skillSuffix(id string) string {
	if i := strings.LastIndexByte(id, ':'); i >= 0 {
		return id[i+1:]
	}
	return id
}

// skillPayload parses the answer the way the TypeScript does: the
// greedy {…} span (else the whole text) through JSON.parse. ok=false is
// "Failed to parse response".
func skillPayload(text string) (any, bool) {
	t := jsonx.TrimJS(text)
	if i := strings.IndexByte(t, '{'); i >= 0 {
		if j := strings.LastIndexByte(t, '}'); j > i {
			t = t[i : j+1]
		}
	}
	v, err := jsonx.Parse([]byte(t))
	return v, err == nil
}

// resolveSkills is the validation loop over parsed.skillIds.
func resolveSkills(parsed any, skills []SkillInfo) (ids []string, reasoning any, hasReason bool, err error) {
	if parsed == nil {
		return nil, nil, false, errSkillThrow // null.skillIds
	}
	o, isObj := jsonx.AsObject(parsed)
	var raw any
	if isObj {
		raw = o.Val("skillIds")
		if v, ok := o.Get("reasoning"); ok {
			reasoning, hasReason = v, true
		}
	}
	var list []any
	switch t := raw.(type) {
	case []any:
		list = t
	case string:
		for _, r := range t { // for…of a string: its code points
			list = append(list, string(r))
		}
	default:
		if jsonx.Truthy(raw) {
			return nil, nil, false, errSkillThrow // not iterable
		}
	}
	idSet := map[string]bool{}
	byName := map[string]string{}
	bySuffix := map[string]string{}
	for _, s := range skills {
		idSet[s.ID] = true
		byName[jsLowerFull(s.Name)] = s.ID
		if strings.Contains(s.ID, ":") {
			bySuffix[jsLowerFull(skillSuffix(s.ID))] = s.ID
		}
	}
	ids = []string{}
	for _, e := range list {
		id, ok := e.(string)
		if !ok {
			return nil, nil, false, errSkillThrow // id.toLowerCase is not a function
		}
		low := jsLowerFull(id)
		if idSet[id] {
			ids = append(ids, id)
		} else if v, ok := bySuffix[low]; ok {
			ids = append(ids, v)
		} else if v, ok := byName[low]; ok {
			ids = append(ids, v)
		}
	}
	return ids, reasoning, hasReason, nil
}

// AnalyzeSkills is analyzeSkillsForMessage from the parsed model on; a
// passthrough error (nothing was sent) comes back as is.
func AnalyzeSkills(ctx context.Context, gen Generate, in SkillInput, passthrough func(error) bool) (*SkillResult, error) {
	if len(in.Skills) == 0 {
		return skillEmpty("No skills available"), nil
	}
	if in.Model == "" {
		return skillEmpty("No tool model configured"), nil
	}
	pid, mid, ok := in.Parse(in.Model)
	if !ok {
		return skillEmpty("Invalid tool model format"), nil
	}
	for _, s := range in.Skills {
		if sigma(s.Name) || sigma(s.ID) {
			return nil, errors.New("skill analysis: a sigma in a skill name")
		}
	}
	progress := func(stage, message string, selected []string) {
		if in.Progress != nil {
			in.Progress(stage, message, selected)
		}
	}
	failed := func() (*SkillResult, error) {
		progress("ready", "Skill analysis failed", []string{})
		return skillEmpty("Analysis failed"), nil
	}
	gctx, cancel := context.WithTimeout(ctx, GenerateTimeout)
	defer cancel()
	gctx = context.WithValue(gctx, readyKey{}, func() { progress("analyzing", "Analyzing your request for relevant skills...", nil) })
	resp, ok, err := gen(gctx, pid, mid, BuildSkillPrompt(in.Skills), BuildSkillUserPrompt(in.Message, in.Context))
	if err != nil {
		if passthrough != nil && passthrough(err) {
			return nil, err
		}
		return failed()
	}
	if !ok {
		return skillEmpty("Tool model provider not available"), nil
	}
	progress("selecting", "Selecting skills...", nil)
	parsed, ok := skillPayload(resp.Text)
	if !ok {
		return skillEmpty("Failed to parse response"), nil
	}
	ids, reasoning, hasReason, err := resolveSkills(parsed, in.Skills)
	if err != nil {
		return failed()
	}
	msg := "No skills needed"
	if len(ids) == 1 {
		msg = "Selected 1 skill"
	} else if len(ids) > 1 {
		msg = "Selected " + strconv.Itoa(len(ids)) + " skills"
	}
	progress("ready", msg, ids)
	return &SkillResult{SkillIDs: ids, Reasoning: reasoning, hasReason: hasReason}, nil
}

type skillRequest struct {
	Message string `json:"message"`
	Skills  []struct {
		ID          *string `json:"id"`
		Name        *string `json:"name"`
		Description *string `json:"description"`
	} `json:"skills"`
	Context []struct {
		Role string `json:"role"`
		Text string `json:"text"`
	} `json:"context"`
	Model string `json:"model"`
}

// ServeSkills runs one skill analysis.
func (b *Bridge) ServeSkills(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err == nil {
		err = json.Unmarshal(raw, &skillRequest{})
	}
	if err != nil {
		http.Error(w, `{"error":"bad skill analysis request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	b.RunSkills(r.Context(), raw, func(o *jsonx.Object) {
		_, _ = w.Write(append(jsonx.Marshal(o), '\n'))
		if fl != nil {
			fl.Flush()
		}
	})
}

// RunSkills runs one skill analysis of a request body (skillRequest) and
// emits its events, as Run does.
func (b *Bridge) RunSkills(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
	fallback := func(reason string) {
		o := jsonx.NewObject()
		o.Set("type", "fallback")
		o.Set("reason", reason)
		emit(o)
	}
	var req skillRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		fallback("bad request")
		return
	}
	gen := b.Generate
	if gen == nil {
		if b.Gen == nil {
			fallback("off")
			return
		}
		gen = Generator(b.Gen)
	}
	in := SkillInput{
		Message: req.Message,
		Model:   req.Model,
		Parse:   embeddings.ParseModelString,
		Progress: func(stage, message string, selected []string) {
			o := jsonx.NewObject()
			o.Set("type", "progress")
			o.Set("stage", stage)
			o.Set("message", message)
			if selected != nil {
				o.Set("selectedSkills", strs(selected))
			}
			emit(o)
		},
	}
	for _, s := range req.Skills {
		// An undefined field prints "undefined" in the prompt: Node's.
		if s.ID == nil || s.Name == nil || s.Description == nil || !utf8.ValidString(*s.ID+*s.Name+*s.Description) {
			fallback("skill fields")
			return
		}
		in.Skills = append(in.Skills, SkillInfo{ID: *s.ID, Name: *s.Name, Description: *s.Description})
	}
	for _, c := range req.Context {
		in.Context = append(in.Context, ContextMessage{Role: c.Role, Text: c.Text})
	}
	res, err := AnalyzeSkills(ctx, gen, in, isDefer)
	if err != nil {
		fallback(err.Error())
		return
	}
	if ctx.Err() != nil {
		return
	}
	o := jsonx.NewObject()
	o.Set("type", "result")
	o.Set("result", res.JSON())
	emit(o)
}
