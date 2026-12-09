package acpsession

// IsProgressTick is isAcpProgressTick (acp-progress-tick.ts): Claude Code's
// tool_progress, forwarded by its ACP adapter as a tool_call_update with
// only the id and in_progress. For an id the chat has not seen, the
// provider opened a tool row named after the raw id that opens on nothing
// (Discord: xiaoyumuxi), so such a tick is dropped.
func IsProgressTick(update any) bool {
	u, ok := update.(map[string]any)
	if !ok || u["sessionUpdate"] != "tool_call_update" {
		return false
	}
	if st, present := u["status"]; present && st != nil && st != "in_progress" {
		return false
	}
	if t, _ := u["title"].(string); t != "" {
		return false
	}
	if u["rawInput"] != nil || u["rawOutput"] != nil {
		return false
	}
	if c, present := u["content"]; present && c != nil {
		if arr, isArr := c.([]any); !isArr || len(arr) > 0 {
			return false
		}
	}
	if l, _ := u["locations"].([]any); len(l) > 0 {
		return false
	}
	// A tool response beyond the elapsed time (isAsync on a Task's launch)
	// is news, not a tick.
	if tr, ok := dig(u, "_meta", "claudeCode", "toolResponse").(map[string]any); ok {
		for k := range tr {
			if k != "elapsedTimeSeconds" {
				return false
			}
		}
	}
	return true
}
