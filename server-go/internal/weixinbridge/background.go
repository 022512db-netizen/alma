package weixinbridge

import (
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/channelcontinue"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Replies the bot did not start: what lands in a thread bound to a WeChat
// chat while no WeChat message waits for it, as the Telegram bridge's
// completionFallback forwards them.
//
//   - a turn that ends with no pending generation: one the desktop (or
//     iOS) started on the thread, the startup recovery of a reply that was
//     being written when the app quit, a generation that outlived the
//     handler (expired detach), a resumed run;
//   - a finished message written into the thread outside a turn: a
//     routine's result (cron isolated + sourceThreadId), a check-in, the
//     personal agent's side reply or dispatched run's result, POST
//     /api/threads/:id/notify.
//
// Before this every one of them stayed on the desktop: only a completion
// with a pending (or steered) WeChat generation was ever sent.

// stopQuietMS: a completion right after /stop is the stopped turn's last
// snapshot, not an answer.
const stopQuietMS = 30 * 1000

// forwardedCap bounds the delivered-message set.
const forwardedCap = 512

// mappedConversation is the WeChat conversation the thread is bound to
// (its active mapping).
func (b *Bot) mappedConversation(threadID string) (string, bool, error) {
	db, err := b.db()
	if err != nil {
		return "", false, err
	}
	var conv string
	err = db.QueryRow(`SELECT external_chat_id FROM channel_mappings WHERE platform = ? AND thread_id = ? AND is_active = 1 ORDER BY updated_at DESC LIMIT 1`, platform, threadID).Scan(&conv)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return conv, err == nil && conv != "", err
}

// markDelivered records a message as sent to WeChat; false when it already
// was. Called with b.mu held.
func (b *Bot) markDelivered(threadID, messageID string) bool {
	if messageID == "" {
		return true
	}
	if b.forwarded[messageID] || b.lastDelivered[threadID] == messageID {
		return false
	}
	if len(b.forwarded) >= forwardedCap {
		b.forwarded = map[string]bool{}
	}
	b.forwarded[messageID] = true
	b.lastDelivered[threadID] = messageID
	return true
}

// backgroundPost reads a message_added frame: the row id when it is a
// finished assistant message (text only, nothing streaming), and whether
// it is one of the personal agent's posts (metadata.personal).
func backgroundPost(row *jsonx.Object) (id string, personal, ok bool) {
	if row == nil || jsonx.Truthy(row.Val("parentToolCallId")) {
		return "", false, false
	}
	id, _ = row.Val("id").(string)
	m, isObj := jsonx.AsObject(row.Val("message"))
	if id == "" || !isObj || m.Val("role") != "assistant" {
		return "", false, false
	}
	ps := parts(m)
	hasText := false
	for _, p := range ps {
		t := strField(p, "type")
		if strField(p, "state") == "streaming" {
			return "", false, false
		}
		switch {
		case isReplyTextType(t):
			if jsonx.TrimJS(strField(p, "text")) != "" {
				hasText = true
			}
		case t == "file" || t == "step-start":
		default:
			// Reasoning or a tool call: a turn's row, which its completion sends.
			return "", false, false
		}
	}
	if !hasText {
		return "", false, false
	}
	meta := row.Val("metadata")
	if !jsonx.Truthy(meta) {
		meta = m.Val("metadata")
	}
	switch strField(get(meta, "personal"), "type") {
	case "message", "routine":
		personal = true
	}
	return id, personal, true
}

// handleMessageAdded forwards a finished message written into a bound
// thread outside a WeChat turn. Called on the socket's reader.
func (b *Bot) handleMessageAdded(threadID string, row *jsonx.Object) {
	if threadID == "" {
		return
	}
	id, personal, ok := backgroundPost(row)
	if !ok {
		return
	}
	b.mu.Lock()
	_, steering := b.steered[threadID]
	pending := b.gens[threadID] != nil || steering
	b.mu.Unlock()
	// A row while a WeChat turn runs is that turn's, unless the personal
	// agent posted it on the side.
	if pending && !personal {
		return
	}
	go b.recoverGo("background post", func() { b.forwardPost(threadID, id, personal) })
}

func (b *Bot) forwardPost(threadID, messageID string, personal bool) {
	// A desktop thread a chat follows by /continue keeps its other posts in the app.
	if db, err := b.db(); err == nil && channelcontinue.IsAttached(db, threadID) {
		return
	}
	conv, ok, err := b.mappedConversation(threadID)
	if err != nil {
		b.logf("background post: %v", err)
		return
	}
	if !ok {
		return
	}
	if !personal {
		// A plain row while the thread generates is a turn's first row; the
		// turn's completion sends the answer.
		t, err := b.thread(threadID)
		if err != nil || t == nil || t.isGenerating {
			return
		}
	}
	b.mu.Lock()
	fresh := b.markDelivered(threadID, messageID)
	b.mu.Unlock()
	if !fresh {
		return
	}
	b.logf("Forwarding background message %s of thread %s to WeChat", messageID, threadID)
	b.complete(&gen{threadID: threadID, conversationID: conv, detached: true}, threadID, messageID)
}

// completionFallback sends the answer of a turn that ended with no WeChat
// generation waiting for it (the Telegram bridge's completionFallback).
func (b *Bot) completionFallback(threadID, assistantID, source string) {
	if b.foreignTurn(threadID, source, platform) {
		return
	}
	conv, ok, err := b.mappedConversation(threadID)
	if err != nil {
		b.logf("Fallback recovery error: %v", err)
		return
	}
	if !ok {
		return
	}
	id := assistantID
	if id == "" {
		rows, err := b.threadMessages(threadID)
		if err != nil {
			b.logf("Fallback recovery error: %v", err)
			return
		}
		for i := len(rows) - 1; i >= 0; i-- {
			if rows[i].msg != nil && rows[i].msg.Val("role") == "assistant" {
				id = rows[i].id
				break
			}
		}
		if id == "" {
			return
		}
	}
	b.mu.Lock()
	if b.gens[threadID] != nil {
		// A WeChat message started a turn meanwhile; its completion answers.
		b.mu.Unlock()
		return
	}
	if at, ok := b.stoppedAt[threadID]; ok && nowMS()-at < stopQuietMS {
		b.mu.Unlock()
		return
	}
	fresh := b.markDelivered(threadID, id)
	b.mu.Unlock()
	if !fresh {
		return
	}
	b.logf("Forwarding completion %s of thread %s to WeChat (no WeChat message waiting)", id, threadID)
	b.complete(&gen{threadID: threadID, conversationID: conv, detached: true}, threadID, id)
}

// adopt takes over the generations of a bot Node registered before this
// one (a Node child that restarted never stopped it): their handlers are
// gone, so each reply goes out on its own when its turn ends.
func (b *Bot) adopt(old *Bot) {
	old.mu.Lock()
	gens := old.gens
	old.gens = map[string]*gen{}
	steered := old.steered
	old.steered = map[string]steer{}
	delivered := old.lastDelivered
	old.lastDelivered = map[string]string{}
	old.mu.Unlock()
	for _, g := range gens {
		g.stopTimers()
	}
	b.mu.Lock()
	for tid, g := range gens {
		if b.gens[tid] != nil {
			continue
		}
		g.detached = true
		g.reqID = ""
		g.stopWatchdog = nil
		b.setGen(tid, g)
	}
	for tid, s := range steered {
		if _, ok := b.steered[tid]; !ok {
			b.steered[tid] = s
		}
	}
	for tid, id := range delivered {
		if _, ok := b.lastDelivered[tid]; !ok {
			b.lastDelivered[tid] = id
		}
	}
	adopted := make([]*gen, 0, len(gens))
	for _, g := range b.gens {
		if g.stopWatchdog == nil && g.detached {
			adopted = append(adopted, g)
		}
	}
	b.mu.Unlock()
	for _, g := range adopted {
		b.startWatchdog(g)
	}
	if len(gens) > 0 {
		b.logf("Adopted %d generation(s) from bot %s", len(gens), old.id)
	}
}

// foreignTurn is a completion on a desktop thread the chat follows by
// /continue (channelcontinue) that the chat did not send: it stays in the app.
func (b *Bot) foreignTurn(threadID, source string, platform string) bool {
	if channelcontinue.SourceIsPlatform(source, platform) {
		return false
	}
	db, err := b.db()
	return err == nil && channelcontinue.IsAttached(db, threadID)
}
