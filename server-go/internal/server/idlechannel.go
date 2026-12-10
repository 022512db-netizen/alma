package server

import (
	"context"

	"github.com/yetone/alma/server-go/internal/turnprep"
)

// idleChannelEffort is the WS handler's reasoningEffort ??
// channelReasoningEffort(source, settings) for the idle driver's channel
// send (G220): a Telegram, Discord, WeChat, Feishu or Lark turn (G224)
// that names no effort runs on the channel's Settings → Channels →
// Reasoning effort. set: e.Effort
// was filled; why != "": the settings cannot be read.
func (s *Server) idleChannelEffort(ctx context.Context, e *turnprep.EnteredSend) (set bool, why string) {
	if e.Effort != nil || !turnprep.ChannelEffortSource(e.Source()) || s.Settings == nil {
		return false, ""
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return false, "settings: " + err.Error()
	}
	if eff := turnprep.ChannelEffort(e.Source(), st); eff != nil {
		e.Effort = eff
		return true, ""
	}
	return false, ""
}
