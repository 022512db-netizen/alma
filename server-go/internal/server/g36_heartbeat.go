package server

// G36: the hooks of the heartbeat ticks Go runs while Node is idle
// (heartbeat.GoTick): the turn, the group patrol's chats, the task list,
// the tool model and the alert's Telegram message, as Node's
// initializeHeartbeatService wires them.

import (
	"context"
	"os"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/heartbeat"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/telegram"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

func (s *Server) heartbeatGoTick(r *router.Registry, dataDir string) *heartbeat.GoTick {
	g := &heartbeat.GoTick{
		DB:      s.DB,
		DataDir: dataDir,
		// TURNS off: no Go turn to start, the tick is Node's.
		On: func() bool { return lazyIdleOn("HEARTBEATTICK") && s.Threads != nil && s.Threads.Controls() },
		StartTurn: func(threadID string, frame []byte) (bool, bool) {
			if s.Threads == nil {
				return false, false
			}
			_, sent, busy := s.Threads.StartTurn(threadID, frame)
			return sent, busy
		},
		GroupStatus:  s.heartbeatGroups,
		ClearSkipped: s.heartbeatClearSkipped,
		Tasks: func() (string, bool) {
			if s.taskMirror.Ready() {
				return s.taskMirror.List(), true
			}
			return s.idleAgentTasks()
		},
		ToolModel: func() (any, error) {
			res, err := toolmodel.Resolve(s.DB(), false)
			if err != nil {
				return nil, err
			}
			if res == nil {
				return nil, nil
			}
			return res.Val("model"), nil
		},
	}
	if home, err := os.UserHomeDir(); err == nil {
		g.Home = home
	}
	if r.Enabled(telegram.Group) {
		g.Telegram = func(ctx context.Context, u string, body []byte) error {
			_, err := providers.BareFetch(ctx, s.DB, "POST", authbase.URL(u),
				[]providers.Header{{Name: "Content-Type", Value: "application/json"}}, body)
			return err
		}
	}
	return g
}

// heartbeatGroups is initializeHeartbeatService's getGroupStatus: Telegram
// (no bot while Node is idle; Node's with Node up, G211), Discord, Feishu,
// Lark.
func (s *Server) heartbeatGroups() []any {
	out := append([]any{}, s.heartbeatTelegramGroups()...)
	if s.DiscordBrain != nil && s.DiscordBrain.BotInGo() {
		out = append(out, s.DiscordBrain.GroupStatus()...)
	}
	if s.FeishuBrain != nil && s.FeishuBrain.BotInGo() {
		out = append(out, s.FeishuBrain.GroupStatus("feishu")...)
		out = append(out, s.FeishuBrain.GroupStatus("lark")...)
	}
	return out
}

// heartbeatClearSkipped is clearGroupSkipped: a number is a Telegram chat
// (Node's bot: asked when Node is up, G211), a string a Discord channel or
// a Feishu / Lark chat.
func (s *Server) heartbeatClearSkipped(chatID any) {
	id, ok := chatID.(string)
	if !ok {
		s.heartbeatTelegramClear(chatID)
		return
	}
	if s.DiscordBrain != nil && s.DiscordBrain.BotInGo() {
		s.DiscordBrain.ClearSkipped(id)
	}
	if s.FeishuBrain != nil && s.FeishuBrain.BotInGo() {
		s.FeishuBrain.ClearSkipped("feishu", id)
		s.FeishuBrain.ClearSkipped("lark", id)
	}
}
