package discord

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G20c: the brain's own sends (internal/discordbridge). Node hands the
// brain, with each message and command it forwards, what op 'state' would
// answer for a send to that channel (BrainState: the client's REST id,
// options and headers, the channel's cache entry), so a reply, the /new
// answer and the typing loop go out through this package's REST manager
// without a call into Node. Go makes them only where discord.js would make
// no request but these (the channel is cached and not partial); anything
// else is ErrDefer and the brain hands the send to Node's bot.
//
// What the brain leaves out: the 'sent' cache add discord.js makes from the
// response (the gateway's MESSAGE_CREATE adds the same message moments
// later), and the history line, which the brain writes to its own ledger.

// BrainState is op 'state”s answer for a send, as the brain got it.
type BrainState = json.RawMessage

// brainCall is a routeCall from the state the brain holds.
func (rt *Runtime) brainCall(ctx context.Context, raw BrainState, channelID string) (*routeCall, bool, error) {
	if len(raw) == 0 || !reID.MatchString(channelID) {
		return nil, false, ErrDefer
	}
	if rt.owned.Load() == nil && providers.SystemProxy(ctx, rt.cfg.DB, "discord.com") {
		return nil, false, ErrDefer
	}
	var st nodeState
	if json.Unmarshal(raw, &st) != nil {
		return nil, false, ErrDefer
	}
	if st.RestID == "" || strings.TrimRight(st.API, "/") != APIBase || st.Version == "" || len(st.Headers) == 0 {
		return nil, false, ErrDefer
	}
	ch := st.Channel
	if ch == nil || ch.Partial {
		return nil, false, ErrDefer // channels.fetch would ask the API
	}
	t, ok := rawInt(ch.Type)
	if !ok {
		return nil, false, ErrDefer
	}
	k, ok := channelCap(t)
	if !ok {
		return nil, false, ErrDefer
	}
	c := &routeCall{rt: rt, ctx: context.WithoutCancel(ctx), st: &st, route: "send"}
	return c, k == capText, nil
}

// unauthorizedDone tells Node a 401 cleared the token (op 'done').
func (c *routeCall) unauthorizedDone() {
	if c.unauthorized {
		c.adds = nil
		c.finish(nil)
	}
}

// BrainSend is DiscordBot.sendMessageParts(channelId, text, replyTo) for a
// send the brain has claimed: every part's id, or nil when it failed (as
// Node's null). ErrDefer: Node's bot must send.
func (rt *Runtime) BrainSend(ctx context.Context, raw BrainState, channelID, text, replyTo string) ([]any, error) {
	c, textCh, err := rt.brainCall(ctx, raw, channelID)
	if err != nil {
		return nil, err
	}
	if !textCh {
		return nil, nil // !('send' in channel)
	}
	if replyTo != "" && !reID.MatchString(replyTo) {
		return nil, ErrDefer
	}
	var ids []any
	for i, part := range splitDiscordMessage(text) {
		ref := ""
		if i == 0 {
			ref = replyTo
		}
		p := part
		id, err := c.sendPayload(channelID, wireBody{json: messageBody(&p, ref, 0, nil)})
		if err != nil {
			rt.cfg.Logf("[DiscordBot] sendMessage error: %v", err)
			c.unauthorizedDone()
			return nil, nil
		}
		if authbase.IsUndef(id) {
			id = nil
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// BrainTyping is DiscordBot.sendTyping(channelId); its errors are ignored
// there too. ErrDefer: Node's bot must send it.
func (rt *Runtime) BrainTyping(ctx context.Context, raw BrainState, channelID string) error {
	c, textCh, err := rt.brainCall(ctx, raw, channelID)
	if err != nil {
		return err
	}
	if !textCh {
		return nil
	}
	if _, err := c.request(http.MethodPost, "/channels/"+channelID+"/typing", "", wireBody{}); err != nil {
		c.unauthorizedDone()
	}
	return nil
}
