package feishubridge

import (
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// handleWsMessage is FeishuBridge.handleWsMessage. It runs on the socket's
// reader, so what Node does synchronously on an event happens here before the
// next event; anything that waits on Node runs on its own goroutine.
func (b *Bot) handleWsMessage(v any) {
	msg, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	typ, ok := msg.Val("type").(string)
	if !ok {
		return
	}
	data, ok := jsonx.AsObject(msg.Val("data"))
	if !ok {
		return
	}
	threadID, _ := data.Val("threadId").(string)
	switch typ {
	case "message_delta":
		messageID, _ := data.Val("messageId").(string)
		deltas, _ := data.Val("deltas").([]any)
		b.handleMessageDelta(threadID, messageID, deltas)
	case "message_added":
		// A turn's first row carries the reply's first text chunk; the
		// deltas only follow it.
		b.mu.Lock()
		if g := b.gens[threadID]; g != nil && !g.completed {
			addFrameText(g, data)
		}
		b.mu.Unlock()
	case "generation_completed":
		b.handleGenerationCompleted(threadID)
	case "generation_error":
		errText, _ := data.Val("error").(string)
		b.handleGenerationError(threadID, errText)
	}
}

func (b *Bot) recoverGo(what string, f func()) {
	defer func() {
		if p := recover(); p != nil {
			b.logf("%s handler panic: %v", what, p)
		}
	}()
	f()
}

func strField(o any, k string) string {
	s, _ := get(o, k).(string)
	return s
}

func isReplyTextType(t string) bool { return t == "text" || t == "output_text" }

// deltaText is the reply text one delta carries ("" when none).
func deltaText(d any) string {
	switch strField(d, "type") {
	case "text_append":
		if isReplyTextType(strField(d, "partType")) {
			return strField(d, "text")
		}
	case "text-delta":
		return strField(d, "textDelta")
	case "part_add":
		if isReplyTextType(strField(get(d, "part"), "type")) {
			return strField(get(d, "part"), "text")
		}
	}
	return ""
}

// addFrameText is bridgeEvents.ts's addBridgeFrameText: a full assistant
// row's text that its deltas did not bring, so the reply is the assistant's
// whole text, first chunk included.
func addFrameText(g *gen, row *jsonx.Object) {
	id, isStr := row.Val("id").(string)
	m, ok := jsonx.AsObject(row.Val("message"))
	if !isStr || !ok || m.Val("role") != "assistant" {
		return
	}
	var text strings.Builder
	for _, p := range parts(m) {
		if isReplyTextType(strField(p, "type")) {
			if s, ok := get(p, "text").(string); ok {
				text.WriteString(s)
			}
		}
	}
	t := text.String()
	if g.countedText == nil {
		g.countedText = map[string]string{}
	}
	counted := g.countedText[id]
	// A frame older than what the deltas already brought adds nothing.
	if len(t) <= len(counted) || !strings.HasPrefix(t, counted) {
		return
	}
	g.accumulatedText += t[len(counted):]
	g.countedText[id] = t
}

// handleMessageDelta is FeishuBridge.handleMessageDelta.
func (b *Bot) handleMessageDelta(threadID, messageID string, deltas []any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	g := b.gens[threadID]
	if g == nil || g.completed {
		return
	}
	if g.stopWatchdog != nil {
		g.lastActivity = nowMS()
	}
	for _, d := range deltas {
		if _, ok := jsonx.AsObject(d); !ok {
			continue
		}
		if t := deltaText(d); t != "" {
			g.accumulatedText += t
			if messageID != "" {
				if g.countedText == nil {
					g.countedText = map[string]string{}
				}
				g.countedText[messageID] += t
			}
			continue
		}
		pt := strField(get(d, "part"), "type")
		if strField(d, "type") == "part_add" && (pt == "tool-invocation" || strings.HasPrefix(pt, "tool-")) {
			g.toolStatus++
			g.hadToolCalls = true
			// The first tool call: what the reply has so far goes out now
			// (in the user's topic when they wrote in one).
			if g.toolStatus == 1 {
				if early := jsonx.TrimJS(g.accumulatedText); early != "" {
					ch, mid, inTopic, opens := g.channelID, g.userMessageID, g.inTopic, g.opensTopic
					go func() {
						if inTopic {
							if opens {
								if _, topic, err := b.sendMessageWithTopic(ch, early, mid, true); err == nil {
									b.bindOpenedTopic(g, topic)
								}
							} else {
								b.sendMessage(ch, early, mid, true)
							}
						} else {
							b.sendMessage(ch, early, "", false)
						}
					}()
					g.earlySentText = early
				}
			}
		}
	}
}

// textOf is the assistant message's 'text' parts joined by "\n", trimmed.
func textOf(msg *jsonx.Object) string {
	var texts []string
	for _, p := range parts(msg) {
		if strField(p, "type") == "text" {
			s, _ := get(p, "text").(string)
			texts = append(texts, s)
		}
	}
	return jsonx.TrimJS(strings.Join(texts, "\n"))
}

// textOrCompletion is the message's text, else its AttemptCompletion result.
func textOrCompletion(msg *jsonx.Object) string {
	if t := textOf(msg); t != "" {
		return t
	}
	for _, p := range parts(msg) {
		if strField(p, "type") == "tool-AttemptCompletion" && jsonx.Truthy(get(p, "output", "result")) {
			return jsonx.ToString(get(p, "output", "result"))
		}
	}
	return ""
}

// handleGenerationCompleted is FeishuBridge.handleGenerationCompleted: the
// part before Node's first await runs here, the rest on its own goroutine.
func (b *Bot) handleGenerationCompleted(threadID string) {
	b.mu.Lock()
	g := b.gens[threadID]
	if (g != nil && g.responseSent) || b.recentlySent[threadID] {
		b.mu.Unlock()
		return
	}
	// Marked at once, against any concurrent delivery.
	b.recentlySent[threadID] = true
	laterDelete(b, b.recentlySent, threadID, 60*time.Second)
	if g == nil {
		b.mu.Unlock()
		go b.recoverGo("completion fallback", func() { b.completionFallback(threadID) })
		return
	}
	// generation_completed means every tool round is done. (The commitment
	// follow-up is disabled for Feishu.)
	g.toolStatus = 0
	g.completed = true
	g.responseSent = true
	b.mu.Unlock()
	g.stopTimers()
	b.clearTypingReaction(g)
	go b.recoverGo("generation_completed", func() {
		attempted, err := b.deliver(g, threadID)
		if err != nil {
			b.logf("handleGenerationCompleted error: %v", err)
			b.mu.Lock()
			acc := g.accumulatedText
			b.mu.Unlock()
			if !attempted && jsonx.TrimJS(acc) != "" {
				b.sendMessage(g.channelID, acc, "", false)
			}
		}
		// finally: the slot empties, whatever is in it by then.
		b.mu.Lock()
		delete(b.gens, threadID)
		b.mu.Unlock()
	})
}

// completionFallback is the no-generation path: the thread's mapped chat
// gets the last assistant text (or its AttemptCompletion result).
func (b *Bot) completionFallback(threadID string) {
	chatID, _, ok, err := b.mappedChat(threadID)
	if err != nil || !ok {
		return
	}
	_, msg, err := b.lastAssistant(threadID)
	if err != nil || msg == nil {
		return
	}
	if text := textOrCompletion(msg); text != "" {
		if b.sendMessage(chatID, text, "", false) == "" {
			b.logf("Fallback recovery: sendMessage failed for chat: %s", chatID)
		}
	}
}

var (
	// JS's \s, for the patterns ported from the bridge.
	jsWS = `\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`
	// /(?:^|\s)(\/[\w./-]+\.(?:jpg|…|xlsx))\b/gi
	filePathRe      = regexp.MustCompile(`(?i)(?:^|[` + jsWS + `])(/[\w./-]+\.(?:jpg|jpeg|png|gif|webp|mp4|mp3|wav|pdf|zip|csv|xlsx))\b`)
	imageExtRe      = regexp.MustCompile(`(?i)\.(jpg|jpeg|png|gif|webp)$`)
	sentStatusStrip = regexp.MustCompile("[()（）.*_~`]")
	sentStatusRe    = regexp.MustCompile(`(?i)^(sent|done|已发送|已发|message sent|消息已发送)\.?!?$`)
	authErrorRe     = regexp.MustCompile(`(?i)authentication|token|unauthorized|401|signing in`)
)

// deliver is handleGenerationCompleted's try block: the stored reply minus
// what went out early, then its files. attempted is textDeliveryAttempted.
func (b *Bot) deliver(g *gen, threadID string) (attempted bool, err error) {
	finalText := ""
	if _, msg, err := b.lastAssistant(threadID); err == nil && msg != nil {
		finalText = textOrCompletion(msg)
	}
	b.mu.Lock()
	acc, early := g.accumulatedText, g.earlySentText
	b.mu.Unlock()
	if finalText == "" {
		finalText = jsonx.TrimJS(acc)
	}
	if early != "" && strings.HasPrefix(finalText, early) {
		finalText = jsonx.TrimJS(finalText[len(early):])
	}
	if finalText == "" {
		return false, nil
	}
	// A bare "(sent)" status: the content already went out through a tool.
	if sentStatusRe.MatchString(sentStatusStrip.ReplaceAllString(strings.ToLower(jsonx.TrimJS(finalText)), "")) {
		return false, nil
	}

	var filePaths []string
	for _, m := range filePathRe.FindAllStringSubmatch(finalText, -1) {
		if _, err := os.Stat(m[1]); err == nil {
			filePaths = append(filePaths, m[1])
		}
	}
	cleanedText := jsonx.TrimJS(filePathRe.ReplaceAllString(finalText, ""))
	if cleanedText != "" {
		logText, _ := htmlmd.UTF16Prefix(cleanedText, 500)
		if err := b.chatLog(g.channelID, "Alma", logText, true); err != nil {
			return false, err
		}
		replyTo := ""
		if g.isGroupChat {
			replyTo = g.userMessageID
		}
		attempted = true
		outcome, topic, err := b.sendMessageWithTopic(g.channelID, cleanedText, replyTo, g.inTopic)
		if err != nil {
			return true, err
		}
		b.bindOpenedTopic(g, topic)
		// Only a definite rejection may be retried: after a timeout the
		// message may already be in the chat, and a resend duplicates it.
		if outcome == "failed" && replyTo != "" {
			b.logf("sendMessage failed, retrying without replyTo...")
			retry, err := b.sendMessageWithOutcome(g.channelID, cleanedText, "", false)
			if err != nil {
				return true, err
			}
			if retry == "failed" {
				b.logf("sendMessage retry also failed for channel: %s", g.channelID)
			}
		}
	}
	// In a topic the attachments are replies to the user's message too, or
	// Feishu posts them to the group (a new topic in a topic group).
	topicReplyTo := ""
	if g.inTopic {
		topicReplyTo = g.userMessageID
	}
	for _, fp := range filePaths {
		if b.owned {
			if imageExtRe.MatchString(fp) {
				b.sendPhoto(g.channelID, fp, "", topicReplyTo, topicReplyTo != "")
			} else {
				b.sendFile(g.channelID, fp, "", topicReplyTo, topicReplyTo != "")
			}
			continue
		}
		method := "sendFile"
		if imageExtRe.MatchString(fp) {
			method = "sendPhoto"
		}
		args := []any{g.channelID, fp}
		if topicReplyTo != "" {
			args = append(args, nil, topicReplyTo, true)
		}
		if _, err := b.botCall(method, args...); err != nil {
			return attempted, err
		}
	}
	// The files the tool results name go out too (Node reads and sends them).
	if err := b.toolResultFiles(g.channelID, g.threadID, filePaths, topicReplyTo); err != nil {
		b.logf("sendFilesFromToolResults error: %v", err)
	}
	return attempted, nil
}

// handleGenerationError is FeishuBridge.handleGenerationError.
func (b *Bot) handleGenerationError(threadID, rawError string) {
	b.mu.Lock()
	g := b.gens[threadID]
	if g == nil {
		b.mu.Unlock()
		return
	}
	g.completed = true
	delete(b.gens, threadID)
	b.mu.Unlock()
	g.stopTimers()
	b.clearTypingReaction(g)
	text := "❌ 错误: " + summarizeError(rawError)
	go b.recoverGo("generation_error", func() { b.sendMessage(g.channelID, text, "", false) })
}

// summarizeError is handleGenerationError's message: errors often carry full
// stack traces, so only the message line (at most 500) goes to the chat, with
// a hint to sign in again when the provider's login is the cause.
func summarizeError(rawError string) string {
	if rawError == "" {
		rawError = "生成失败"
	}
	raw := jsonx.TrimJS(rawError)
	lines := strings.Split(raw, "\n")
	first := lines[0]
	for _, l := range lines {
		if t := jsonx.TrimJS(l); t != "" && !strings.HasPrefix(t, "at ") {
			first = l
			break
		}
	}
	summary, _ := htmlmd.UTF16Prefix(jsonx.TrimJS(first), 500)
	if authErrorRe.MatchString(raw) {
		summary += "\n💡 模型提供商登录已失效，请在 Alma 设置 → 模型提供商 中重新登录。"
	}
	return summary
}
