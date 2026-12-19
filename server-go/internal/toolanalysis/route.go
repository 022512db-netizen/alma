package toolanalysis

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/toolgen"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

// TestTimeout is testToolModel's race against a request that never settles.
const TestTimeout = 90 * time.Second

// InteractiveBudgetMs is ANALYSIS_HEAD_START_MS (electron/pre-turn-analysis.ts,
// internal/threads analysisHeadStart): how long a reply waits for the pick.
const InteractiveBudgetMs = 2000.0

const (
	testMessage  = "~/Downloads 下有多少文件夹"
	expectedTool = "Bash or Glob"
)

// Route is POST /api/tool-model/test (server.ts testToolModel).
//
// Go answers for database providers when it owns Chrome Relay (the prompt
// names its state) and toolgen builds the provider's model; a plugin
// provider, Node-owned Chrome Relay, an unported provider type or a failed
// pricing lookup leave the request to Node before anything is sent.
type Route struct {
	DB  func() *sql.DB
	Gen *toolgen.Service
	// Relay is chromeRelayManager.isConnected(); owned=false while Node
	// holds the extension's socket (then the route is Node's).
	Relay func() (connected, owned bool)
	// Pricing is getModelPricing (nil when the model has none).
	Pricing func(ctx context.Context, modelID, providerType string) (any, error)
	// Darwin is process.platform === 'darwin' (default: this build's GOOS).
	Darwin *bool
	// Timeout overrides TestTimeout (tests).
	Timeout time.Duration
	// HeadStart is how long a reply waits for the pick as the user set it
	// (chat.autoSelectWaitSeconds); nil is InteractiveBudgetMs.
	HeadStart func(ctx context.Context) float64
}

// Register adds the route to the tool-model group.
func (rt *Route) Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/tool-model/test", toolmodel.Group, true, rt.test)
}

func (rt *Route) darwin() bool {
	if rt.Darwin != nil {
		return *rt.Darwin
	}
	return runtime.GOOS == "darwin"
}

func errorBody(msg string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("error", msg)
	return o
}

// providerType is getProviderTypeById for a database provider: "" with
// ok=true is Node's null (missing, disabled, or a falsy type).
func providerType(ctx context.Context, db *sql.DB, id string) (typ string, ok bool) {
	var t sql.NullString
	var enabled sql.NullInt64
	var models, available, acpArgs, acpMCP sql.NullString
	err := db.QueryRowContext(ctx, `SELECT type, enabled, models, available_models, acp_args, acp_mcp_server_ids FROM providers WHERE id = ?`, id).
		Scan(&t, &enabled, &models, &available, &acpArgs, &acpMCP)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true
	}
	if err != nil {
		return "", false
	}
	// drizzle parses the json columns on read: bad JSON throws (Node's 500).
	for _, c := range []sql.NullString{models, available, acpArgs, acpMCP} {
		if c.Valid {
			if _, err := jsonx.Parse([]byte(c.String)); err != nil {
				return "", false
			}
		}
	}
	if !t.Valid {
		return "", false
	}
	// integer({ mode: 'boolean' }) reads Number(v) === 1.
	if !enabled.Valid || enabled.Int64 != 1 {
		return "", true
	}
	return t.String, true
}

// Generator is Generate over toolgen (usage purpose 'tool', no thread, least reasoning).
func Generator(g *toolgen.Service) Generate {
	return func(ctx context.Context, providerID, modelID, system, prompt string) (*Response, bool, error) {
		res, ok, err := g.ResultReady(ctx, providerID, modelID, system, prompt, toolgen.Usage{MinReasoning: true}, func() { Ready(ctx) })
		if err != nil || !ok {
			return nil, ok, err
		}
		return responseOf(res), true, nil
	}
}

// responseOf reads getToolAnalysisTextCandidates' fields and the usage off
// the final step, as result.text / content / reasoningText / usage do.
func responseOf(res *ai.GenerateTextResult) *Response {
	step := res.FinalStep()
	var parts []string
	for _, p := range step.Content {
		if p.Type == "text" || p.Type == "reasoning" {
			parts = append(parts, p.Text)
		}
	}
	return &Response{
		Text:          step.Text(),
		ContentText:   strings.Join(parts, "\n"),
		ReasoningText: step.ReasoningText(),
		InputTokens:   step.Usage.InputTokens,
		OutputTokens:  step.Usage.OutputTokens,
	}
}

func isDefer(err error) bool {
	return errors.Is(err, toolgen.ErrNode) || errors.Is(err, httpx.ErrDefer)
}

func (rt *Route) test(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	start := time.Now()
	if rt.DB == nil || rt.DB() == nil || rt.Gen == nil || rt.Relay == nil || rt.Pricing == nil {
		return httpx.DeferBecause("not wired")
	}
	db := rt.DB()
	req, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.DeferBecause("body not JSON")
	}
	var model string
	if v := req.Val("model"); jsonx.Truthy(v) {
		s, ok := v.(string)
		if !ok {
			return httpx.DeferBecause("model not a string")
		}
		model = s
	} else {
		res, err := toolmodel.Resolve(db, false)
		if err != nil {
			return httpx.DeferBecause(nonEmpty(httpx.DeferWhy(err), "tool model")) // G421
		}
		switch m := res.Val("model").(type) {
		case string:
			model = m
		case nil:
		default:
			return httpx.DeferBecause("model not a string")
		}
	}
	if model == "" {
		httpx.JSON(w, r, 400, errorBody("No tool model configured"))
		return nil
	}
	pid, mid, ok := embeddings.ParseModelString(model)
	if !ok {
		httpx.JSON(w, r, 400, errorBody("Invalid tool model format"))
		return nil
	}
	if strings.HasPrefix(pid, "plugin:") {
		return httpx.DeferBecause("plugin provider")
	}
	typ, ok := providerType(r.Context(), db, pid)
	if !ok {
		return httpx.DeferBecause("provider row")
	}
	if typ == "" {
		httpx.JSON(w, r, 400, errorBody("Tool model provider not found, disabled, or not authenticated"))
		return nil
	}
	if _, owned := rt.Relay(); !owned {
		return httpx.DeferBecause("relay not Go's")
	}
	// Node looks the pricing up after the analysis; it is a catalog read, so
	// it runs first here, where a failure can still hand the route over.
	pricing, err := rt.Pricing(r.Context(), mid, typ)
	if err != nil {
		return httpx.DeferBecause("pricing")
	}

	in := Input{
		Message:        testMessage,
		Model:          model,
		Darwin:         rt.darwin(),
		RelayConnected: func() bool { c, _ := rt.Relay(); return c },
		Parse:          embeddings.ParseModelString,
	}
	type outcome struct {
		res *Result
		err error
	}
	done := make(chan outcome, 1)
	// The analysis outlives a timed-out test, as Node's does.
	go func() {
		res, err := Analyze(context.WithoutCancel(r.Context()), Generator(rt.Gen), in, isDefer)
		done <- outcome{res, err}
	}()
	timeout := rt.Timeout
	if timeout <= 0 {
		timeout = TestTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	elapsed := func() int64 { return int64(math.Round(float64(time.Since(start)) / float64(time.Millisecond))) }

	var res *Result
	select {
	case o := <-done:
		if o.err != nil {
			return httpx.DeferBecause(analysisWhy(o.err)) // G421
		}
		res = o.res
	case <-timer.C:
		o := jsonx.NewObject()
		o.Set("success", false)
		o.Set("error", "Tool model test timed out after "+strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64)+"s")
		m := jsonx.NewObject()
		m.Set("totalTimeMs", elapsed())
		o.Set("metrics", m)
		httpx.JSON(w, r, 500, o)
		return nil
	}

	hit := contains(res.Tools, "Bash") || contains(res.Tools, "Glob")
	o := jsonx.NewObject()
	o.Set("success", hit)
	if !hit {
		msg := res.Error
		if msg == "" {
			sel := "none"
			if len(res.Tools) > 0 {
				sel = strings.Join(res.Tools, ", ")
			}
			msg = `Model failed to identify "` + expectedTool + `" tool for test message. Selected tools: ` + sel
		}
		o.Set("error", msg)
	}
	o.Set("selectedTools", strs(res.Tools))
	o.Set("testMessage", testMessage)
	o.Set("expectedTool", expectedTool)
	if res.Reasoning != nil {
		o.Set("reasoning", *res.Reasoning)
	}
	m := jsonx.NewObject()
	m.Set("totalTimeMs", elapsed())
	// How long a reply waits for the tool pick (ANALYSIS_HEAD_START_MS): a
	// model that passes here slower than this never picks a turn's tools.
	budget := InteractiveBudgetMs
	if rt.HeadStart != nil {
		budget = rt.HeadStart(r.Context())
	}
	m.Set("interactiveBudgetMs", budget)
	if res.Usage != nil {
		m.Set("promptTokens", res.Usage.PromptTokens)
		m.Set("completionTokens", res.Usage.CompletionTokens)
		m.Set("totalTokens", res.Usage.TotalTokens)
	}
	o.Set("metrics", m)
	if pricing != nil {
		o.Set("pricing", pricing)
	}
	o.Set("model", model)
	httpx.JSON(w, r, 200, o)
	return nil
}

// analysisWhy is the fixed phrase of an analysis left to Node (G421):
// toolgen's why ("tool model: provider type …") when it has one.
func analysisWhy(err error) string {
	if why := toolgen.NodeWhy(err); why != "" {
		return "tool model: " + why
	}
	return nonEmpty(httpx.DeferWhy(err), "analysis")
}

func nonEmpty(s, or string) string {
	if s == "" {
		return or
	}
	return s
}
