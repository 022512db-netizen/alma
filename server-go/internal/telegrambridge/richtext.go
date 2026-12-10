package telegrambridge

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Rich messages (Bot API 10.1): a formatted message arrives as
// message.rich_message {blocks: [RichBlock…]} with no text and no caption,
// so everything that reads text || caption saw nothing and the group
// history, the group log and state.json said "[media]" (X: @Orz_C).
// withRichText gives such a message (and the message it replies to) a
// plain text, as Node's withRichText (electron/channels/telegram-rich-text.ts)
// does, before anything reads it.

// withRichText sets msg.text to the plain text of msg.rich_message when the
// message has neither text nor caption; reply_to_message likewise.
func withRichText(msg any) {
	for _, m := range []any{msg, get(msg, "reply_to_message")} {
		o, ok := jsonx.AsObject(m)
		if !ok || str(o.Val("text")) != "" || str(o.Val("caption")) != "" {
			continue
		}
		if t := richMessageText(o.Val("rich_message")); t != "" {
			o.Set("text", t)
		}
	}
}

// richMessageText is a RichMessage as plain text: one line per block.
func richMessageText(rich any) string {
	blocks, _ := get(rich, "blocks").([]any)
	return strings.TrimSpace(richBlocksText(blocks))
}

func richBlocksText(blocks []any) string {
	var lines []string
	for _, b := range blocks {
		if t := richBlockText(b); strings.TrimSpace(t) != "" {
			lines = append(lines, t)
		}
	}
	return strings.Join(lines, "\n")
}

// richCaption is a RichBlockCaption (or, for a table, a RichText).
func richCaption(c any) string {
	if c == nil {
		return ""
	}
	if _, isObj := jsonx.AsObject(c); isObj && get(c, "type") == nil {
		t := richText(get(c, "text"))
		if cr := richText(get(c, "credit")); cr != "" {
			t = strings.TrimSpace(t + " — " + cr)
		}
		return t
	}
	return richText(c)
}

func withCaption(head string, caption any) string {
	if c := richCaption(caption); c != "" {
		return head + " " + c
	}
	return head
}

func richBlockText(b any) string {
	switch str(get(b, "type")) {
	case "paragraph", "heading", "pre", "footer":
		return richText(get(b, "text"))
	case "pullquote":
		return withCredit(richText(get(b, "text")), get(b, "credit"))
	case "mathematical_expression":
		return str(get(b, "expression"))
	case "list":
		items, _ := get(b, "items").([]any)
		var out []string
		for _, it := range items {
			label := str(get(it, "label"))
			if label == "" {
				label = "-"
			}
			box := ""
			if jsTruthy(get(it, "has_checkbox")) {
				box = "[ ] "
				if jsTruthy(get(it, "is_checked")) {
					box = "[x] "
				}
			}
			sub, _ := get(it, "blocks").([]any)
			out = append(out, label+" "+box+richBlocksText(sub))
		}
		return strings.Join(out, "\n")
	case "blockquote", "expandable_blockquote":
		sub, _ := get(b, "blocks").([]any)
		return withCredit(quoteLines(richBlocksText(sub)), get(b, "credit"))
	case "collage", "slideshow":
		sub, _ := get(b, "blocks").([]any)
		t := richBlocksText(sub)
		if c := richCaption(get(b, "caption")); c != "" {
			t = strings.TrimSpace(t + "\n" + c)
		}
		return t
	case "table":
		rows, _ := get(b, "cells").([]any)
		var out []string
		if c := richCaption(get(b, "caption")); c != "" {
			out = append(out, c)
		}
		for _, r := range rows {
			cells, _ := r.([]any)
			var cs []string
			for _, c := range cells {
				cs = append(cs, richText(get(c, "text")))
			}
			out = append(out, strings.Join(cs, " | "))
		}
		return strings.Join(out, "\n")
	case "details":
		sub, _ := get(b, "blocks").([]any)
		return strings.TrimSpace(richText(get(b, "summary")) + "\n" + richBlocksText(sub))
	case "map":
		return withCaption("[map]", get(b, "caption"))
	case "photo":
		return withCaption("[photo]", get(b, "caption"))
	case "video":
		return withCaption("[video]", get(b, "caption"))
	case "animation":
		return withCaption("[animation]", get(b, "caption"))
	case "audio":
		return withCaption("[audio]", get(b, "caption"))
	case "voice_note":
		return withCaption("[voice]", get(b, "caption"))
	case "document":
		head := "[file]"
		if n := str(get(b, "document", "file_name")); n != "" {
			head = "[file: " + n + "]"
		}
		return withCaption(head, get(b, "caption"))
	}
	// divider, anchor, buttons, thinking, and block types added later:
	// their text if they have one.
	return richText(get(b, "text"))
}

func withCredit(t string, credit any) string {
	if cr := richText(credit); cr != "" {
		return t + " — " + cr
	}
	return t
}

func quoteLines(t string) string {
	if t == "" {
		return ""
	}
	return "> " + strings.ReplaceAll(t, "\n", "\n> ")
}

// richText is a RichText as plain text: a string, an array of RichText, or
// an object whose words are its text (a custom emoji's alternative text, a
// formula's source).
func richText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var sb strings.Builder
		for _, e := range x {
			sb.WriteString(richText(e))
		}
		return sb.String()
	case *jsonx.Object:
		switch str(x.Val("type")) {
		case "custom_emoji":
			return str(x.Val("alternative_text"))
		case "mathematical_expression":
			return str(x.Val("expression"))
		case "button":
			return richText(get(x.Val("button"), "text"))
		}
		return richText(x.Val("text"))
	}
	return ""
}
