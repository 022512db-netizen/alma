package turns

import (
	"maps"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// Which bot a turn's commands speak for. `alma bot ask` and the other bot
// commands name their bot by ALMA_TURN_TOKEN, which only Go mints. A turn Go
// composed itself has it in its Bash block; one Node prepared had Node's
// block, without it, so a bot's own `alma bot ask` was refused with 401
// (Discord: zvc).

const turnTokenEnv = "ALMA_TURN_TOKEN"

// addBotBashEnv puts BotBashEnv into the Bash block of a turn Node prepared.
// The block is replaced, not changed: Prepare's comparison may still read it.
func (r *Runner) addBotBashEnv(p *nodebridge.TurnPrepareResponse) {
	if r.BotBashEnv == nil || p.NativeTools == nil || p.NativeTools.Bash == nil || p.NativeTools.Bash.Env[turnTokenEnv] != "" {
		return
	}
	env := r.BotBashEnv(p.ThreadID)
	if len(env) == 0 {
		return
	}
	b := *p.NativeTools.Bash
	b.Env = maps.Clone(b.Env)
	if b.Env == nil {
		b.Env = map[string]string{}
	}
	maps.Copy(b.Env, env)
	nt := *p.NativeTools
	nt.Bash = &b
	p.NativeTools = &nt
}

// nodeBashEnv is BotBashEnv for a tool call Node runs (stored secrets, or a
// shell Go does not drive): nil for any tool but Bash.
func (t *turn) nodeBashEnv(tool string) map[string]string {
	if tool != "Bash" || t.r == nil || t.r.BotBashEnv == nil {
		return nil
	}
	return t.r.BotBashEnv(t.p.ThreadID)
}
