package herdr

import (
	"errors"
	"net/http/httptest"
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
	text := `{"models":[{"slug":"gpt-6.2-sol","display_name":"GPT-6.2-Sol","visibility":"list"},{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide"},{"slug":"gpt-6-luna","display_name":"gpt-6-luna","visibility":"list"},{"slug":"gpt-old"},7,null]}`
	if got := CodexCatalogModels([]byte(text)); !reflect.DeepEqual(got, []AgentModel{{ID: "gpt-6.2-sol", Label: "GPT-6.2-Sol"}, {ID: "gpt-6-luna"}, {ID: "gpt-old"}}) {
		t.Fatal(got)
	}
	if got := CodexCatalogModels([]byte("not json")); len(got) != 0 {
		t.Fatal(got)
	}
	// pi's table as provider/model.
	table := strings.Join([]string{
		"provider      model                 context  max-out  thinking  images",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"openrouter    z-ai/glm-5            200K     64K      yes       no\r",
		"anthropic     claude-opus-5-5       1M       128K     yes       yes",
		"",
	}, "\n")
	if got := PiListedModels(table); !reflect.DeepEqual(got, []AgentModel{
		{ID: "anthropic/claude-opus-5-5", Label: "claude-opus-5-5", Group: "anthropic"},
		{ID: "openrouter/z-ai/glm-5", Label: "z-ai/glm-5", Group: "openrouter"},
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
		"":             `{"models":[{"id":"opus"},{"id":"sonnet"},{"id":"haiku"},{"id":"fable"},{"id":"opusplan"},{"id":"opus[1m]"},{"id":"sonnet[1m]"}]}`,
		"?agent=codex": `{"models":[{"id":"gpt-6.2-sol","label":"GPT-6.2-Sol"},{"id":"gpt-6-luna"},{"id":"gpt-old"}]}`,
		"?agent=grok":  `{"models":[]}`,
		"?agent=pi":    `{"models":[]}`,
	} {
		if got := get(q); got != want {
			t.Errorf("%q: %s", q, got)
		}
	}
	// A failed list isn't kept; a good one is, for 5 minutes.
	answer = table
	want := `{"models":[{"id":"anthropic/claude-opus-5-5","label":"claude-opus-5-5","group":"anthropic"},{"id":"openrouter/z-ai/glm-5","label":"z-ai/glm-5","group":"openrouter"}]}`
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
	if got := get("?agent=codex"); got != `{"models":[]}` {
		t.Fatal(got)
	}

	src := readNodeSource(t, "agent-models.ts")
	for _, line := range []string{
		"const CLAUDE_MODELS: AgentModel[] = ['opus', 'sonnet', 'haiku', 'fable', 'opusplan', 'opus[1m]', 'sonnet[1m]'].map(id => ({ id }));",
		"if (typeof o.slug !== 'string' || !o.slug || (o.visibility !== undefined && o.visibility !== 'list')) continue;",
		"out.push({ id: o.slug, ...(typeof o.display_name === 'string' && o.display_name !== o.slug ? { label: o.display_name } : {}) });",
		"const [provider, model] = line.trim().split(/\\s+/);",
		"const PI_TTL_MS = 5 * 60_000;",
		"execFile('pi', ['--list-models'], { timeout: 20_000, maxBuffer: 8 << 20, windowsHide: true, shell: process.platform === 'win32' }, (err, stdout) =>",
		"resolve(err && !stdout ? [] : piListedModels(String(stdout)))",
		"if (!m.length && piCache?.models === models) piCache = null;",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("agent-models.ts no longer has %q", line)
		}
	}
	if idx := readNodeSource(t, "index.ts"); !strings.Contains(idx, "res.json({ models: await agentModels(String(req.query.agent ?? '') || defaultAgentOf(options)) });") {
		t.Error("index.ts /api/herdr/models changed")
	}
}
