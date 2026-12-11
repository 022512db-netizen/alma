package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/yetone/alma/server-go/internal/localembed"
)

// activityMemoryPush is the analyzer's memory push: Go's memory store
// with the default local model (G322), Node for what Go leaves.
func (s *Server) activityMemoryPush(ctx context.Context, body json.RawMessage) error {
	if s.memories == nil {
		return s.Bridge.ActivityMemoryPush(ctx, body)
	}
	embed := func(ctx context.Context, text string) ([]float32, error) { return s.localEmbed.Embed(ctx, "", text) }
	isNode := func(err error) bool { return errors.Is(err, localembed.ErrNode) }
	return s.memories.ActivityMemoryPush(embed, isNode, s.Bridge.ActivityMemoryPush)(ctx, body)
}
