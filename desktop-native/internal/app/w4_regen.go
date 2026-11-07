package app

// w4_regen.go: regenerate with the composer's selections (ChatMessageCard
// retryAssistantMessage / retryFromConversationEnd). Tools, MCP servers and
// reasoning effort come from the thread's composer; fastMode is omitted, as
// origin does ("omitted = the thread's choice"). A click while the thread is
// generating stops it first, on the same socket, so the stop lands first.

// w4RegenPayload is the generate_response body for a retry of the thread.
func (a *App) w4RegenPayload(threadID string) map[string]any {
	m := a.cmpModel(a.pickModel())
	tools := a.cmpTools(threadID)
	var toolsAPI any = []string{cmpAuto}
	mcp := a.cmp.mcp[threadID]
	if tools.auto {
		mcp = a.cmpEnabledMCP()
	} else {
		toolsAPI = cmpSelJSON(tools)
	}
	if mcp == nil {
		mcp = []string{}
	}
	payload := map[string]any{
		"threadId":            threadID,
		"tools":               toolsAPI,
		"enabledMCPServerIds": mcp,
		"model":               a.pickModel(),
		"userMessage":         nil,
		"fromQuickChat":       false,
	}
	if a.cmpSupportsReasoning(m) {
		payload["reasoningEffort"] = a.cmpEffort(threadID, m)
	}
	return payload
}

// w4Regenerate retries assistantID (or, when it is "", regenerates from the
// conversation end). Stopping only when something is generating: stopping
// an idle thread broadcasts a spurious thread_generating:false.
func (a *App) w4Regenerate(threadID, assistantID string) {
	sock := a.socket
	if sock == nil {
		return
	}
	a.cmpInit()
	payload := a.w4RegenPayload(threadID)
	if assistantID != "" {
		payload["retryOfMessageId"] = assistantID
		a.y2RetryStart(threadID, assistantID) // y2_retry.go
	} else {
		payload["regenerate"] = true
		a.fa1RetryEndStart(threadID) // fa1_edit.go: onRetryStart('')
	}
	stopFirst := a.generating[threadID]
	go func() {
		if stopFirst {
			_ = sock.Send(a.ctx, "stop_generation", map[string]any{"threadId": threadID})
		}
		if err := sock.Send(a.ctx, "generate_response", payload); err != nil {
			a.update(func() { a.showToast("Couldn't regenerate: " + err.Error()) })
		}
	}()
}
