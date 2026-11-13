package app

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// n4: origin 0df66f52 + 11764307 (src/lib/noOutputReply.ts). A background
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
	return n4NoOutputBare.MatchString(t) || n4NoOutputTail.MatchString(t) || n4NoOutputStray.MatchString(t)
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
