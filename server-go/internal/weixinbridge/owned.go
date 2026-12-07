package weixinbridge

import (
	"context"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G45: the WeChat bot's lifecycle in Go. With Config.Owned (EnvOwned in
// the child's env) Node's initializeWeixinBot makes no WeixinBridge: Go
// starts the bot at boot when settings.weixin.enabled, restarts it when a
// settings write changes the weixin section (restartSettingsDependents),
// and starts it after a QR login is confirmed (the login's 'start'), all
// without Node. Its brain is OwnedID; what it still asks of Node (a value
// Go does not read as Node does, /model with a plugin provider) reaches a
// headless WeixinBridge there, Node waking for it.
const (
	// EnvOwned tells Node that Go owns the bot (server.ts GO_WEIXIN_OWNED).
	EnvOwned = "ALMA_GO_WEIXIN_OWNED"
	// EnvNodeBot keeps the bot's lifecycle in Node.
	EnvNodeBot = "ALMA_NODE_WX_BOT"
	// OwnedID is the brain id of Go's own bot.
	OwnedID = "go-weixin"
)

// OwnedEnabled is the G45 kill switch (the transport must be Go's too).
func OwnedEnabled() bool { return os.Getenv(EnvNodeBot) != "1" }

// Owned is whether Go owns the bot's lifecycle.
func (s *Service) Owned() bool { return s.cfg.Owned && s.cfg.BotInGo }

// Boot is the boot's initializeWeixinBot.
func (s *Service) Boot() {
	if !s.Owned() {
		return
	}
	s.life.Lock()
	defer s.life.Unlock()
	s.initialize()
}

// initialize is initializeWeixinBot: the bot, when weixin.enabled.
func (s *Service) initialize() {
	if s.cfg.Settings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := s.cfg.Settings(ctx)
	if err != nil {
		s.cfg.Logf("[WeixinBot] Init error: %v", err)
		return
	}
	if !jsonx.Truthy(get(st, "weixin", "enabled")) {
		return
	}
	s.startBot(OwnedID)
}

// SettingsWritten is restartSettingsDependents' WeChat line: a weixin
// section that is truthy and changed restarts the bot.
func (s *Service) SettingsWritten(previous, current *jsonx.Object) {
	if !s.Owned() || current == nil {
		return
	}
	var prev any
	if previous != nil {
		prev = previous.Val("weixin")
	}
	cur := current.Val("weixin")
	if jsonx.Truthy(cur) && jsonx.MarshalString(prev) != jsonx.MarshalString(cur) {
		s.Restart()
	}
}

// Restart is restartWeixinBot: stop, then initialize (fire-and-forget, as
// Node's caller treats it).
func (s *Service) Restart() {
	if !s.Owned() {
		return
	}
	go func() {
		s.life.Lock()
		defer s.life.Unlock()
		s.Close() // WeixinBridge.stop
		s.initialize()
	}()
}

// LoginStart is the QR login's 'start' once a scan is confirmed: the
// bridge (made whatever weixin.enabled says) connects its brain unless it
// has one. The caller then adopts the login (Adopt).
func (s *Service) LoginStart() {
	s.life.Lock()
	defer s.life.Unlock()
	s.mu.Lock()
	running := len(s.bots) > 0
	s.mu.Unlock()
	if !running {
		s.startBot(OwnedID)
	}
}
