package acp

import (
	"context"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// acp-system-prompt.ts: Alma's system prompt handed to an ACP agent the way
// the agent takes one, instead of a "System: " text block in a session's
// first prompt, which agy answered as a quote (X: @Xezn_w) and which Codex
// titled every session Alma started by ("Alma persona and behavior rules",
// X: @yuhaijun).

// SystemPromptResendInterval is how long a session keeps the system prompt
// it was given before a changed one goes again (acp-system-prompt.ts
// RESEND_INTERVAL_MS): agy keeps every append in the conversation, and
// Codex reloads the thread for new instructions.
const SystemPromptResendInterval = 15 * time.Minute

// sysNow is the clock of the resend interval (tests move it).
var sysNow = time.Now

// SystemPromptChannel is how an agent takes a client's system prompt
// (acp-system-prompt.ts SystemPromptChannel); "" when it takes none.
type SystemPromptChannel string

const (
	// SystemPromptACP is ACP's systemPrompt {mode: append, content} on
	// session/new, load and resume (sessionCapabilities.systemPrompt:
	// codex-acp, Zed's claude-agent-acp).
	SystemPromptACP SystemPromptChannel = "acp"
	// SystemPromptAgy is _meta.antigravity.systemPrompt.append (agy).
	SystemPromptAgy SystemPromptChannel = "agy"
	// SystemPromptClaude is _meta.systemPrompt.append (acp-extension-claude,
	// which offers nothing: known by its agentInfo name). A resume of a
	// session it holds open keeps that session as it is.
	SystemPromptClaude SystemPromptChannel = "claude"
)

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

// claudeMetaAgents read _meta.systemPrompt.append without offering it.
var claudeMetaAgents = map[string]bool{"acp-extension-claude": true, "@zed-industries/claude-code-acp": true, "claude-code-acp": true}

// AgentSystemPromptChannel is systemPromptChannel: how the agent takes a
// client's system prompt, from initialize's answer.
func AgentSystemPromptChannel(initResult *jsjson.Object) SystemPromptChannel {
	caps, _ := mustGet(initResult, "agentCapabilities").(*jsjson.Object)
	sc, _ := mustGet(caps, "sessionCapabilities").(*jsjson.Object)
	if _, ok := mustGet(sc, "systemPrompt").(*jsjson.Object); ok {
		return SystemPromptACP
	}
	if AgentTakesSystemPromptAppend(initResult) {
		return SystemPromptAgy
	}
	info, _ := mustGet(initResult, "agentInfo").(*jsjson.Object)
	if name, _ := mustGet(info, "name").(string); claudeMetaAgents[name] {
		return SystemPromptClaude
	}
	return ""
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

// SetSystemPrompt is withSystemPrompt: params carry text the channel's way,
// their other keys (and _meta's) kept. params is changed in place.
func SetSystemPrompt(params *jsjson.Object, channel SystemPromptChannel, text string) {
	base, _ := params.Get("_meta")
	switch channel {
	case SystemPromptACP:
		params.Set("systemPrompt", jsjson.Obj("mode", "append", "content", []any{jsjson.Obj("type", "text", "text", text)}))
	case SystemPromptAgy:
		params.Set("_meta", WithSystemPromptAppend(base, text))
	case SystemPromptClaude:
		b, _ := base.(*jsjson.Object)
		meta := b.Clone()
		if meta == nil {
			meta = jsjson.NewObject()
		}
		meta.Set("systemPrompt", jsjson.Obj("append", text))
		params.Set("_meta", meta)
	}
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

// withSystem puts the pending system prompt into session params when the
// agent takes one, and returns the text they carry ("" when none).
func (m *Model) withSystem(params *jsjson.Object) string {
	m.mu.Lock()
	text, channel := m.pendingSystem, m.sysChannel
	m.mu.Unlock()
	if channel == "" || text == "" {
		return ""
	}
	SetSystemPrompt(params, channel, text)
	return text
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
// leading system messages wait in pendingSystem for the session params and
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
// takes none, or the session holds none and could not be given it — the
// prompt then carries it inline.
func (m *Model) applySystemPrompt(ctx context.Context, system string) bool {
	if system == "" {
		return false
	}
	m.setupMu.Lock()
	defer m.setupMu.Unlock()
	m.mu.Lock()
	channel, canResume, conn, sessionID := m.sysChannel, m.canResume, m.conn, m.sessionID
	applied, mcpServers := m.appliedSystem, m.sessionMCP
	m.mu.Unlock()
	if channel == "" || conn == nil || sessionID == "" {
		return false
	}
	held := applied.session == sessionID
	if held && applied.text == system {
		return true
	}
	// A change waits out the interval (SystemPromptResendInterval).
	if held && sysNow().Sub(applied.at) < SystemPromptResendInterval {
		return true
	}
	// acp-extension-claude keeps a session it holds open as it is.
	if !canResume || channel == SystemPromptClaude {
		return held
	}
	if mcpServers == nil {
		mcpServers = []any{}
	}
	params := m.withAdditionalDirectories(jsjson.Obj("sessionId", sessionID, "cwd", m.sessionCwd(false), "mcpServers", mcpServers))
	if m.settings.Session != nil {
		if base, ok := m.settings.Session.Get("_meta"); ok {
			params.Set("_meta", base)
		}
	}
	SetSystemPrompt(params, channel, system)
	if _, err := conn.ResumeSession(ctx, params); err != nil {
		logf("[ACP] Could not hand the system prompt to the agent: %v", err)
		return held
	}
	m.mu.Lock()
	m.appliedSystem = appliedSystem{session: sessionID, text: system, at: sysNow()}
	m.mu.Unlock()
	logf("[ACP] Handed the system prompt to the agent (%s, %d chars, session %s)", channel, len(system), sessionID)
	return true
}
