package herdr

import "context"

// G159: what the leads' host (server/g159_leadgo.go) reads of herdr.

// DefaultAgent is server.ts's defaultAgent: the coding agent a new herdr
// chat starts with.
func (s *Service) DefaultAgent(ctx context.Context) string { return s.defaultAgent(ctx) }

// AgentInstalled is default-agent.ts's agentInstalled.
func AgentInstalled(agent string) bool { return agentInstalled(agent) }
