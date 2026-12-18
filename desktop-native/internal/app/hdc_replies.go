package app

// The replies a finished turn suggests over the composer, after Claude
// Code's own suggestion (herdr/replies.go): the host's tool model writes
// them (POST /api/herdr/replies); without one, or on an older Alma, they
// are the offers read out of the agent's last message. Asked once per
// turn, never while the agent works.

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdcLastTurn is the agent's last message and the user's ask before it,
// when the chat ends on that message ("" when the user spoke since).
func hdcLastTurn(items []herdr.ChatItem) (id, reply, ask string) {
	at := -1
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind == herdr.KindUser {
			return "", "", ""
		}
		if it.Kind == herdr.KindAssistant && !it.Streaming && strings.TrimSpace(it.Text) != "" {
			at = i
			break
		}
	}
	if at < 0 {
		return "", "", ""
	}
	for i := at - 1; i >= 0; i-- {
		if items[i].Kind == herdr.KindUser && !items[i].Queued {
			ask = items[i].Text
			break
		}
	}
	return items[at].ID, items[at].Text, ask
}

// hdcRepliesParse reads the route's answer: made is whether the tool model
// wrote them (then even none is the answer), off whether suggestions are
// switched off.
func hdcRepliesParse(v any) (replies []string, made, off bool) {
	m, _ := v.(map[string]any)
	if m == nil {
		return nil, false, false
	}
	if list, ok := m["replies"].([]any); ok {
		for _, x := range list {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				replies = append(replies, strings.TrimSpace(s))
			}
		}
	}
	made, _ = m["made"].(bool)
	reason, _ := m["reason"].(string)
	return replies, made, reason == "off"
}

func (a *App) hdcRepliesEffect(sel *hdcSel, ps *hdcPaneSt, items []herdr.ChatItem) {
	pane := sel.Pane
	id, reply, ask := hdcLastTurn(items)
	busy := pane.AgentStatus == "working" || pane.AgentStatus == "blocked"
	dep := pane.ID + "|" + id + "|" + strconv.Itoa(len(reply)) + "|" + strconv.FormatBool(busy)
	if e := ps.effects["replies"]; e == nil || e.dep != dep {
		ps.replies = nil
	}
	if busy || id == "" {
		ps.effect("replies", dep, func(context.Context) {})
		return
	}
	be := sel.Backend
	ps.effect("replies", dep, func(ctx context.Context) {
		// A moment for the turn to settle: the reply may still be growing.
		if !hdcSleep(ctx, 600*time.Millisecond) {
			return
		}
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := be.Post(rctx, "/api/herdr/replies", map[string]any{"pane_id": pane.ID, "reply": reply, "ask": ask, "agent": pane.Agent})
		if ctx.Err() != nil {
			return
		}
		var next []string
		if err == nil && res.OK {
			got, made, off := hdcRepliesParse(res.JSON)
			switch {
			case off:
			case made:
				next = got
			default:
				next = herdr.ReplyOffers(reply)
			}
		} else {
			next = herdr.ReplyOffers(reply) // no tool model reachable, or an older Alma (404)
		}
		a.update(func() {
			if ctx.Err() == nil {
				ps.replies = next
			}
		})
	})
}
