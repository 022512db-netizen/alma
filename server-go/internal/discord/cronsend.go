package discord

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/httpx"
)

// ErrDefer is what CronSend returns when Node must send (the same cases
// the /send route defers: an id or text Go would read differently, the
// system proxy, Node's client not wired to this package's REST).
var ErrDefer = httpx.ErrDefer

// CronSend is server.ts cronSendToDiscord (G13): a routine's result sent to
// a channel as discordBridge.sendMessageParts(channelId, text) does —
// sendMessagePartsDedup's 10 s dedup claim, channels.fetch, the parts of
// splitDiscordMessage with no reply reference, the bot's history line —
// run as the /send route runs it, with Node's errors: "Discord bot not
// active" with no bridge, and "sendMessage returned null for channel X"
// when the bridge answers null (no bot, a duplicate, an unknown or
// non-text channel, a failed part).
func (rt *Runtime) CronSend(ctx context.Context, channelID, text string) error {
	if !reID.MatchString(channelID) || text == "" {
		return ErrDefer
	}
	// The bridge's key for replyToMessageId undefined.
	fields := map[string]any{"channelId": channelID, "text": text}
	c, inactive, err := rt.state(ctx, "send", fields)
	if err != nil {
		return err
	}
	if inactive {
		err := errors.New("Discord bot not active")
		log.Printf("[CronService] Discord delivery error: %v", err)
		return err
	}
	null := func() error {
		c.finish(nil)
		err := fmt.Errorf("sendMessage returned null for channel %s", channelID)
		log.Printf("[CronService] Discord delivery error: %v", err)
		return err
	}
	if c.st.NoBot || c.st.Suppressed {
		return null()
	}
	if c.st.Claim != nil {
		c.claim = map[string]any{"channelId": channelID, "text": text, "replyTo": nil, "claim": *c.st.Claim}
	}
	textCh, err := c.fetchChannel(channelID)
	if err == errDefer {
		return c.deferRoute()
	}
	if err != nil || !textCh {
		return null()
	}
	var ids []any
	for _, part := range splitDiscordMessage(text) {
		p := part
		id, err := c.sendPayload(channelID, wireBody{json: messageBody(&p, "", 0, nil)})
		if err != nil {
			return null()
		}
		if authbase.IsUndef(id) {
			id = nil
		}
		ids = append(ids, id)
	}
	c.finish(map[string]any{"kind": "send", "channelId": channelID, "text": text, "ids": ids})
	if len(ids) == 0 {
		return fmt.Errorf("sendMessage returned null for channel %s", channelID)
	}
	return nil
}
