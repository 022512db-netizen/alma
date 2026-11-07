package app

import "github.com/yetone/alma/desktop-native/internal/api"

// fa1EditPayload is the generate_response body for an edited message
// (Chat.tsx sendMessage with editingTargetId): the composer's tools and MCP
// servers (every enabled server in Auto), reasoning effort only for a
// model that supports it, fastMode when chosen, slashSelectedSkills, and
// replaceMessageId.
func (a *App) fa1EditPayload(threadID, replaceID, text string, parts []api.Part) map[string]any {
	a.cmpInit()
	meta := map[string]any{"sentAtTimeZone": ianaZone()}
	if sk := a.cmpSlashSkills(text); len(sk) > 0 {
		meta["slashSelectedSkills"] = sk
	}
	payload := a.cmpPayload(threadID, parts, meta)
	payload["replaceMessageId"] = replaceID
	payload["fromQuickChat"] = false
	return payload
}

// fa1RetryEndStart is handleRetryStart with an empty id for a regenerate from the
// conversation end: no message is being replaced, but last turn's
// tool/skill/memory analysis stages clear at once, so the typing
// indicator doesn't flash stale "Selected N skills" chips.
func (a *App) fa1RetryEndStart(threadID string) {
	if threadID != a.current {
		return
	}
	a.y2Sync()
	a.y2ClearStages()
}
