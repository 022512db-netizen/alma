package cronops

import (
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RecentConversation is cronService.ts recentConversation(messages, 8,
// 400): the last few things said in a conversation (the rows of
// getActivePathMessages), for a run that works beside it. G249: the busy
// main conversation's side reply reads it.
func RecentConversation(messages []any) string {
	const max, clipAt = 8, 400
	if len(messages) > 24 {
		messages = messages[len(messages)-24:]
	}
	var lines []string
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
		if u := utf16.Encode([]rune(text)); len(u) > clipAt {
			text = string(utf16.Decode(u[:clipAt])) + "…"
		}
		lines = append(lines, role+": "+text)
	}
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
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
