package feishubridge

import (
	"context"
	"errors"
	"log"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// callTrace logs each call into Node under ALMA_GO_LAZY_TRACE=1 (what wakes
// a lazy Node for a bot that runs in Go).
var callTrace = os.Getenv("ALMA_GO_LAZY_TRACE") == "1"

// call is one call of the brain into its bot in Node:
// /__alma_go/feishu-rt {op:'bridge', id, call, args} → {ok, result | error}.
// The calls are FeishuBridge.goBridgeCall's cases.
func (b *Bot) call(name string, args *jsonx.Object) (any, error) {
	if args == nil {
		args = jsonx.NewObject()
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	defer cancel()
	if callTrace {
		log.Printf("[FeishuBridge] bridge call %s %s", name, jsonx.MarshalString(args))
	}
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
	if args == nil {
		args = []any{}
	}
	return b.call("bot", obj("method", method, "args", args))
}

// sendMessage is FeishuBot.sendMessage(chatId, text, replyTo?, inTopic?):
// the sent message's id ("" for none). It never throws in Node.
func (b *Bot) sendMessage(chatID, text, replyTo string, inTopic bool) string {
	if id, _, _, ok := b.goSend(chatID, text, replyTo, inTopic); ok {
		return id
	}
	args := []any{chatID, text}
	if replyTo != "" || inTopic {
		args = append(args, optStr(replyTo), inTopic)
	}
	v, err := b.botCall("sendMessage", args...)
	if err != nil {
		b.logf("sendMessage: %v", err)
	}
	return str(v)
}

// sendMessageWithOutcome is FeishuBot.sendMessageWithOutcome: how the send
// went — 'sent', 'failed' (a definite rejection before any chunk landed) or
// 'unknown'.
func (b *Bot) sendMessageWithOutcome(chatID, text, replyTo string, inTopic bool) (string, error) {
	delivery, _, err := b.sendMessageWithTopic(chatID, text, replyTo, inTopic)
	return delivery, err
}

// sendMessageWithTopic is sendMessageWithOutcome with the outcome's
// threadId: the topic the reply landed in, when it was sent in one.
func (b *Bot) sendMessageWithTopic(chatID, text, replyTo string, inTopic bool) (delivery, topic string, err error) {
	if _, delivery, topic, ok := b.goSend(chatID, text, replyTo, inTopic); ok {
		return delivery, topic, nil
	}
	args := []any{chatID, text}
	if replyTo != "" || inTopic {
		args = append(args, optStr(replyTo), inTopic)
	}
	v, err := b.botCall("sendMessageWithOutcome", args...)
	if err != nil {
		return "", "", err
	}
	return str(get(v, "delivery")), str(get(v, "threadId")), nil
}

// bindOpenedTopic is FeishuBridge.bindOpenedTopic: the topic a reply opened
// (replyInThread) gets the turn's thread, so what the user writes in it
// next continues that conversation.
func (b *Bot) bindOpenedTopic(g *gen, topic string) {
	if topic == "" {
		return
	}
	b.mu.Lock()
	opens := g.opensTopic
	g.opensTopic = false
	b.mu.Unlock()
	if !opens {
		return
	}
	if err := b.setActiveThread(g.channelID, mappingUserID(true, "", topic), g.threadID); err != nil {
		b.logf("bind opened topic: %v", err)
	}
}
