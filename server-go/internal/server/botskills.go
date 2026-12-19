package server

import (
	"context"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// turnSkillIDs is the skills a turn starts from: the thread's own skillIds
// (parsed), else, in a bot's own chats (its DM, its routines' runs, its
// turn in a room), the skills chosen for that bot. The default Alma agent
// has none of its own: its chats follow the thread and the settings.
func (s *Server) turnSkillIDs(ctx context.Context, threadID string, e turnprep.EnteredSend, t *jsonx.Object) (any, error) {
	v := t.Val("skillIds")
	if r, ok := v.(jsonx.Raw); ok {
		p, err := jsonx.Parse([]byte(r))
		if err != nil {
			return nil, err
		}
		v = p
	}
	if v != nil {
		return v, nil
	}
	if ids := s.botSkillIDs(ctx, threadID, e.BotID, e.RoomThreadID); len(ids) > 0 {
		return ids, nil
	}
	return nil, nil
}

// botSkillIDs is the skills chosen for the bot a turn speaks as (nil for
// the default agent or a bot with none).
func (s *Server) botSkillIDs(ctx context.Context, threadID, botID, roomID string) []any {
	if s.Bots == nil || threadID == "" {
		return nil
	}
	b, _ := s.resolveTurnBot(ctx, threadID, botID, roomID)
	if b == nil || b.IsDefault {
		return nil
	}
	l, _ := b.SkillIDs.([]any)
	var out []any
	for _, x := range l {
		if id, ok := x.(string); ok && strings.TrimSpace(id) != "" {
			out = append(out, id)
		}
	}
	return out
}
