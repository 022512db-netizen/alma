package cronops

import (
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RecentConversation is cronService.ts recentConversation(messages, 8,
// 400): the last few things said in a conversation (the rows of
// getActivePathMessages), for a run that works beside it. G249: the busy
// main conversation's side reply reads it. A long one keeps its start and
// its end, where the question or the offer is; the newest reply gets the
// most room (Discord: fan, "she forgets what she just said").
func RecentConversation(messages []any) string {
	const max, clipAt, lastReplyAt = 8, 400, 1600
	if len(messages) > 24 {
		messages = messages[len(messages)-24:]
	}
	type said struct{ role, text string }
	var all []said
	for _, v := range messages {
		m, _ := jsonx.AsObject(v)
		if m == nil {
			continue
		}
		msg, _ := jsonx.AsObject(m.Val("message"))
		if msg == nil {
			continue
		}
		role, _ := msg.Val("role").(string)
		if role != "user" && role != "assistant" {
			continue
		}
		parts, _ := msg.Val("parts").([]any)
		var texts []string
		for _, p := range parts {
			po, _ := jsonx.AsObject(p)
			if po == nil || po.Val("type") != "text" {
				continue
			}
			if t, ok := po.Val("text").(string); ok {
				texts = append(texts, t)
			}
		}
		text := jsonx.TrimJS(collapseJSSpace(strings.Join(texts, " ")))
		// Earlier routine prompts are not the conversation.
		if text == "" || cronPromptRe.MatchString(text) {
			continue
		}
		all = append(all, said{role, text})
	}
	if len(all) > max {
		all = all[len(all)-max:]
	}
	last := -1
	for i, l := range all {
		if l.role == "assistant" {
			last = i
		}
	}
	lines := make([]string, len(all))
	for i, l := range all {
		at := clipAt
		if i == last {
			at = lastReplyAt
		}
		lines[i] = l.role + ": " + clipMiddle(l.text, at)
	}
	return strings.Join(lines, "\n")
}

// clipMiddle is clipMiddle(text, max): over max UTF-16 units, the first
// quarter and the last three, no surrogate pair cut in two.
func clipMiddle(text string, max int) string {
	u := utf16.Encode([]rune(text))
	if len(u) <= max {
		return text
	}
	head, tail := max/4, len(u)-(max-max/4)
	if u[head-1] >= 0xD800 && u[head-1] < 0xDC00 {
		head--
	}
	if u[tail] >= 0xDC00 && u[tail] < 0xE000 {
		tail++
	}
	return string(utf16.Decode(u[:head])) + " … " + string(utf16.Decode(u[tail:]))
}

// collapseJSSpace is s.replace(/\s+/g, ' ').
func collapseJSSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if jsonx.IsJSSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}
