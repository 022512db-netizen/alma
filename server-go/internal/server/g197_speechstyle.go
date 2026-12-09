package server

import (
	"context"

	"github.com/yetone/alma/server-go/internal/cloudstt"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

// cloudSpeaker is the cloud read-aloud voice (G196) with its derived
// speaking style (G197): briefSmallText, the tool model with a 30 s
// timeout, as initSpeechStyleClerk registers it in Node.
func (s *Server) cloudSpeaker() *cloudstt.Service {
	gen := &toolgen.Service{DB: s.DB, Net: &providers.Streamer{DB: s.DB, ResolveSystemProxy: s.Bridge.ResolveProxy}}
	return &cloudstt.Service{DB: s.DB, Resolve: s.Bridge.ResolveProxy,
		Style: func(ctx context.Context, system, prompt string) (string, bool, bool) {
			return genSmallText(ctx, gen, s.DB, system, prompt, "", "[ThreadBrief] small-model call failed")
		}}
}
