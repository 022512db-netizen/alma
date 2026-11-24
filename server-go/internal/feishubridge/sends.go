package feishubridge

import (
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/feishu"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G20b: the bot's text sends and reactions, run here through lark-cli the
// way FeishuBot does (feishu-bot.ts api / sendMessageWithOutcome /
// addReaction / removeReaction), with the send's bookkeeping in the group
// ledger. They are Go's while the ledger is, Go knows the bot's lark-cli
// profile and ALMA_NODE_FS_SEND is not set; otherwise each is the old
// 'bot' call. The photo and file sends stay Node's.
const EnvNodeSend = "ALMA_NODE_FS_SEND"

func (b *Bot) sendsInGo() bool {
	return b.ledger != nil && b.profileKnown && b.s.cfg.CLI != nil && inGo(EnvNodeSend)
}

// api is FeishuBot.api: `lark-cli <profile> api METHOD PATH --as bot`.
func (b *Bot) api(method, path string, params, data *jsonx.Object) (any, error) {
	args := append([]string{}, b.profile...)
	args = append(args, "api", method, path, "--as", "bot")
	if params != nil {
		args = append(args, "--params", jsonx.MarshalString(params))
	}
	if data != nil {
		args = append(args, "--data", jsonx.MarshalString(data))
	}
	res, err := b.s.cfg.CLI.Run(b.ctx, args, 60*time.Second, "", nil)
	if err != nil {
		return nil, err
	}
	return feishu.APIResult(res, "api "+method+" "+path)
}

func textContent(text string) string { return jsonx.MarshalString(obj("text", text)) }

// goSend is sendMessageWithOutcome: ok=false when Node is to send it.
func (b *Bot) goSend(chatID, text, replyTo string, inTopic bool) (messageID, delivery string, ok bool) {
	if !b.sendsInGo() {
		return "", "", false
	}
	var chunks []string
	var line string
	if b.owned {
		// G21a: no Node to hand it to — a cut through a pair leaves U+FFFD.
		chunks, line = feishu.SplitTextLossy(text), chanops.Cut16Lossy(text, 200)
	} else {
		chunks, ok = feishu.SplitText(text)
		if !ok {
			return "", "", false
		}
		// The bookkeeping line is text.substring(0, 200); a cut through a pair
		// (a lone half Go cannot carry) leaves the send to Node.
		if line, ok = chanops.Cut16(text, 200); !ok {
			return "", "", false
		}
	}
	var sent any
	sentChunks := 0
	for i, c := range chunks {
		var d any
		var err error
		// Only the first chunk is a reply; the rest follow as plain
		// messages, except in a topic, where they all stay in it.
		if replyTo != "" && (i == 0 || inTopic) {
			d, err = b.api("POST", "/open-apis/im/v1/messages/"+replyTo+"/reply", nil, obj("msg_type", "text", "content", textContent(c)))
		} else {
			d, err = b.api("POST", "/open-apis/im/v1/messages", obj("receive_id_type", "chat_id"),
				obj("receive_id", chatID, "msg_type", "text", "content", textContent(c)))
		}
		if err != nil {
			b.logf("sendMessage error: %v", err)
			var rej *feishu.RejectedError
			if sentChunks == 0 && errors.As(err, &rej) {
				return str(sent), "failed", true
			}
			return str(sent), "unknown", true
		}
		sentChunks++
		if id := get(d, "message_id"); jsonx.Truthy(id) {
			sent = id
		}
	}
	b.ledger.reply(chatID, line, sent)
	return str(sent), "sent", true
}

// addReaction is FeishuBot.addReaction: the reaction's id ("" for none).
func (b *Bot) addReaction(messageID, emojiType string) string {
	if !b.sendsInGo() {
		v, err := b.botCall("addReaction", messageID, emojiType)
		if err != nil {
			return ""
		}
		return str(v)
	}
	d, err := b.api("POST", "/open-apis/im/v1/messages/"+messageID+"/reactions", nil, obj("reaction_type", obj("emoji_type", emojiType)))
	if err != nil {
		b.logf("addReaction error: %v", err)
		return ""
	}
	return str(get(d, "reaction_id"))
}

// removeReaction is FeishuBot.removeReaction (errors are logged only).
func (b *Bot) removeReaction(messageID, reactionID string) {
	if !b.sendsInGo() {
		_, _ = b.botCall("removeReaction", messageID, reactionID)
		return
	}
	if _, err := b.api("DELETE", "/open-apis/im/v1/messages/"+messageID+"/reactions/"+reactionID, nil, nil); err != nil {
		b.logf("removeReaction error: %v", err)
	}
}
