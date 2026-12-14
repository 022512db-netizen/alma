package herdr

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAgentModels(t *testing.T) {
	// Codex's catalog: the listed models, not the hidden ones.
	text := `{"models":[{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list","description":"Fast.","default_reasoning_level":"low","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},null]},{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide"},{"slug":"gpt-6-luna","display_name":"gpt-6-luna","visibility":"list"},{"slug":"gpt-old"},7,null]}`
	if got := CodexCatalogModels([]byte(text)); !reflect.DeepEqual(got, []AgentModel{
		{ID: "gpt-6.2-sol", Label: "GPT-6.2-Sol", Description: "Fast.", Efforts: []string{"low", "high"}, HasEfforts: true, DefaultEffort: "low"},
		{ID: "gpt-6-luna"}, {ID: "gpt-old"},
	}) {
		t.Fatal(got)
	}
	if got := CodexCatalogModels([]byte("not json")); len(got) != 0 {
		t.Fatal(got)
	}
	// pi's table as provider/model.
	table := strings.Join([]string{
		"provider      model                 context  max-out  thinking  images",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"openrouter    z-ai/glm-5            200K     64K      no        no\r",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"",
	}, "\n")
	if got := PiListedModels(table); !reflect.DeepEqual(got, []AgentModel{
		{ID: "anthropic/claude-opus-5-5", Label: "claude-opus-5-5", Group: "anthropic"},
		{ID: "openrouter/z-ai/glm-5", Label: "z-ai/glm-5", Group: "openrouter", Efforts: []string{}, HasEfforts: true},
	}) {
		t.Fatal(got)
	}
	// omp's JSON by selector, chat models only.
	ompOut := `warming up
{"models":[{"provider":"magpie","kind":"chat","id":"agy-tui/opus","selector":"magpie/agy-tui/opus","name":"Opus","reasoning":true,"thinking":["low","high"]},{"provider":"magpie","kind":"chat","id":"orch","selector":"magpie/orch","name":"Orchestrator","reasoning":false,"thinking":[]},{"provider":"magpie","kind":"image","id":"img","selector":"magpie/img"}]}`
	if got := OmpListedModels(ompOut); !reflect.DeepEqual(got, []AgentModel{
		{ID: "magpie/agy-tui/opus", Label: "Opus", Group: "magpie", Efforts: []string{"low", "high"}, HasEfforts: true},
		{ID: "magpie/orch", Label: "Orchestrator", Group: "magpie", Efforts: []string{}, HasEfforts: true},
	}) {
		t.Fatal(got)
	}
	if got := OmpListedModels("nope"); len(got) != 0 {
		t.Fatal(got)
	}
	// agy's id<TAB>name lines.
	if got := AgyListedModels("Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nbad line\nx\tx\r\n"); !reflect.DeepEqual(got, []AgentModel{
		{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"}, {ID: "x"},
	}) {
		t.Fatal(got)
	}
	// Grok Build's catalog in its order, levels least first, not the hidden ones.
	grok := `{"models":{"grok-4.7":{"info":{"id":"grok-4.7","name":"Grok 4.7","description":"Latest","supports_reasoning_effort":true,"reasoning_efforts":[{"value":"high","default":true},{"value":"low","default":false}]}},"hidden":{"info":{"id":"hidden","hidden":true}},"fast":{"info":{"id":"grok-fast","name":"grok-fast","supports_reasoning_effort":false}}}}`
	if got := GrokCatalogModels([]byte(grok)); !reflect.DeepEqual(got, []AgentModel{
		{ID: "grok-4.7", Label: "Grok 4.7", Description: "Latest", Efforts: []string{"low", "high"}, HasEfforts: true, DefaultEffort: "high"},
		{ID: "grok-fast", Efforts: []string{}, HasEfforts: true},
	}) {
		t.Fatal(got)
	}

	dir := t.TempDir()
	catalog := filepath.Join(dir, "models_cache.json")
	os.WriteFile(catalog, []byte(text), 0o644)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var runs atomic.Int32
	answer := ""
	s := &Service{DataDir: dir, now: func() time.Time { return now }}
	s.models.codexCatalog = func() string { return catalog }
	none := ""
	s.models.roots = func(cwd string) AgentConfigRoots {
		return AgentConfigRoots{Env: map[string]string{}, Home: filepath.Join(dir, "home"), Cwd: cwd, Managed: &none}
	}
	s.models.grokCatalog = func() string { return filepath.Join(dir, "no-grok.json") }
	s.models.list = func(name string, args ...string) (string, error) {
		switch name {
		case "agy":
			return "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\n", nil
		}
		return "", errors.New("spawn " + name + " ENOENT")
	}
	s.models.listPi = func() (string, error) {
		runs.Add(1)
		if answer == "" {
			return "", errors.New("spawn pi ENOENT")
		}
		return answer, nil
	}
	get := func(q string) string {
		w := httptest.NewRecorder()
		if err := s.agentModelsRoute(w, httptest.NewRequest("GET", "/api/herdr/models"+q, nil), nil, false); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(w.Body.String())
	}
	for q, want := range map[string]string{
		"":                `{"models":[{"id":"opus","label":"Opus"},{"id":"sonnet","label":"Sonnet"},{"id":"haiku","label":"Haiku"},{"id":"fable","label":"Fable"},{"id":"opusplan","label":"Opus Plan Mode"},{"id":"opus[1m]","label":"Opus (1M context)"},{"id":"sonnet[1m]","label":"Sonnet (1M context)"}],"efforts":["low","medium","high","xhigh","max"],"launch":{"model":["--model","{model}"],"effort":["--effort","{effort}"]}}`,
		"?agent=codex":    `{"models":[{"id":"gpt-6.2-sol","label":"GPT-6.2-Sol","description":"Fast.","efforts":["low","high"],"defaultEffort":"low"},{"id":"gpt-6-luna"},{"id":"gpt-old"}],"efforts":["low","medium","high","xhigh"],"launch":{"model":["-m","{model}"],"effort":["-c","model_reasoning_effort={effort}"]}}`,
		"?agent=grok":     `{"models":[],"efforts":["low","medium","high","xhigh"],"launch":{"model":["-m","{model}"],"effort":["--reasoning-effort","{effort}"]}}`,
		"?agent=pi":       `{"models":[],"efforts":["off","minimal","low","medium","high","xhigh","max"],"launch":{"model":["--model","{model}"],"effort":["--thinking","{effort}"]}}`,
		"?agent=agy":      `{"models":[{"id":"gemini-4-neon-high","label":"Gemini 4 Neon (High)"}],"efforts":["low","medium","high","xhigh","max"],"launch":{"model":["--model","{model}"],"effort":["--effort","{effort}"]}}`,
		"?agent=omp":      `{"models":[],"efforts":["off","minimal","low","medium","high","xhigh","max"],"launch":{"model":["--model","{model}"],"effort":["--thinking","{effort}"]}}`,
		"?agent=opencode": `{"models":[],"efforts":[]}`,
	} {
		if got := get(q); got != want {
			t.Errorf("%q: %s", q, got)
		}
	}
	// A failed list isn't kept; a good one is, for 5 minutes.
	answer = table
	want := `{"models":[{"id":"anthropic/claude-opus-5-5","label":"claude-opus-5-5","group":"anthropic"},{"id":"openrouter/z-ai/glm-5","label":"z-ai/glm-5","group":"openrouter","efforts":[]}],"efforts":["off","minimal","low","medium","high","xhigh","max"],"launch":{"model":["--model","{model}"],"effort":["--thinking","{effort}"]}}`
	if got := get("?agent=pi"); got != want || runs.Load() != 2 {
		t.Fatal(got, runs.Load())
	}
	get("?agent=pi")
	now = now.Add(4 * time.Minute)
	get("?agent=pi")
	if runs.Load() != 2 {
		t.Fatal(runs.Load())
	}
	now = now.Add(2 * time.Minute)
	get("?agent=pi")
	if runs.Load() != 3 {
		t.Fatal(runs.Load())
	}
	s.models.codexCatalog = func() string { return filepath.Join(dir, "none.json") }
	if got := get("?agent=codex"); !strings.HasPrefix(got, `{"models":[],`) {
		t.Fatal(got)
	}

	src := readNodeSource(t, "agent-models.ts")
	for _, line := range []string{
		"{ id: 'opusplan', label: 'Opus Plan Mode' },",
		"{ id: 'sonnet[1m]', label: 'Sonnet (1M context)' },",
		"if (typeof o.slug !== 'string' || !o.slug || (o.visibility !== undefined && o.visibility !== 'list')) continue;",
		"...(levels ? { efforts: levels } : {}),",
		"out.push({ id, label: model, group: provider, ...(thinking > 1 && cols[thinking] === 'no' ? { efforts: [] } : {}) });",
		"const LIST_TTL_MS = 5 * 60_000;",
		"execFile(cmd, args, { timeout: 20_000, maxBuffer: 8 << 20, windowsHide: true, shell: process.platform === 'win32' }, (err, stdout) =>",
		"if (!m.length && listCache.get(key)?.models === models) listCache.delete(key);",
		"return listedModels('omp', ['models', '--json'], ompListedModels);",
		"return listedModels('agy', ['models'], agyListedModels);",
		"codex: { efforts: ['low', 'medium', 'high', 'xhigh'], model: ['-m', '{model}'], effort: ['-c', 'model_reasoning_effort={effort}'] },",
		"grok: { efforts: ['low', 'medium', 'high', 'xhigh'], model: ['-m', '{model}'], effort: ['--reasoning-effort', '{effort}'] },",
		"const EFFORT_ORDER = ['off', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("agent-models.ts no longer has %q", line)
		}
	}
	// The folder's settings count, and what it starts on is in the answer.
	os.MkdirAll(filepath.Join(dir, "home", ".claude"), 0o755)
	os.WriteFile(filepath.Join(dir, "home", ".claude", "settings.json"), []byte(`{"model":"opus","effortLevel":"High"}`), 0o644)
	proj := filepath.Join(dir, "proj")
	os.MkdirAll(filepath.Join(proj, ".claude"), 0o755)
	os.WriteFile(filepath.Join(proj, ".claude", "settings.local.json"), []byte(`{"model":"sonnet"}`), 0o644)
	if got := get("?agent=claude"); !strings.HasSuffix(got, `"current":{"model":"opus","effort":"high"}}`) {
		t.Error(got)
	}
	if got := get("?agent=claude&cwd=" + url.QueryEscape(proj)); !strings.HasSuffix(got, `"current":{"model":"sonnet","effort":"high"}}`) {
		t.Error(got)
	}
	if got := get("?agent=claude&cwd=rel"); !strings.HasSuffix(got, `"current":{"model":"opus","effort":"high"}}`) {
		t.Error(got)
	}
	os.MkdirAll(filepath.Join(dir, "home", ".pi", "agent"), 0o755)
	os.WriteFile(filepath.Join(dir, "home", ".pi", "agent", "settings.json"), []byte(`{"defaultProvider":"magpie","defaultModel":"auto/gemini-4-neon","defaultThinkingLevel":"xhigh"}`), 0o644)
	os.MkdirAll(filepath.Join(proj, ".pi"), 0o755)
	os.WriteFile(filepath.Join(proj, ".pi", "settings.json"), []byte(`{"defaultModel":"auto/claude-opus-5-5","modelThinkingLevels":{"magpie/auto/claude-opus-5-5":"low"}}`), 0o644)
	if got := get("?agent=pi"); !strings.HasSuffix(got, `"current":{"model":"magpie/auto/gemini-4-neon","effort":"xhigh"}}`) {
		t.Error(got)
	}
	if got := get("?agent=pi&cwd=" + url.QueryEscape(proj)); !strings.HasSuffix(got, `"current":{"model":"magpie/auto/claude-opus-5-5","effort":"low"}}`) {
		t.Error(got)
	}
	os.MkdirAll(filepath.Join(dir, "home", ".omp", "agent"), 0o755)
	os.WriteFile(filepath.Join(dir, "home", ".omp", "agent", "config.yml"), []byte("modelRoles:\n  default: magpie/auto/gemini-4-neon\n"), 0o644)
	if got := get("?agent=omp"); !strings.HasSuffix(got, `"current":{"model":"magpie/auto/gemini-4-neon","effort":"high"}}`) {
		t.Error(got)
	}
	os.MkdirAll(filepath.Join(dir, "home", ".gemini", "antigravity-cli"), 0o755)
	os.WriteFile(filepath.Join(dir, "home", ".gemini", "antigravity-cli", "settings.json"), []byte(`{"model":"Gemini 4 Neon (High)"}`), 0o644)
	if got := get("?agent=agy"); !strings.HasSuffix(got, `"current":{"model":"gemini-4-neon-high","effort":"high"}}`) {
		t.Error(got)
	}
	os.MkdirAll(filepath.Join(dir, "home", ".config", "opencode"), 0o755)
	os.WriteFile(filepath.Join(dir, "home", ".config", "opencode", "opencode.json"), []byte(`{"model":"magpie/auto/deepseek-v4.1-flash"}`), 0o644)
	if got := get("?agent=opencode"); !strings.HasSuffix(got, `"current":{"model":"magpie/auto/deepseek-v4.1-flash"}}`) {
		t.Error(got)
	}
	for _, line := range []string{
		"...(current.model || current.effort ? { current } : {}),",
		"if (agent === 'codex') return codexCurrent(roots);",
		"if (agent === 'pi') return piCurrent(roots);",
		"if (agent === 'omp') return ompCurrent(roots);",
		"if (agent === 'agy') return agyCurrent(roots, models);",
		"if (agent === 'grok') return grokCurrent(roots, models);",
		"if (agent === 'opencode') return opencodeCurrent(roots);",
		"const agentDir = envDir ? expandHome(envDir, home) : path.join(home, '.pi', 'agent');",
		"const model = defaultProvider && defaultModel ? `${defaultProvider}/${defaultModel}` : undefined;",
		"const effort = (model ? modelThinkingLevels.get(model) : undefined) || defaultThinkingLevel || (model ? 'medium' : undefined);",
		"const prof = profile ? merged.get(`profiles.${profile}`) : undefined;",
		"const effort = (prof?.get('model_reasoning_effort') ?? top.get('model_reasoning_effort'))?.trim().toLowerCase() || undefined;",
		"const configDir = customDir ? expandHome(customDir, home) : path.join(home, '.claude');",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("agent-models.ts no longer has %q", line)
		}
	}
	if idx := readNodeSource(t, "index.ts"); !strings.Contains(idx, "const cwd = path.isAbsolute(asked) ? asked : null;\n        res.json(await agentLaunch(String(req.query.agent ?? '') || defaultAgentOf(options), { cwd }));") {
		t.Error("index.ts /api/herdr/models changed")
	}
}
