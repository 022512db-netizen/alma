package telegrambridge

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// call is one call of the brain into its bot in Node:
// /__alma_go/telegram-rt {op:'bridge', id, call, args} → {ok, result | error}.
// The calls are MessageBridge.goBridgeCall's cases.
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
	if v, handled, err := b.goBotCall(method, args); handled {
		return v, err
	}
	return b.call("bot", obj("method", method, "args", args))
}

// sendMessage is bot.sendMessage(chatId, text, undefined, replyTo, topicId):
// the sent message's id (0: none).
func (b *Bot) sendMessage(chatID int64, text string, replyTo, topicID int64) (int64, error) {
	v, err := b.botCall("sendMessage", chatID, text, nil, opt(replyTo), opt(topicID))
	return num(v), err
}

func (b *Bot) setReaction(chatID, messageID int64, emoji string) {
	_, _ = b.botCall("setReaction", chatID, messageID, emoji)
}

// startTypingLoop is TelegramBot.startTypingLoop(chatId, 3000, topicId):
// sendChatAction typing now and every 3 s, for at most 10 minutes.
func (b *Bot) startTypingLoop(chatID, topicID int64) func() {
	ctx, cancel := context.WithCancel(b.ctx)
	send := func() { go func() { _, _ = b.botCall("sendChatAction", chatID, "typing", opt(topicID)) }() }
	send()
	go func() {
		start := time.Now()
		t := time.NewTicker(3 * time.Second)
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
