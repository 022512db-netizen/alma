package weixinbridge

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// call is one call of the brain into its bot in Node:
// /__alma_go/weixin-rt {op:'bridge', id, call, args} → {ok, result | error}.
// The calls are WeixinBridge.goBridgeCall's cases.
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

// reply is a WeixinReply before Node turns the voice into audio: text, the
// files to send, and the voice — an audio file of the answer's, or (tts)
// the answer's text spoken, for a voice message answered without tools.
// With a voice, Node sends no text (the bubble is the answer).
type reply struct {
	text       string
	mediaFiles []string
	voiceFile  string
	tts        bool
}

// deliverTo hands a reply to Node: with a reqID it settles the promise
// WeixinBot awaits for that message (which sends it, and stops typing);
// without one it is WeixinBot.sendReply to the conversation.
func (b *Bot) deliverTo(reqID, conversationID string, r reply) {
	if b.s.cfg.BotInGo {
		b.deliverLocal(reqID, conversationID, r)
		return
	}
	args := obj("conversationId", conversationID)
	if reqID != "" {
		args.Set("reqId", reqID)
	}
	if r.text != "" {
		args.Set("text", r.text)
	}
	if len(r.mediaFiles) > 0 {
		files := make([]any, len(r.mediaFiles))
		for i, f := range r.mediaFiles {
			files[i] = f
		}
		args.Set("mediaFiles", files)
	}
	if r.voiceFile != "" {
		args.Set("voiceFile", r.voiceFile)
	}
	if r.tts {
		args.Set("tts", true)
	}
	if _, err := b.call("deliver", args); err != nil {
		b.logf("deliver: %v", err)
	}
}

// sendText is WeixinBot.sendTextMessage (the early send); its failure is
// dropped, as Node's .catch(() => {}).
func (b *Bot) sendText(conversationID, text string) {
	if b.s.cfg.BotInGo {
		if t := b.s.Transport(); t != nil {
			if err := t.SendText(context.Background(), conversationID, text); err != nil {
				b.logf("send-text: %v", err)
			}
		}
		return
	}
	if _, err := b.call("send-text", obj("conversationId", conversationID, "text", text)); err != nil {
		b.logf("send-text: %v", err)
	}
}

// turnParts is buildWeixinParts(text, media) for the message reqID: Node
// holds the downloaded media.
func (b *Bot) turnParts(reqID, text string) (any, error) {
	if b.s.cfg.BotInGo {
		return b.turnPartsLocal(reqID, text), nil
	}
	v, err := b.call("turn-input", obj("reqId", reqID, "text", text))
	if err != nil {
		return nil, err
	}
	p, ok := get(v, "parts").([]any)
	if !ok {
		p = []any{}
	}
	return p, nil
}

// workspaceFor is getWorkspaceIdForChannel('weixin', conversationId).
func (b *Bot) workspaceFor(conversationID string) any {
	if id, ok := b.goWorkspace(conversationID); ok {
		if id != "" {
			return id
		}
		return nil
	}
	v, err := b.call("workspace", obj("conversationId", conversationID))
	if err != nil {
		b.logf("workspace: %v", err)
		return nil
	}
	if s := str(get(v, "workspaceId")); s != "" {
		return s
	}
	return nil
}

// updateThread is databaseService.updateThread(threadId, {title?, workspaceId?}).
func (b *Bot) updateThread(threadID string, title, workspaceID any) error {
	if err := b.goUpdateThread(threadID, title, workspaceID); !errors.Is(err, chanops.ErrNode) {
		return err
	}
	_, err := b.call("update-thread", obj("threadId", threadID, "title", title, "workspaceId", workspaceID))
	return err
}
