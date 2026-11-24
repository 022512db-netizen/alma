package discordbridge

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// call is one call of the brain into its bot in Node:
// /__alma_go/discord-rt {op:'bridge', id, call, args} → {ok, result | error}.
// The calls are DiscordBridge.goBridgeCall's cases.
func (b *Bot) call(name string, args *jsonx.Object) (any, error) {
	if args == nil {
		args = jsonx.NewObject()
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	defer cancel()
	body := obj("op", "bridge", "id", b.id, "call", name, "args", args)
	out, err := b.s.cfg.RT(ctx, body)
	if err != nil {
		return nil, err
	}
	if out.Val("ok") != true {
		msg := str(out.Val("error"))
		if msg == "" {
			msg = "bridge call failed"
		}
		return nil, errors.New(name + ": " + msg)
	}
	return out.Val("result"), nil
}

// botCall is this.bot.<method>(...args) in Node; nil arguments are undefined.
func (b *Bot) botCall(method string, args ...any) (any, error) {
	if b.own != nil {
		return b.botOp(method, args), nil // G21b: the bot is Go's
	}
	return b.call("bot", obj("method", method, "args", args))
}

// sendParts is sendMessagePartsDedup(channelId, text, replyTo): the sent
// messages' ids (nil: suppressed by the dedup, or the send failed). With
// sendGo the dedup and the send are Go's (send.go); otherwise Node's.
func (b *Bot) sendParts(channelID, text, replyTo string) ([]any, error) {
	if b.sendGo {
		return b.sendPartsGo(channelID, text, replyTo)
	}
	v, err := b.call("send", obj("channelId", channelID, "text", text, "replyTo", optStr(replyTo)))
	a, _ := v.([]any)
	return a, err
}

// sendDedup is sendMessageDedup: the first part's id ("" for none).
func (b *Bot) sendDedup(channelID, text, replyTo string) (string, error) {
	a, err := b.sendParts(channelID, text, replyTo)
	if len(a) == 0 {
		return "", err
	}
	return str(a[0]), err
}

// startTypingLoop is DiscordBot.startTypingLoop(channelId): sendTyping now
// and every 5 s, for at most 10 minutes.
func (b *Bot) startTypingLoop(channelID string) func() {
	ctx, cancel := context.WithCancel(b.ctx)
	send := func() { go b.sendTyping(channelID) }
	send()
	go func() {
		start := time.Now()
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if ctx.Err() != nil || time.Since(start) > 10*time.Minute {
				return
			}
			send()
		}
	}()
	return cancel
}
