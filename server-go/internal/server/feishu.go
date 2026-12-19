package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/feishu"
	"github.com/yetone/alma/server-go/internal/feishubridge"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
)

// feishuChildEnv tells Node's FeishuBridge (ALMA_GO_FEISHU_BRAIN=1) to hand
// the bot's messages to internal/feishubridge at ALMA_GO_FEISHU_URL; Node
// keeps the lark-cli transport. ALMA_NODE_FEISHU=1 sets neither: the whole
// bot stays in Node. Exactly one process owns the brain, chosen here, at
// startup.
func feishuChildEnv(env []string, r *router.Registry, port int) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, feishubridge.EnvURL+"=") && !strings.HasPrefix(kv, feishubridge.EnvBrain+"=") && !strings.HasPrefix(kv, feishubridge.EnvBot+"=") {
			out = append(out, kv)
		}
	}
	if r.Enabled(feishu.Group) && feishubridge.Enabled() {
		out = append(out, feishubridge.EnvURL+"=http://127.0.0.1:"+strconv.Itoa(port), feishubridge.EnvBrain+"=1")
		if feishuBotInGo(r) {
			out = append(out, feishubridge.EnvBot+"=1") // G21a: Node makes no FeishuBridge
		}
	}
	return out
}

// feishuBotInGo is G21a's ownership: the whole Feishu / Lark bot runs in
// Go (every ALMA_NODE_FS_* switch, ALMA_NODE_FEISHU and nodeChannel() off).
func feishuBotInGo(r *router.Registry) bool {
	return r.Enabled(feishu.Group) && feishubridge.BotInGo()
}

// chatSendFeishu is chatsend.Service.Feishu: the Go bot's photo/file send.
func (s *Server) chatSendFeishu(ctx context.Context, req *jsonx.Object, platform string) (*jsonx.Object, bool) {
	if s.FeishuBrain == nil || !s.FeishuBrain.BotInGo() {
		return nil, false
	}
	return s.FeishuBrain.ChatSend(ctx, platform, req)
}

// cronSendFeishu is cronops.Ops.Feishu: a routine's result sent to a
// Feishu/Lark chat by the Go bot (handled false: the bot is Node's).
func (s *Server) cronSendFeishu(ctx context.Context, platform, chatID, text string) (bool, error) {
	req := jsonx.NewObject()
	req.Set("kind", "text")
	req.Set("chatId", chatID)
	req.Set("text", text)
	res, ok := s.chatSendFeishu(ctx, req, platform)
	if !ok || res == nil {
		return false, nil
	}
	name := "Feishu"
	if platform == "lark" {
		name = "Lark"
	}
	if jsonx.Truthy(res.Val("inactive")) {
		return true, fmt.Errorf("%s bot not active (Settings → %s)", name, name)
	}
	if jsonx.Truthy(res.Val("failed")) {
		msg, _ := res.Val("message").(string)
		if msg == "" {
			msg = name + " did not take the message"
		}
		return true, errors.New(msg)
	}
	return true, nil
}

// feishuFetch is networkFetch for the bot's whisper upload.
func (s *Server) feishuFetch(ctx context.Context, url string, headers [][2]string, body []byte) (int, []byte, error) {
	hs := make([]providers.Header, len(headers))
	for i, h := range headers {
		hs[i] = providers.Header{Name: h[0], Value: h[1]}
	}
	res, err := providers.NetForward(ctx, s.DB, "POST", url, hs, body)
	if err != nil {
		return 0, nil, err
	}
	return res.Status, res.Body, nil
}
