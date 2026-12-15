package lead

// hook.go is hook.ts: lead mode for herdr chats. Alma cannot take tools
// away from Claude Code or Codex, so a PreToolUse hook asks Alma about
// each call. The hook is inert in every chat but the ones in lead mode: it
// looks for this chat's marker file and exits at once when there is none.
//
//   - <dir>/panes/<pane>: one per herdr chat in lead mode, holding the URL
//     of the Alma that judges its calls.
//   - <dir>/lead-gate.sh: the hook, registered once in Claude Code's
//     settings.json and Codex's hooks.json (PreToolUse). Its decision is
//     Alma's /api/lead/gate; exit 2 with the reason on stderr refuses.

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// hookAllowed is what a lead's agent may still call: its shell (checked),
// reading the web, asking, planning, skills.
var hookAllowed = map[string]bool{}

var shellTools = map[string]bool{"Bash": true, "shell": true, "exec_command": true, "local_shell": true}

func init() {
	for _, t := range strings.Fields(`Bash BashOutput KillShell KillBash Skill WebSearch WebFetch AskUserQuestion TodoWrite
		TaskCreate TaskUpdate TaskList TaskGet ToolSearch EnterPlanMode ExitPlanMode
		shell exec_command local_shell web_search update_plan`) {
		hookAllowed[t] = true
	}
}

// GateScriptName is GATE_SCRIPT_NAME, also the hooks' mark in the agents'
// configs: a hook whose command names it is ours.
const GateScriptName = "lead-gate.sh"

// PaneMarkerName is a pane's marker file name: the pane id with each byte
// but [A-Za-z0-9._-] as _ (matches the script's tr).
func PaneMarkerName(pane string) string {
	b := []byte(pane)
	for i, c := range b {
		if !(isIdent(c) || c == '.' || c == '-') {
			b[i] = '_'
		}
	}
	return string(b)
}

var (
	shellProg = regexp.MustCompile(`(^|/)(ba|z)?sh$`)
	shellFlag = regexp.MustCompile(`^-l?c$`)
)

func shellCommandOf(input any) string {
	var cmd any
	if o, ok := input.(*jsonx.Object); ok {
		cmd = o.Val("command")
		if cmd == nil {
			cmd = o.Val("cmd")
		}
	}
	switch c := cmd.(type) {
	case string:
		return c
	case []any:
		a := make([]string, len(c))
		for i, x := range c {
			s, ok := x.(string)
			if !ok {
				return ""
			}
			a[i] = s
		}
		// Codex runs ["bash", "-lc", "<script>"].
		if len(a) == 3 && shellProg.MatchString(a[0]) && shellFlag.MatchString(a[1]) {
			return a[2]
		}
		return strings.Join(a, " ")
	}
	return ""
}

// HookRefusal is leadHookRefusal: why a lead's agent may not make this
// call, "" when it may. payload is the PreToolUse hook's input (tool_name,
// tool_input), Claude Code's or Codex's.
func HookRefusal(payload any) string {
	p, _ := payload.(*jsonx.Object)
	tool := ""
	if p != nil {
		tool, _ = p.Val("tool_name").(string)
	}
	if tool == "" {
		return ""
	}
	if shellTools[tool] {
		if why := BashRefusal(shellCommandOf(p.Val("tool_input"))); why != "" {
			return BashDenial(why)
		}
		return ""
	}
	if hookAllowed[tool] {
		return ""
	}
	return BashDenial("`" + tool + "` is not available to a lead")
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// gateScript is the hook. $1 is the agent; Alma's answer is allow or deny
// and the reason.
func gateScript(dir string) string {
	return `#!/bin/sh
# Alma lead mode (docs/lead.md): a herdr chat in lead mode directs threads
# and does not do the work itself. Written by Alma; inert in every chat
# Alma has not put in lead mode.
p="${HERDR_PANE_ID:-}"
if [ -z "$p" ] && [ -n "${HC_TERMINAL_ID:-}" ]; then p="hc:${HC_TERMINAL_ID}"; fi
[ -n "$p" ] || { cat >/dev/null 2>&1; exit 0; }
f=` + shQuote(filepath.Join(dir, "panes")) + `/"$(printf '%s' "$p" | LC_ALL=C tr -c 'A-Za-z0-9._-' '_')"
[ -f "$f" ] || { cat >/dev/null 2>&1; exit 0; }
u="$(head -n 1 "$f")"
r="$(curl -s -m 8 -H 'content-type: application/json' -H "x-lead-pane: $p" --data-binary @- "$u/api/lead/gate?agent=${1:-claude}" 2>/dev/null)" || exit 0
case "$r" in
deny*) printf '%s\n' "$r" | sed '1d' >&2; exit 2 ;;
esac
exit 0
`
}

// readJSONObject is readJson: {} for no file, nil for one that is not a
// JSON object (left alone).
func readJSONObject(file string) *jsonx.Object {
	b, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return jsonx.NewObject()
		}
		return nil
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		return nil
	}
	o, _ := v.(*jsonx.Object)
	return o
}

func writeJSONAtomic(file string, v any, indent string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".alma-" + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := os.WriteFile(tmp, append(jsonx.MarshalIndent(v, indent), '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// ensureHookIn adds (or repoints) our PreToolUse entry in one agent's
// config. A config that is not JSON is left alone. Reports whether the
// file changed.
func ensureHookIn(file, command string) (bool, error) {
	cfg := readJSONObject(file)
	if cfg == nil {
		return false, nil
	}
	hooks, ok := cfg.Val("hooks").(*jsonx.Object)
	if !ok {
		hooks = jsonx.NewObject()
	}
	list, _ := hooks.Val("PreToolUse").([]any)
	commandOf := func(h any) (string, bool) {
		o, ok := h.(*jsonx.Object)
		if !ok {
			return "", false
		}
		c, ok := o.Val("command").(string)
		return c, ok
	}
	var ours, rest []any
	for _, e := range list {
		mine := false
		if o, ok := e.(*jsonx.Object); ok {
			hs, _ := o.Val("hooks").([]any)
			for _, h := range hs {
				if c, ok := commandOf(h); ok && strings.Contains(c, GateScriptName) {
					mine = true
					break
				}
			}
		}
		if mine {
			ours = append(ours, e)
		} else {
			rest = append(rest, e)
		}
	}
	if len(ours) == 1 {
		hs, _ := ours[0].(*jsonx.Object).Val("hooks").([]any)
		if len(hs) == 1 {
			if c, _ := commandOf(hs[0]); c == command {
				return false, nil
			}
		}
	}
	h := jsonx.NewObject()
	h.Set("type", "command")
	h.Set("command", command)
	h.Set("timeout", 15.0)
	entry := jsonx.NewObject()
	entry.Set("matcher", "*")
	entry.Set("hooks", []any{h})
	hooks.Set("PreToolUse", append(append([]any{}, rest...), entry))
	cfg.Set("hooks", hooks)
	return true, writeJSONAtomic(file, cfg, "  ")
}

// HookInstall is what installHooks did.
type HookInstall struct {
	Script        string
	Claude, Codex bool
}

// installHooks writes the hook and registers it with Claude Code and Codex
// (when they are set up under home). Agents read their hooks when a
// session starts: a session already running gets the gate when it next
// starts; until then the lead mode note is all it has. Codex runs a new
// hook once the user trusts it (its /hooks review); Alma does not trust it
// on their behalf.
func installHooks(dir, home string) (HookInstall, error) {
	if err := os.MkdirAll(filepath.Join(dir, "panes"), 0o755); err != nil {
		return HookInstall{}, err
	}
	script := filepath.Join(dir, GateScriptName)
	body := gateScript(dir)
	if cur, err := os.ReadFile(script); err != nil || string(cur) != body {
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			return HookInstall{}, err
		}
		if err := os.Chmod(script, 0o755); err != nil {
			return HookInstall{}, err
		}
	}
	cmd := func(agent string) string { return "sh " + shQuote(script) + " " + agent }
	has := func(d string) bool { _, err := os.Stat(filepath.Join(home, d)); return err == nil }
	out := HookInstall{Script: script}
	if has(".claude") {
		if _, err := ensureHookIn(filepath.Join(home, ".claude", "settings.json"), cmd("claude")); err != nil {
			log.Printf("[lead] claude hook: %v", err)
		} else {
			out.Claude = true
		}
	}
	if has(".codex") {
		if _, err := ensureHookIn(filepath.Join(home, ".codex", "hooks.json"), cmd("codex")); err != nil {
			log.Printf("[lead] codex hook: %v", err)
		} else {
			out.Codex = true
		}
	}
	return out, nil
}

// syncPaneMarkers puts the panes in want (pane → Alma URL) in lead mode
// and takes every other pane out.
func syncPaneMarkers(dir string, want map[string]string) error {
	panes := filepath.Join(dir, "panes")
	if err := os.MkdirAll(panes, 0o755); err != nil {
		return err
	}
	keep := map[string]string{}
	for pane, url := range want {
		keep[PaneMarkerName(pane)] = url
	}
	ents, err := os.ReadDir(panes)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if _, ok := keep[e.Name()]; !ok {
			_ = os.Remove(filepath.Join(panes, e.Name()))
		}
	}
	for name, url := range keep {
		file := filepath.Join(panes, name)
		if cur, err := os.ReadFile(file); err == nil && string(cur) == url+"\n" {
			continue
		}
		if err := os.WriteFile(file, []byte(url+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ModeNote is leadModeNote: what a herdr chat is told when its lead mode
// changes.
func ModeNote(on bool) string {
	if on {
		return "Lead mode is on for this conversation. You lead: plan, split the goal into threads and start them with " +
			"`alma lead spawn [--agent claude|codex|alma] [--workspace WS] [--cwd DIR] \"<title>\" \"<everything it needs>\"`, follow up with " +
			"`alma lead send`, `alma lead wait` and `alma lead read`, and report to me. Do not edit files or run programs " +
			"yourself: your shell runs `alma` and text filters only, and other tools that do the work are refused. " +
			"The alma-lead skill has the details. Reply in one line that you are ready."
	}
	return "Lead mode is off for this conversation: you can do the work yourself again. Threads you started keep reporting here. Reply in one line."
}
