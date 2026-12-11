package acphost

import (
	"errors"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// agentStartFailure is startSession's catch: an agent that could not be
// spawned, or that exited before it was ready, as the AgentStartError the
// turn shows — ssh's exit code for an SSH project's agent, else what the
// agent wrote to stderr, else what happened. nil for other errors.
func agentStartFailure(c nodebridge.TurnACPConfig, err error) error {
	// Both are the configured agent's (config.agent?.command ??
	// config.command, not ssh); the failure is named for what runs on the
	// host.
	agent := c.Command
	if c.Agent != nil && c.Agent.Command != "" {
		agent = c.Agent.Command
	}
	var spawn *acp.SpawnError
	var exited *acp.ExitedError
	switch {
	case errors.As(err, &spawn):
		e := *spawn
		e.Command = agent
		return &AgentStartError{e.Error()}
	case !errors.As(err, &exited):
		return nil
	}
	name, said := agent, ""
	if r := c.Remote; r != nil {
		name = r.Command
		said = acpsession.RemoteExitHint(exited.Code, r.Command, r.Target)
	}
	if said == "" {
		said = acpsession.StartupErrorText(exited.Stderr)
	}
	if said == "" {
		e := *exited
		e.Command = agent
		return &AgentStartError{e.Error()}
	}
	return &AgentStartError{`"` + name + `" failed to start: ` + said}
}
