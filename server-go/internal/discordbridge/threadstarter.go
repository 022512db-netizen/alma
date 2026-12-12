package discordbridge

import (
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A thread made from a message (Create Thread on it) has that message as
// its first entry, but only as a THREAD_STARTER_MESSAGE that points at the
// parent channel: the text and the files are in the parent, under the
// thread's own id. A turn started in such a thread was given "summarise the
// message above" with nothing above it, and the model went looking for it
// on its own (Discord: 思维怪怪). The first message the bot answers in a
// thread now carries the starter message, as a reply carries its quote.

// starterMax is how much of the starter message's text a turn is given.
const starterMax = 4000

// starterPending: a message in this thread would fetch its starter.
func (b *Bot) starterPending(channelID string) bool {
	if b.own == nil {
		return false
	}
	if _, done := b.starters.Load(channelID); done {
		return false
	}
	return b.own.ThreadParent(channelID) != ""
}

// withThreadStarter puts the thread's starter message in front of the
// first text the bot answers in it, with the starter's files.
func (b *Bot) withThreadStarter(channelID, processed string, images, audio *[]string, files *[]any) string {
	if !b.starterPending(channelID) {
		return processed
	}
	parent := b.own.ThreadParent(channelID)
	b.starters.Store(channelID, true)
	ctx, cancel := b.opCtx()
	defer cancel()
	// A thread made from a message has that message's id.
	r, err := b.own.FetchMessage(ctx, parent, channelID)
	if err != nil || r == nil {
		return processed
	}
	return starterText(r, b.own.BotID(), processed, func() {
		b.attachments(r, parent, "discord_starter_", images, audio, files)
	})
}

// starterText is the text with the starter message's quote in front.
func starterText(r *jsonx.Object, botID, processed string, attach func()) string {
	content, _ := r.Val("content").(string)
	quoted := cut16(embedText(r, content), starterMax)
	attach()
	if jsonx.TrimJS(quoted) == "" {
		return processed
	}
	who := displayName(r.Val("author")) + "'s"
	if botID != "" && str(get(r, "author", "id")) == botID {
		who = "your"
	}
	return `[This thread was started from ` + who + ` message in the parent channel: "` + quoted + `"] ` + processed
}
