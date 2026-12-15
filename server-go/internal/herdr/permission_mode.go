package herdr

import "strings"

// Per-pane permission tier for interactive coding agents that prompt for
// approval (Claude Code and Codex).
const (
	PermissionModeAsk    = "ask"
	PermissionModeBypass = "bypass"
)

// SupportsPermissionMode reports whether agent has an interactive ask/bypass
// permission tier controlled by CLI launch flags.
func SupportsPermissionMode(agent string) bool {
	return agent == "claude" || agent == "codex"
}

// ParsePermissionMode normalizes a requested permission mode to "ask" or
// "bypass", returning "" for anything else.
func ParsePermissionMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PermissionModeAsk:
		return PermissionModeAsk
	case PermissionModeBypass:
		return PermissionModeBypass
	default:
		return ""
	}
}

// PermissionModeFromArgs infers "ask" or "bypass" from an agent's CLI flag
// list (without argv[0]). Returns "" for unsupported agents.
func PermissionModeFromArgs(agent string, args []string) string {
	if !SupportsPermissionMode(agent) {
		return ""
	}
	switch agent {
	case "claude":
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "--" {
				break
			}
			if a == "--dangerously-skip-permissions" {
				return PermissionModeBypass
			}
			if a == "--permission-mode" && i+1 < len(args) {
				if isClaudeBypassMode(args[i+1]) {
					return PermissionModeBypass
				}
				i++
				continue
			}
			if strings.HasPrefix(a, "--permission-mode=") {
				if isClaudeBypassMode(strings.TrimPrefix(a, "--permission-mode=")) {
					return PermissionModeBypass
				}
			}
		}
		return PermissionModeAsk
	case "codex":
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "--" {
				break
			}
			if a == "--dangerously-bypass-approvals-and-sandbox" || a == "--yolo" {
				return PermissionModeBypass
			}
			if (a == "-a" || a == "--ask-for-approval") && i+1 < len(args) {
				if strings.EqualFold(args[i+1], "never") {
					return PermissionModeBypass
				}
				i++
				continue
			}
			if strings.HasPrefix(a, "-a=") {
				if strings.EqualFold(strings.TrimPrefix(a, "-a="), "never") {
					return PermissionModeBypass
				}
			}
			if strings.HasPrefix(a, "--ask-for-approval=") {
				if strings.EqualFold(strings.TrimPrefix(a, "--ask-for-approval="), "never") {
					return PermissionModeBypass
				}
			}
		}
		return PermissionModeAsk
	}
	return ""
}

// PermissionModeFromArgv infers "ask" or "bypass" from a process's full argv
// (skipping argv[0] when it is the binary name rather than a flag).
func PermissionModeFromArgv(agent string, argv []string) string {
	if !SupportsPermissionMode(agent) {
		return ""
	}
	if len(argv) > 0 && !strings.HasPrefix(argv[0], "-") {
		return PermissionModeFromArgs(agent, argv[1:])
	}
	return PermissionModeFromArgs(agent, argv)
}

func isClaudeBypassMode(v string) bool {
	return strings.EqualFold(v, "bypassPermissions") || strings.EqualFold(v, "dontAsk")
}

// ApplyPermissionMode rewrites agent CLI flags to enforce mode ("ask" or
// "bypass") while preserving unrelated flags (model, effort, add-dir, etc.).
func ApplyPermissionMode(agent string, flags []string, mode string) []string {
	mode = ParsePermissionMode(mode)
	if !SupportsPermissionMode(agent) || mode == "" {
		return flags
	}
	out := make([]string, 0, len(flags)+1)
	switch agent {
	case "claude":
		for i := 0; i < len(flags); i++ {
			a := flags[i]
			if a == "--" {
				out = append(out, flags[i:]...)
				break
			}
			if a == "--dangerously-skip-permissions" {
				continue
			}
			if a == "--permission-mode" && i+1 < len(flags) {
				v := flags[i+1]
				if mode == PermissionModeBypass || isClaudeBypassMode(v) {
					i++
					continue
				}
				out = append(out, a, v)
				i++
				continue
			}
			if strings.HasPrefix(a, "--permission-mode=") {
				v := strings.TrimPrefix(a, "--permission-mode=")
				if mode == PermissionModeBypass || isClaudeBypassMode(v) {
					continue
				}
			}
			out = append(out, a)
		}
		if mode == PermissionModeBypass {
			out = append([]string{"--dangerously-skip-permissions"}, out...)
		}
		return out
	case "codex":
		for i := 0; i < len(flags); i++ {
			a := flags[i]
			if a == "--" {
				out = append(out, flags[i:]...)
				break
			}
			if a == "--dangerously-bypass-approvals-and-sandbox" || a == "--yolo" {
				continue
			}
			if mode == PermissionModeBypass {
				if a == "--full-auto" {
					continue
				}
				if (a == "-a" || a == "--ask-for-approval" || a == "-s" || a == "--sandbox") && i+1 < len(flags) {
					i++
					continue
				}
				if strings.HasPrefix(a, "-a=") || strings.HasPrefix(a, "--ask-for-approval=") ||
					strings.HasPrefix(a, "-s=") || strings.HasPrefix(a, "--sandbox=") {
					continue
				}
			} else {
				if (a == "-a" || a == "--ask-for-approval") && i+1 < len(flags) {
					if strings.EqualFold(flags[i+1], "never") {
						i++
						continue
					}
					out = append(out, a, flags[i+1])
					i++
					continue
				}
				if strings.HasPrefix(a, "-a=") && strings.EqualFold(strings.TrimPrefix(a, "-a="), "never") {
					continue
				}
				if strings.HasPrefix(a, "--ask-for-approval=") && strings.EqualFold(strings.TrimPrefix(a, "--ask-for-approval="), "never") {
					continue
				}
			}
			out = append(out, a)
		}
		if mode == PermissionModeBypass {
			out = append([]string{"--dangerously-bypass-approvals-and-sandbox"}, out...)
		}
		return out
	}
	return flags
}
