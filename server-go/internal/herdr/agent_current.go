package herdr

// What a coding agent starts on with no flags, as its own config says, for
// GET /api/herdr/models' `current` (electron/herdr/agent-models.ts
// agentCurrent), so a new chat names its model rather than "Default".

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// AgentCurrent is a model and a thinking level an agent's config starts it
// on; "" when unknown.
type AgentCurrent struct {
	Model, Effort string
}

// JS is the answer's `current`, nil when nothing is known.
func (c AgentCurrent) JS() *jsonx.Object {
	if c.Model == "" && c.Effort == "" {
		return nil
	}
	o := jsonx.NewObject()
	if c.Model != "" {
		o.Set("model", c.Model)
	}
	if c.Effort != "" {
		o.Set("effort", c.Effort)
	}
	return o
}

// AgentConfigRoots is where an agent's config is read from: the server's
// environment and home, the chat's folder and Claude's managed settings
// (Managed nil: the platform's).
type AgentConfigRoots struct {
	Env     map[string]string
	Home    string
	Cwd     string
	Managed *string
}

func liveConfigRoots(cwd string) AgentConfigRoots {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	home, _ := os.UserHomeDir()
	return AgentConfigRoots{Env: env, Home: home, Cwd: cwd}
}

var (
	reTomlTable = regexp.MustCompile(`^\[\s*([^\[\]]+?)\s*\]\s*(?:#.*)?$`)
	reTomlKV    = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*=\s*(?:"((?:[^"\\]|\\.)*)"|'([^']*)')\s*(?:#.*)?$`)
	reTomlEsc   = regexp.MustCompile(`\\(.)`)
	reTomlQuote = regexp.MustCompile(`^"(.*)"$`)
)

// TomlStrings is tomlStrings: the top-level `key = "value"` pairs of a TOML
// file ("") and those of each `[table]` under its dotted name.
func TomlStrings(text string) map[string]map[string]string {
	out := map[string]map[string]string{"": {}}
	table := ""
	for _, raw := range regexp.MustCompile(`\r?\n`).Split(text, -1) {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := reTomlTable.FindStringSubmatch(line); m != nil {
			parts := strings.Split(m[1], ".")
			for i, p := range parts {
				parts[i] = reTomlQuote.ReplaceAllString(strings.TrimSpace(p), "$1")
			}
			table = strings.Join(parts, ".")
			if out[table] == nil {
				out[table] = map[string]string{}
			}
			continue
		}
		if strings.HasPrefix(line, "[") {
			table = "\x00" // an array of tables: not read
			continue
		}
		m := reTomlKV.FindStringSubmatchIndex(line)
		if m == nil || table == "\x00" {
			continue
		}
		key := line[m[2]:m[3]]
		var v string
		if m[4] >= 0 {
			v = reTomlEsc.ReplaceAllString(line[m[4]:m[5]], "$1")
		} else {
			v = line[m[6]:m[7]]
		}
		if t := out[table]; t != nil {
			t[key] = v
		}
	}
	return out
}

// CodexCurrent is codexCurrent: `model` and `model_reasoning_effort` from
// $CODEX_HOME/config.toml, then the folder's .codex/config.toml, a
// `profile` set there taking its [profiles.<name>] values over the rest.
func CodexCurrent(r AgentConfigRoots) AgentCurrent {
	home := jsonx.TrimJS(r.Env["CODEX_HOME"])
	if home == "" {
		home = filepath.Join(r.Home, ".codex")
	}
	files := []string{filepath.Join(home, "config.toml")}
	if r.Cwd != "" {
		files = append(files, filepath.Join(r.Cwd, ".codex", "config.toml"))
	}
	// The files merge key by key, the folder's last; a profile is looked up
	// once, in the merged tables.
	merged := map[string]map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for table, kv := range TomlStrings(string(b)) {
			if merged[table] == nil {
				merged[table] = map[string]string{}
			}
			for k, v := range kv {
				merged[table][k] = v
			}
		}
	}
	top := merged[""]
	var prof map[string]string
	if p := strings.TrimSpace(top["profile"]); p != "" {
		prof = merged["profiles."+p]
	}
	pick := func(key string) string {
		if v, ok := prof[key]; ok {
			return strings.TrimSpace(v)
		}
		return strings.TrimSpace(top[key])
	}
	return AgentCurrent{Model: pick("model"), Effort: strings.ToLower(pick("model_reasoning_effort"))}
}

// ClaudeCurrent is claudeCurrent: the start model and effort Claude Code's
// settings and environment give a session with no --model / --effort.
func ClaudeCurrent(r AgentConfigRoots) AgentCurrent {
	dir := jsonx.TrimJS(r.Env["CLAUDE_CONFIG_DIR"])
	if dir == "" {
		dir = filepath.Join(r.Home, ".claude")
	}
	managed := herdrtranscript.ManagedSettingsPath(runtime.GOOS)
	if r.Managed != nil {
		managed = *r.Managed
	}
	c, err := herdrtranscript.ModelConfigOf(r.Env, herdrtranscript.SettingsLayers(dir, r.Cwd, managed), nil, nil)
	if err != nil || c == nil {
		return AgentCurrent{}
	}
	var out AgentCurrent
	if c.Start != nil {
		out.Model = *c.Start
	}
	if c.Effort != nil {
		out.Effort = *c.Effort
	}
	return out
}

func expandConfigHome(raw, home string) string {
	if raw == "~" {
		return home
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		return filepath.Join(home, raw[2:])
	}
	return raw
}

func readJSONObject(file string) map[string]any {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}

// PiCurrent is piCurrent: `defaultProvider` + `defaultModel` (joined as
// `provider/model`, as `pi --list-models` lists them) and
// `modelThinkingLevels["provider/model"]` over `defaultThinkingLevel`, from
// $PI_CODING_AGENT_DIR/settings.json (else ~/.pi/agent/settings.json), then
// the folder's .pi/settings.json.
func PiCurrent(r AgentConfigRoots) AgentCurrent {
	home := r.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	agentDir := jsonx.TrimJS(r.Env["PI_CODING_AGENT_DIR"])
	if agentDir != "" {
		agentDir = expandConfigHome(agentDir, home)
	} else {
		agentDir = filepath.Join(home, ".pi", "agent")
	}
	files := []string{filepath.Join(agentDir, "settings.json")}
	if r.Cwd != "" {
		files = append(files, filepath.Join(r.Cwd, ".pi", "settings.json"))
	}
	var defaultProvider, defaultModel, defaultThinkingLevel string
	modelThinkingLevels := map[string]string{}
	for _, f := range files {
		obj := readJSONObject(f)
		if obj == nil {
			continue
		}
		if v, ok := obj["defaultProvider"]; ok {
			if s, ok := v.(string); ok {
				defaultProvider = strings.TrimSpace(s)
			} else {
				defaultProvider = ""
			}
		}
		if v, ok := obj["defaultModel"]; ok {
			if s, ok := v.(string); ok {
				defaultModel = strings.TrimSpace(s)
			} else {
				defaultModel = ""
			}
		}
		if v, ok := obj["defaultThinkingLevel"]; ok {
			if s, ok := v.(string); ok {
				defaultThinkingLevel = strings.ToLower(strings.TrimSpace(s))
			} else {
				defaultThinkingLevel = ""
			}
		}
		if v, ok := obj["modelThinkingLevels"]; ok {
			if mtl, ok := v.(map[string]any); ok {
				for k, raw := range mtl {
					if s, ok := raw.(string); ok {
						if lv := strings.ToLower(strings.TrimSpace(s)); lv != "" {
							modelThinkingLevels[k] = lv
							continue
						}
					}
					delete(modelThinkingLevels, k)
				}
			} else {
				modelThinkingLevels = map[string]string{}
			}
		}
	}
	var model string
	if defaultProvider != "" && defaultModel != "" {
		model = defaultProvider + "/" + defaultModel
	}
	effort := defaultThinkingLevel
	if model != "" {
		if perModel := modelThinkingLevels[model]; perModel != "" {
			effort = perModel
		}
	}
	return AgentCurrent{Model: model, Effort: effort}
}

// AgentCurrentOf is agentCurrent: what agent starts on with no flags.
func AgentCurrentOf(agent string, r AgentConfigRoots) AgentCurrent {
	switch agent {
	case "claude":
		return ClaudeCurrent(r)
	case "codex":
		return CodexCurrent(r)
	case "pi":
		return PiCurrent(r)
	}
	return AgentCurrent{}
}
