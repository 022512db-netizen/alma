package herdr

// The models a coding agent can be started on (`--model`) on this computer,
// for a board's Model list and a new chat's model and thinking pickers
// (electron/herdr/agent-models.ts and GET /api/herdr/models):
//
//	claude  Claude Code's `/model` aliases
//	codex   the models Codex's own catalog lists ($CODEX_HOME/models_cache.json)
//	pi      `pi --list-models`: provider/model for every provider pi can use
//	omp     `omp models --json`
//	agy     `agy models`
//	grok    Grok Build's catalog (~/.grok/models_cache.json)
//
// Any other agent has no list, and the field stays free text.

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AgentModel is AgentModel: what `--model` takes, the model's own name
// where it is nicer than its id, the group it is listed under (pi's
// provider), what its catalog says of it, and the thinking levels it takes
// where they are its own (HasEfforts; none is a model that doesn't think)
// with the one it starts on. "" is undefined.
type AgentModel struct {
	ID, Label, Group, Description string
	Efforts                       []string
	HasEfforts                    bool
	DefaultEffort                 string
}

// JS is the model as the route answers it.
func (m AgentModel) JS() *jsonx.Object {
	o := obj("id", m.ID)
	if m.Label != "" {
		o.Set("label", m.Label)
	}
	if m.Group != "" {
		o.Set("group", m.Group)
	}
	if m.Description != "" {
		o.Set("description", m.Description)
	}
	if m.HasEfforts {
		o.Set("efforts", anyStrings(m.Efforts))
	}
	if m.DefaultEffort != "" {
		o.Set("defaultEffort", m.DefaultEffort)
	}
	return o
}

func anyStrings(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}

func jsStrings(v any) []string {
	out := []string{}
	for _, x := range asAnyList(v) {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// agentLaunchSpec is LAUNCH: the levels an agent takes and the arguments
// that start it on a model and a level ({model}, {effort}).
type agentLaunchSpec struct {
	efforts, model, effort []string
}

var agentLaunches = map[string]agentLaunchSpec{
	"claude": {[]string{"low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--effort", "{effort}"}},
	"codex":  {[]string{"low", "medium", "high", "xhigh"}, []string{"-m", "{model}"}, []string{"-c", "model_reasoning_effort={effort}"}},
	"pi":     {[]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--thinking", "{effort}"}},
	"omp":    {[]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--thinking", "{effort}"}},
	"agy":    {[]string{"low", "medium", "high", "xhigh", "max"}, []string{"--model", "{model}"}, []string{"--effort", "{effort}"}},
	"grok":   {[]string{"low", "medium", "high", "xhigh"}, []string{"-m", "{model}"}, []string{"--reasoning-effort", "{effort}"}},
}

// effortOrder is EFFORT_ORDER: thinking levels from least to most.
var effortOrder = []string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

// OrderEfforts is orderEfforts: levels as a picker lists them, least first
// (Grok's catalog lists them the other way).
func OrderEfforts(levels []string) []string {
	rank := func(l string) int {
		if i := slices.Index(effortOrder, l); i >= 0 {
			return i
		}
		return len(effortOrder)
	}
	out := slices.Clone(levels)
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

var claudeModels = []AgentModel{
	{ID: "opus", Label: "Opus"},
	{ID: "sonnet", Label: "Sonnet"},
	{ID: "haiku", Label: "Haiku"},
	{ID: "fable", Label: "Fable"},
	{ID: "opusplan", Label: "Opus Plan Mode"},
	{ID: "opus[1m]", Label: "Opus (1M context)"},
	{ID: "sonnet[1m]", Label: "Sonnet (1M context)"},
}

// CodexCatalogModels is codexCatalogModels: the models Codex shows in its
// own picker, in its order.
func CodexCatalogModels(text []byte) []AgentModel {
	out := []AgentModel{}
	v, err := jsonx.Parse(text)
	if err != nil {
		return out
	}
	for _, m := range asAnyList(ccGet(v, "models")) {
		o := objOf(m)
		if o == nil {
			continue
		}
		slug, _ := o.Val("slug").(string)
		vis, hasVis := o.Get("visibility")
		if slug == "" || (hasVis && vis != "list") {
			continue
		}
		label := ""
		if name, ok := o.Val("display_name").(string); ok && name != slug {
			label = name
		}
		m := AgentModel{ID: slug, Label: label}
		m.Description, _ = o.Val("description").(string)
		if levels, ok := o.Val("supported_reasoning_levels").([]any); ok {
			m.HasEfforts, m.Efforts = true, []string{}
			for _, l := range levels {
				if e, ok := ccGet(l, "effort").(string); ok && e != "" {
					m.Efforts = append(m.Efforts, e)
				}
			}
		}
		m.DefaultEffort, _ = o.Val("default_reasoning_level").(string)
		out = append(out, m)
	}
	return out
}

// PiListedModels is piListedModels: `pi --list-models`' table, a header
// then `provider  model  context …` rows.
func PiListedModels(text string) []AgentModel {
	out := []AgentModel{}
	seen := map[string]bool{}
	// The header names the columns; "thinking" no is a model that takes no level.
	thinking := -1
	for _, line := range strings.Split(text, "\n") {
		f := strings.FieldsFunc(strings.TrimSuffix(line, "\r"), jsonx.IsJSSpace)
		if len(f) >= 2 && f[0] == "provider" && f[1] == "model" {
			thinking = slices.Index(f, "thinking")
			continue
		}
		if len(f) < 2 {
			continue
		}
		id := f[0] + "/" + f[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		m := AgentModel{ID: id, Label: f[1], Group: f[0]}
		if thinking > 1 && thinking < len(f) && f[thinking] == "no" {
			m.HasEfforts, m.Efforts = true, []string{}
		}
		out = append(out, m)
	}
	return out
}

// OmpListedModels is ompListedModels: `omp models --json`, each chat model
// by the selector `--model` takes.
func OmpListedModels(text string) []AgentModel {
	out := []AgentModel{}
	if i := strings.IndexByte(text, '{'); i > 0 {
		text = text[i:]
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for _, m := range asAnyList(ccGet(v, "models")) {
		o := objOf(m)
		if o == nil {
			continue
		}
		if k, has := o.Get("kind"); has && k != "chat" {
			continue
		}
		id, _ := o.Val("selector").(string)
		if id == "" {
			id, _ = o.Val("id").(string)
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		am := AgentModel{ID: id}
		if name, _ := o.Val("name").(string); name != id {
			am.Label = name
		}
		am.Group, _ = o.Val("provider").(string)
		if o.Val("reasoning") == false {
			am.HasEfforts, am.Efforts = true, []string{}
		} else if l, ok := o.Val("thinking").([]any); ok {
			am.HasEfforts, am.Efforts = true, jsStrings(l)
		}
		out = append(out, am)
	}
	return out
}

// AgyListedModels is agyListedModels: `agy models`, "Fetching…" then an
// `id<TAB>name` line each.
func AgyListedModels(text string) []AgentModel {
	out := []AgentModel{}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 {
			continue
		}
		id := strings.TrimFunc(line[:tab], jsonx.IsJSSpace)
		label := strings.TrimFunc(line[tab+1:], jsonx.IsJSSpace)
		if id == "" || strings.IndexFunc(id, jsonx.IsJSSpace) >= 0 || seen[id] {
			continue
		}
		seen[id] = true
		m := AgentModel{ID: id}
		if label != id {
			m.Label = label
		}
		out = append(out, m)
	}
	return out
}

// GrokCatalogModels is grokCatalogModels: Grok Build's catalog, its models
// (not the hidden ones) with their own reasoning levels.
func GrokCatalogModels(text []byte) []AgentModel {
	out := []AgentModel{}
	v, err := jsonx.Parse(text)
	if err != nil {
		return out
	}
	models := objOf(ccGet(v, "models"))
	if models == nil {
		return out
	}
	for _, key := range models.Keys() {
		info := objOf(ccGet(models.Val(key), "info"))
		if info == nil || info.Val("hidden") == true {
			continue
		}
		id, _ := info.Val("id").(string)
		if id == "" {
			id = key
		}
		m := AgentModel{ID: id}
		if name, _ := info.Val("name").(string); name != id {
			m.Label = name
		}
		m.Description, _ = info.Val("description").(string)
		levels := asAnyList(info.Val("reasoning_efforts"))
		switch {
		case info.Val("supports_reasoning_effort") == false:
			m.HasEfforts, m.Efforts = true, []string{}
		case len(levels) > 0:
			m.HasEfforts, m.Efforts = true, []string{}
			for _, l := range levels {
				e, _ := ccGet(l, "value").(string)
				if e == "" {
					e, _ = ccGet(l, "id").(string)
				}
				if e != "" {
					m.Efforts = append(m.Efforts, e)
				}
				if ccGet(l, "default") == true && m.DefaultEffort == "" {
					m.DefaultEffort, _ = ccGet(l, "value").(string)
				}
			}
			m.Efforts = OrderEfforts(m.Efforts)
		}
		if m.DefaultEffort == "" {
			m.DefaultEffort, _ = info.Val("reasoning_effort").(string)
		}
		if len(m.Efforts) == 0 {
			m.DefaultEffort = ""
		}
		out = append(out, m)
	}
	return out
}

// grokHomeDir is grokHomeDir(): $GROK_HOME, else ~/.grok.
func grokHomeDir(env map[string]string, home string) string {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if raw := jsonx.TrimJS(env["GROK_HOME"]); raw != "" {
		return expandConfigHome(raw, home)
	}
	return filepath.Join(home, ".grok")
}

// grokCatalogPath is grokCatalogPath(): $GROK_HOME/models_cache.json, else ~/.grok/models_cache.json.
func grokCatalogPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(grokHomeDir(map[string]string{"GROK_HOME": os.Getenv("GROK_HOME")}, h), "models_cache.json")
}

// grokConfigPath is grokConfigPath(): $GROK_HOME/config.toml, else ~/.grok/config.toml.
func grokConfigPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(grokHomeDir(map[string]string{"GROK_HOME": os.Getenv("GROK_HOME")}, h), "config.toml")
}

const piModelsTTL = 5 * time.Minute

type piModelsRun struct {
	at     time.Time
	done   chan struct{}
	models []AgentModel
}

// modelsState is GET /api/herdr/models' cache of what the agents' own
// commands list and, for tests, what it runs and reads.
type modelsState struct {
	mu   sync.Mutex
	runs map[string]*piModelsRun
	// listPi runs `pi --list-models` and list any other command (nil: the
	// real ones); codexCatalog is codexCatalogPath() and grokCatalog
	// grokCatalogPath() (nil: the real ones).
	listPi       func() (string, error)
	list         func(name string, args ...string) (string, error)
	codexCatalog func() string
	grokCatalog  func() string
	grokConfig   func() string
	// roots is where agents' configs are read for `current` (nil: this
	// server's environment and home).
	roots func(cwd string) AgentConfigRoots
}

func runListCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	worktreeProcAttr(cmd)
	out, err := cmd.Output()
	if len(out) > 8<<20 {
		out = out[:8<<20]
	}
	return string(out), err
}

// codexCatalogPath is codexCatalogPath(): $CODEX_HOME/models_cache.json.
func codexCatalogPath() string {
	home := jsonx.TrimJS(os.Getenv("CODEX_HOME"))
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".codex")
	}
	return filepath.Join(home, "models_cache.json")
}

// listedModels is listedModels(): what an agent's own command lists, kept
// 5 minutes; an empty list isn't kept, as the agent may be set up a minute
// later.
func (s *Service) listedModels(parse func(string) []AgentModel, name string, args ...string) []AgentModel {
	m := &s.models
	key := strings.Join(append([]string{name}, args...), " ")
	m.mu.Lock()
	if run := m.runs[key]; run != nil && s.clock().Sub(run.at) < piModelsTTL {
		m.mu.Unlock()
		<-run.done
		return run.models
	}
	run := &piModelsRun{at: s.clock(), done: make(chan struct{})}
	if m.runs == nil {
		m.runs = map[string]*piModelsRun{}
	}
	m.runs[key] = run
	list := func() (string, error) {
		if m.list != nil {
			return m.list(name, args...)
		}
		return runListCommand(name, args...)
	}
	if name == "pi" && m.listPi != nil {
		list = m.listPi
	}
	m.mu.Unlock()
	out, err := list()
	if err != nil && out == "" {
		run.models = []AgentModel{}
	} else {
		run.models = parse(out)
	}
	m.mu.Lock()
	if len(run.models) == 0 && m.runs[key] == run {
		delete(m.runs, key)
	}
	m.mu.Unlock()
	close(run.done)
	return run.models
}

// piModels is piModels(): pi's list, kept 5 minutes.
func (s *Service) piModels() []AgentModel {
	return s.listedModels(PiListedModels, "pi", "--list-models")
}

// AgentModels is agentModels: the models agent can start on here, empty
// when it has no list.
func (s *Service) AgentModels(agent string) []AgentModel {
	switch agent {
	case "claude":
		return claudeModels
	case "codex":
		path := codexCatalogPath()
		if s.models.codexCatalog != nil {
			path = s.models.codexCatalog()
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return []AgentModel{}
		}
		return CodexCatalogModels(b)
	case "pi":
		return s.piModels()
	case "omp":
		return s.listedModels(OmpListedModels, "omp", "models", "--json")
	case "agy":
		return s.listedModels(AgyListedModels, "agy", "models")
	case "grok":
		catPath := grokCatalogPath()
		cfgPath := grokConfigPath()
		if s.models.grokCatalog != nil {
			catPath = s.models.grokCatalog()
			cfgPath = filepath.Join(filepath.Dir(catPath), "config.toml")
		}
		if s.models.grokConfig != nil {
			cfgPath = s.models.grokConfig()
		}
		var catalog []AgentModel
		if b, err := os.ReadFile(catPath); err == nil {
			catalog = GrokCatalogModels(b)
		}
		if b, err := os.ReadFile(cfgPath); err == nil {
			return GrokConfigModels(catalog, string(b))
		}
		if catalog == nil {
			return []AgentModel{}
		}
		return catalog
	}
	return []AgentModel{}
}

// agentLaunchJS is agentLaunch(): the route's answer, the models with the
// levels the agent takes and the arguments that start it on them; an agent
// with no launch can't be started on a pick.
func (s *Service) agentLaunchJS(agent, cwd string) *jsonx.Object {
	list := s.AgentModels(agent)
	models := make([]any, 0, len(list))
	for _, m := range list {
		models = append(models, m.JS())
	}
	roots := liveConfigRoots
	if s.models.roots != nil {
		roots = s.models.roots
	}
	cur := AgentCurrentWithModels(agent, roots(cwd), list).JS()
	l, ok := agentLaunches[agent]
	if !ok {
		out := obj("models", models, "efforts", []any{})
		if cur != nil {
			out.Set("current", cur)
		}
		return out
	}
	launch := jsonx.NewObject()
	if l.model != nil {
		launch.Set("model", anyStrings(l.model))
	}
	if l.effort != nil {
		launch.Set("effort", anyStrings(l.effort))
	}
	out := obj("models", models, "efforts", anyStrings(l.efforts), "launch", launch)
	if cur != nil {
		out.Set("current", cur)
	}
	return out
}

// agentModelsRoute is GET /api/herdr/models?agent=: the models an agent
// can start on here (the default agent's without one).
func (s *Service) agentModelsRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := paneQuery(r)
	if !ok {
		return httpx.ErrDefer
	}
	agent := q["agent"]
	if agent == "" {
		agent = s.defaultAgent(r.Context())
	}
	// `current` reads the chat's folder (cwd=, absolute) for its project settings.
	cwd := q["cwd"]
	if !filepath.IsAbs(cwd) {
		cwd = ""
	}
	httpx.JSON(w, r, http.StatusOK, s.agentLaunchJS(agent, cwd))
	return nil
}
