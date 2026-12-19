package acpsession

import (
	"path/filepath"
	"strconv"
	"strings"
)

// G357: claudeCodeAutoCompactWindow (acp-context-window.ts). Where Claude
// Code compacts a model on its own, as the user configured it: the
// CLAUDE_CODE_AUTO_COMPACT_WINDOW variable (environment, then the env
// block of its settings.json), then modelSettings.<model>.autoCompactWindow
// (the id trimmed and lowercased, without a trailing [1m]), then the
// top-level autoCompactWindow. Not ok when none is a token count.

// claudeSettingsFile is claudeSettingsFile: $CLAUDE_CONFIG_DIR (trimmed)
// or ~/.claude, then settings.json.
func claudeSettingsFile(getenv func(string) string, homeDir string) string {
	dir := jsTrim(getenv("CLAUDE_CONFIG_DIR"))
	if dir == "" {
		dir = filepath.Join(homeDir, ".claude")
	}
	return filepath.Join(dir, "settings.json")
}

// ClaudeCodeAutoCompactWindow is claudeCodeAutoCompactWindow. sure is
// false when the model id lowercases differently in JS (a capital sigma),
// so the caller asks Node.
func ClaudeCodeAutoCompactWindow(modelID string, getenv func(string) string, homeDir string) (window int, ok, sure bool) {
	settings := readClaudeSettings(claudeSettingsFile(getenv, homeDir))
	if w, ok := parseWindow(getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")); ok {
		return w, true, true
	}
	if w, ok := parseWindow(objectAt(settings["env"])["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]); ok {
		return w, true, true
	}
	key, sure := autoCompactKey(modelID)
	if !sure {
		return 0, false, false
	}
	if w, ok := parseWindow(objectAt(objectAt(settings["modelSettings"])[key])["autoCompactWindow"]); ok {
		return w, true, true
	}
	w, ok := parseWindow(settings["autoCompactWindow"])
	return w, ok, true
}

// autoCompactKey is modelId.trim().toLowerCase().replace(/\[1m\]$/, ""):
// JS lowercases a dotted capital I to i and a combining dot above; a
// capital sigma depends on its place in a word, so it is not sure.
func autoCompactKey(modelID string) (string, bool) {
	var b strings.Builder
	for _, r := range jsTrim(modelID) {
		switch r {
		case 0x130:
			b.WriteString(string([]rune{'i', 0x307}))
		case 0x3A3:
			return "", false
		default:
			b.WriteString(strings.ToLower(string(r)))
		}
	}
	return strings.TrimSuffix(b.String(), "[1m]"), true
}

// ClaudeCodeCompactEnv is withClaudeCodeCompactWindow: the Context Window a
// user set on a Claude Code model, handed to the agent as
// CLAUDE_CODE_AUTO_COMPACT_WINDOW so Claude Code compacts there whatever
// window its CLI picks — an update moved a model to 1M and one long session
// spent half an hour of quota (Discord: xiaoyumuxi). A variable of that name
// the user set on the provider wins; override 0 leaves env as it is.
func ClaudeCodeCompactEnv(env map[string]*string, isClaudeCode bool, override int) map[string]*string {
	if !isClaudeCode || override < 1000 || override > ImplausibleWindow {
		return env
	}
	if v, ok := env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]; ok && v != nil {
		return env
	}
	out := make(map[string]*string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	s := strconv.Itoa(override)
	out["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = &s
	return out
}
