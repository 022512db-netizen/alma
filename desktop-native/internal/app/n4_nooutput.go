package app

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// n4: origin 0df66f52 + 11764307 (shared/lib/noOutputReply.ts). A background
// run's "（无输出）" notice says nothing, in whatever words the model put
// it: the row renders nothing. The message stays in the list (thread state
// is untouched); it is only unseen.

const n4NoOutputWords = `(?:no output|nothing to report|无输出|無輸出|没有输出|沒有輸出|无内容|出力なし)`

var (
	n4NoOutputBare = regexp.MustCompile(`(?i)^[\s"'` + "`" + `*_“”「」『』]*` + n4NoOutputWords + `[\s"'` + "`" + `*_“”「」『』。.]*$`)
	// Ending in the bracketed sentinel is the model's verdict of silence,
	// even after a stray line of narration.
	n4NoOutputTail = regexp.MustCompile(`(?i)[(（]\s*` + n4NoOutputWords + `\s*[)）][\s"'` + "`" + `*_“”「」『』。.]*$`)
	// Nothing but the bracket, with a stray token the model let slip
	// inside it ("(no output京)").
	n4NoOutputStray = regexp.MustCompile(`(?i)^[\s"'` + "`" + `*_“”「」『』]*[(（]\s*` + n4NoOutputWords + `[^()（）\n]{0,16}[)）][\s"'` + "`" + `*_“”「」『』。.]*$`)
)

// n4IsNoOutputSentinel is isNoOutputSentinel.
func n4IsNoOutputSentinel(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	return n4IsWholeNoOutputSentinel(t) || n4NoOutputTail.MatchString(t)
}

// n4IsWholeNoOutputSentinel is isWholeNoOutputSentinel: the sentinel and
// nothing else, no narration before it (a turn's real reply may end in
// "(no output)").
func n4IsWholeNoOutputSentinel(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	return n4NoOutputBare.MatchString(t) || n4NoOutputStray.MatchString(t)
}

var (
	n4NoOutputWordList   = []string{"no output", "nothing to report", "无输出", "無輸出", "没有输出", "沒有輸出", "无内容", "出力なし"}
	n4NoOutputLead       = regexp.MustCompile(`^[\s"'` + "`" + `*_“”「」『』]*`)
	n4NoOutputTrailOnly  = regexp.MustCompile(`^[\s"'` + "`" + `*_“”「」『』。.]*$`)
	n4NoOutputStrayRest  = regexp.MustCompile(`^[^()（）\n]{0,16}(?:[)）][\s"'` + "`" + `*_“”「」『』。.]*)?$`)
	n4NoOutputLeadSpaces = regexp.MustCompile(`^\s+`)
)

// n4CouldBecomeNoOutputSentinel is couldBecomeNoOutputSentinel: text
// streamed so far that may still end up as the whole sentinel ("（",
// "(no out"). Such a reply is held back while it streams, so it never
// shows and then vanishes.
func n4CouldBecomeNoOutputSentinel(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	t := n4NoOutputLead.ReplaceAllString(text, "")
	bracketed := strings.HasPrefix(t, "(") || strings.HasPrefix(t, "（")
	if bracketed {
		_, size := utf8.DecodeRuneInString(t)
		t = n4NoOutputLeadSpaces.ReplaceAllString(t[size:], "")
	}
	lower := strings.ToLower(t)
	if lower == "" {
		return true
	}
	for _, w := range n4NoOutputWordList {
		if strings.HasPrefix(w, lower) {
			return true
		}
		if !strings.HasPrefix(lower, w) {
			continue
		}
		rest := lower[len(w):]
		if bracketed && n4NoOutputStrayRest.MatchString(rest) || !bracketed && n4NoOutputTrailOnly.MatchString(rest) {
			return true
		}
	}
	return false
}

// n4IsSilentReply is isSilentReply: an assistant reply that says nothing
// but the sentinel — a posted notice, or a turn the model answered with
// just "（无输出）" (it does, after a system note such as a background task
// finishing). A tool call, a file, an image or handed-over resources make
// it a real reply. While it streams it is held back as long as it may still
// become the sentinel; the verdict is made on the finished reply.
func n4IsSilentReply(m *api.Message, streaming bool) bool {
	if m == nil || m.Role() != "assistant" || len(m.Message.Parts) == 0 {
		return false
	}
	if n4IsNoOutputNotice(m) {
		return true
	}
	texts := make([]string, 0, len(m.Message.Parts))
	for _, p := range m.Message.Parts {
		switch p.Type {
		case "text":
			texts = append(texts, p.Text)
		case "step-start", "reasoning":
		default:
			return false
		}
	}
	var res []json.RawMessage
	if msgMeta(m, "endResources", &res) && len(res) > 0 {
		return false
	}
	text := strings.TrimSpace(strings.Join(texts, "\n"))
	if text == "" {
		return false
	}
	if streaming {
		return n4CouldBecomeNoOutputSentinel(text)
	}
	return n4IsWholeNoOutputSentinel(text)
}

// n4IsNoOutputNotice is isNoOutputNotice: an assistant message the personal
// agent or a routine posted (metadata.personal) whose parts are all text
// and say nothing but the sentinel.
func n4IsNoOutputNotice(m *api.Message) bool {
	if m == nil || m.Role() != "assistant" || len(m.Message.Parts) == 0 {
		return false
	}
	var personal json.RawMessage
	if !msgMeta(m, "personal", &personal) || !n4Truthy(personal) {
		return false
	}
	texts := make([]string, 0, len(m.Message.Parts))
	for _, p := range m.Message.Parts {
		if p.Type != "text" {
			return false
		}
		texts = append(texts, p.Text)
	}
	return n4IsNoOutputSentinel(strings.TrimSpace(strings.Join(texts, "\n")))
}

// n4Truthy is JS truthiness for a JSON value.
func n4Truthy(raw json.RawMessage) bool {
	switch s := strings.TrimSpace(string(raw)); s {
	case "", "null", "false", "0", `""`:
		return false
	}
	return true
}
