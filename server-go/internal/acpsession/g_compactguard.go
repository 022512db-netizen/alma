package acpsession

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// acp-compact-guard.ts. The Context Window a user sets on a Claude Code
// model reaches the agent as CLAUDE_CODE_AUTO_COMPACT_WINDOW, which Claude
// Code reads only from 2.1.304 on; the adapter's bundled 2.1.197 ignores
// it, and a thread with 200K set grew to 305,922 tokens without compacting
// (Discord: xiaoyumuxi). So once the agent's context has reached the set
// window, the next prompt is preceded by /compact.

// CompactAt is the share of the set window at which Alma compacts first.
const CompactAt = 0.9

// UsedOf is acpUsedOf: usage_update.used, 0 included.
func UsedOf(update map[string]any) (int, bool) {
	if update == nil || update["sessionUpdate"] != "usage_update" {
		return 0, false
	}
	f, ok := update["used"].(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return int(math.Floor(f)), true
}

var compactWindowRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*([kKmM]?)$`)

// CompactWindowOf is acpCompactWindowOf: CLAUDE_CODE_AUTO_COMPACT_WINDOW in
// the agent's env, with k/M suffixes.
func CompactWindowOf(env map[string]*string) (int, bool) {
	v, ok := env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]
	if !ok || v == nil {
		return 0, false
	}
	m := compactWindowRe.FindStringSubmatch(strings.ReplaceAll(jsTrim(*v), "_", ""))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	switch m[2] {
	case "k", "K":
		n *= 1000
	case "m", "M":
		n *= 1000000
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 1000 || n > ImplausibleWindow {
		return 0, false
	}
	return int(math.Floor(n)), true
}

// CompactDue is acpCompactDue.
func CompactDue(used int, window int) bool {
	return window > 0 && float64(used) >= float64(window)*CompactAt
}

// noteContextUsed keeps the agent's last usage_update.used.
func (s *Session) noteContextUsed(update map[string]any) {
	if used, ok := UsedOf(update); ok {
		s.mu.Lock()
		s.ctxUsed, s.ctxUsedOK = used, true
		s.mu.Unlock()
	}
}

// compactDue: the session's agent holds more than the window the user set.
// Only a Claude Code agent is given that window (ClaudeCodeCompactEnv).
func (s *Session) compactDue() bool {
	window, ok := CompactWindowOf(s.Config.APIProviderEnv)
	if !ok {
		return false
	}
	s.mu.Lock()
	used, have := s.ctxUsed, s.ctxUsedOK
	s.mu.Unlock()
	return have && CompactDue(used, window)
}

// compactFirst sends /compact as a guarded prompt of its own; false when
// the turn was stopped meanwhile, so its prompt is not sent.
func (m *Manager) compactFirst(ctx context.Context, s *Session, send func(sid, text string) (*jsjson.Object, error), sid string) bool {
	m.d.Log("[ACP] Context passed the window set on the model; /compact before the prompt (%s)", s.Key)
	if _, err := m.Prompt(ctx, s, sid, func() (any, error) { return send(sid, "/compact") }); err != nil {
		m.d.Log("[ACP] /compact before the prompt failed: %v", err)
	}
	return ctx.Err() == nil
}
