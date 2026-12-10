package acp

import (
	"context"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// SystemPromptResendInterval is how long a session keeps the system prompt
// it was given before a changed one goes again (acp-agy-system-prompt.ts
// RESEND_INTERVAL_MS): agy keeps every append in the conversation.
const SystemPromptResendInterval = 15 * time.Minute

// sysNow is the clock of the resend interval (tests move it).
var sysNow = time.Now

// AgentTakesSystemPromptAppend is agentTakesSystemPromptAppend: initialize's
// answer offers _meta.antigravity.systemPrompt.append.
func AgentTakesSystemPromptAppend(initResult *jsjson.Object) bool {
	caps, _ := mustGet(initResult, "agentCapabilities").(*jsjson.Object)
	meta, _ := mustGet(caps, "_meta").(*jsjson.Object)
	ag, _ := mustGet(meta, "antigravity").(*jsjson.Object)
	sp, _ := mustGet(ag, "systemPrompt").(*jsjson.Object)
	v, _ := mustGet(sp, "append").(bool)
	return v
}

// WithSystemPromptAppend is withSystemPromptAppend: meta (a copy) with
// antigravity.systemPrompt.append set to text, its other keys kept.
func WithSystemPromptAppend(meta any, text string) *jsjson.Object {
	base, _ := meta.(*jsjson.Object)
	out := base.Clone()
	if out == nil {
		out = jsjson.NewObject()
	}
	ag, _ := mustGet(base, "antigravity").(*jsjson.Object)
	agOut := ag.Clone()
	if agOut == nil {
		agOut = jsjson.NewObject()
	}
	agOut.Set("systemPrompt", jsjson.Obj("append", text))
	out.Set("antigravity", agOut)
	return out
}

// SplitLeadingSystem is splitLeadingSystem: the system prompt (the leading
// system messages, joined) and the prompt without it. A system message
// further down (a legacy thread's) stays.
func SplitLeadingSystem(prompt provider.Prompt) (string, provider.Prompt) {
	i := 0
	var parts []string
	for i < len(prompt) && prompt[i].Role == provider.RoleSystem {
		if t := strings.TrimSpace(prompt[i].System); t != "" {
			parts = append(parts, t)
		}
		i++
	}
	return strings.Join(parts, "\n\n"), prompt[i:]
}

// systemMeta is the session params' _meta with the pending system prompt
// when the agent takes it, and the text it carries ("" when none).
func (m *Model) systemMeta(base any) (any, string) {
	m.mu.Lock()
	text, ok := m.pendingSystem, m.canAppendSystem
	m.mu.Unlock()
	if !ok || text == "" {
		return base, ""
	}
	return WithSystemPromptAppend(base, text), text
}

// noteSessionOpened records the session's params (a resume names them
// again) and the system prompt they carried.
func (m *Model) noteSessionOpened(sessionID string, mcpServers []any, sent string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessionMCP = mcpServers
	if sent != "" {
		m.appliedSystem = appliedSystem{session: sessionID, text: sent, at: sysNow()}
	} else if m.appliedSystem.session != sessionID {
		m.appliedSystem = appliedSystem{}
	}
}

type appliedSystem struct {
	session string
	text    string
	at      time.Time
}

// takeSystemPrompt readies a call's prompt: with SystemPromptAppend, the
// leading system messages wait in pendingSystem for the session's _meta and
// rest is the prompt without them; system is "" when there are none.
func (m *Model) takeSystemPrompt(prompt provider.Prompt) (system string, rest provider.Prompt) {
	if !m.settings.SystemPromptAppend {
		return "", prompt
	}
	system, rest = SplitLeadingSystem(prompt)
	m.mu.Lock()
	m.pendingSystem = system
	m.mu.Unlock()
	return system, rest
}

// applySystemPrompt makes the session hold the call's system prompt (true),
// through session/resume when it holds another or none. False: the agent
// does not take it, or the resume failed on a session holding none — the
// prompt then carries it inline.
func (m *Model) applySystemPrompt(ctx context.Context, system string) bool {
	if system == "" {
		return false
	}
	m.setupMu.Lock()
	defer m.setupMu.Unlock()
	m.mu.Lock()
	ok, canResume, conn, sessionID := m.canAppendSystem, m.canResume, m.conn, m.sessionID
	applied, mcpServers := m.appliedSystem, m.sessionMCP
	m.mu.Unlock()
	if !ok || conn == nil || sessionID == "" {
		return false
	}
	held := applied.session == sessionID
	if held && applied.text == system {
		return true
	}
	// agy keeps every append it was given: a change waits out the interval.
	if held && sysNow().Sub(applied.at) < SystemPromptResendInterval {
		return true
	}
	if !canResume {
		return held
	}
	if mcpServers == nil {
		mcpServers = []any{}
	}
	params := m.withAdditionalDirectories(jsjson.Obj("sessionId", sessionID, "cwd", m.sessionCwd(false), "mcpServers", mcpServers))
	var base any
	if m.settings.Session != nil {
		base, _ = m.settings.Session.Get("_meta")
	}
	params.Set("_meta", WithSystemPromptAppend(base, system))
	if _, err := conn.ResumeSession(ctx, params); err != nil {
		logf("[ACP] Could not hand the system prompt to agy: %v", err)
		return held
	}
	m.mu.Lock()
	m.appliedSystem = appliedSystem{session: sessionID, text: system, at: sysNow()}
	m.mu.Unlock()
	logf("[ACP] Handed the system prompt to agy (%d chars, session %s)", len(system), sessionID)
	return true
}
