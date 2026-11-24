package discordbridge

import (
	"errors"

	"github.com/yetone/alma/server-go/internal/discord"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G20c: the brain's replies, the /new answer and the typing loop go out
// from Go — DiscordBridge.sendMessagePartsDedup's 10 s dedup (in
// internal/discord, which the /api/discord send route and the routine sends
// share), DiscordBot.sendMessageParts's REST requests and its history line
// (the ledger's 'reply'), DiscordBot.sendTyping. Node hands the brain the
// channel's send state with each message (noteSend); where it has none, or
// discord.js would make a request Go does not (an uncached or partial
// channel), the claimed send goes to Node's bot ('send' with claimed).
//
// The kill switch ALMA_NODE_DC_SEND=1 keeps the dedup and the sends Node's;
// the sends need the ledger in Go (ALMA_NODE_DC_LEDGER).
const EnvNodeSend = "ALMA_NODE_DC_SEND"

// noteSend keeps the channel's send state a forwarded message carries.
func (b *Bot) noteSend(channelID string, v any) {
	o, ok := jsonx.AsObject(v)
	if !b.sendGo || !ok || channelID == "" {
		return
	}
	raw := jsonx.Marshal(o)
	b.mu.Lock()
	b.sendState[channelID] = raw
	if id := str(o.Val("botId")); id != "" {
		b.botID = id
	}
	b.mu.Unlock()
}

func (b *Bot) sendStateOf(channelID string) ([]byte, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sendState[channelID], b.botID
}

func (b *Bot) sendPartsGo(channelID, text, replyTo string) ([]any, error) {
	rt := b.s.cfg.Discord
	if _, ok := rt.ClaimSend(channelID, text, replyTo); !ok {
		return nil, nil // '[DiscordBridge] Dedup sendMessage suppressed' (debugLog)
	}
	if b.own != nil {
		return b.ownSendParts(channelID, text, replyTo), nil // G21b
	}
	raw, botID := b.sendStateOf(channelID)
	ids, err := rt.BrainSend(b.ctx, raw, channelID, text, replyTo)
	if errors.Is(err, discord.ErrDefer) {
		v, err := b.call("send", obj("channelId", channelID, "text", text, "replyTo", optStr(replyTo), "claimed", true))
		a, _ := v.([]any)
		return a, err
	}
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	// recordGoSend('send'): the reply's history line and lastBotReplyTime.
	b.ledger.reply(channelID, cut16(text, 200), ids[0], optStr(botID))
	return ids, nil
}

// sendTyping is DiscordBot.sendTyping(channelId).
func (b *Bot) sendTyping(channelID string) {
	if b.own != nil {
		b.own.Typing(b.ctx, channelID) // G21b
		return
	}
	if b.sendGo {
		raw, _ := b.sendStateOf(channelID)
		if err := b.s.cfg.Discord.BrainTyping(b.ctx, raw, channelID); !errors.Is(err, discord.ErrDefer) {
			return
		}
	}
	_, _ = b.botCall("sendTyping", channelID)
}
