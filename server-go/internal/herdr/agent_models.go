package herdr

// The models a coding agent can be started on (`--model`) on this computer,
// for a board's Model list (electron/herdr/agent-models.ts and GET
// /api/herdr/models):
//
//	claude  Claude Code's `/model` aliases
//	codex   the models Codex's own catalog lists ($CODEX_HOME/models_cache.json)
//	pi      `pi --list-models`: provider/model for every provider pi can use
//
// Any other agent has no list, and the field stays free text.

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AgentModel is AgentModel: what `--model` takes, the model's own name
// where it is nicer than its id, and the group it is listed under (pi's
// provider). "" is undefined.
type AgentModel struct {
	ID, Label, Group string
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
	return o
}

var claudeModels = []AgentModel{{ID: "opus"}, {ID: "sonnet"}, {ID: "haiku"}, {ID: "fable"}, {ID: "opusplan"}, {ID: "opus[1m]"}, {ID: "sonnet[1m]"}}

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
		out = append(out, AgentModel{ID: slug, Label: label})
	}
	return out
}

// PiListedModels is piListedModels: `pi --list-models`' table, a header
// then `provider  model  context …` rows.
func PiListedModels(text string) []AgentModel {
	out := []AgentModel{}
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.FieldsFunc(strings.TrimSuffix(line, "\r"), jsonx.IsJSSpace)
		if len(f) < 2 || (f[0] == "provider" && f[1] == "model") {
			continue
		}
		id := f[0] + "/" + f[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, AgentModel{ID: id, Label: f[1], Group: f[0]})
	}
	return out
}

const piModelsTTL = 5 * time.Minute

type piModelsRun struct {
	at     time.Time
	done   chan struct{}
	models []AgentModel
}

// modelsState is GET /api/herdr/models' pi cache and, for tests, what it
// runs and reads.
type modelsState struct {
	mu sync.Mutex
	pi *piModelsRun
	// listPi runs `pi --list-models` (nil: the real one); codexCatalog is
	// codexCatalogPath() (nil: $CODEX_HOME or ~/.codex).
	listPi       func() (string, error)
	codexCatalog func() string
}

func runPiListModels() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pi", "--list-models")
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

// piModels is piModels(): pi's list, kept 5 minutes; an empty one isn't
// kept, as pi may be set up a minute later.
func (s *Service) piModels() []AgentModel {
	m := &s.models
	m.mu.Lock()
	if run := m.pi; run != nil && s.clock().Sub(run.at) < piModelsTTL {
		m.mu.Unlock()
		<-run.done
		return run.models
	}
	run := &piModelsRun{at: s.clock(), done: make(chan struct{})}
	m.pi = run
	list := m.listPi
	m.mu.Unlock()
	if list == nil {
		list = runPiListModels
	}
	out, err := list()
	if err != nil && out == "" {
		run.models = []AgentModel{}
	} else {
		run.models = PiListedModels(out)
	}
	m.mu.Lock()
	if len(run.models) == 0 && m.pi == run {
		m.pi = nil
	}
	m.mu.Unlock()
	close(run.done)
	return run.models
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
	}
	return []AgentModel{}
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
	list := s.AgentModels(agent)
	out := make([]any, 0, len(list))
	for _, m := range list {
		out = append(out, m.JS())
	}
	httpx.JSON(w, r, http.StatusOK, obj("models", out))
	return nil
}
