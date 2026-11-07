package app

import (
	"bytes"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// n1SubagentWords is buildAcpChildMap's subagentWords (c1c2621d): the
// subagent's own text and thinking, nested in its Task card like its tool
// calls when tagged with the Task's parentToolCallId. The byte check keeps
// untagged prose from being decoded on every Task card frame.
func n1SubagentWords(pt *api.Part) bool {
	return (pt.Type == "text" || pt.Type == "reasoning") && bytes.Contains(pt.Raw, []byte(`"parentToolCallId"`))
}

// n1PromoteIndex is promoteTrailingReasoningToAnswer (b00389e4): the index
// of a finished turn's trailing reasoning that stands as its answer, or -1.
// A turn the user stopped (metadata.stopped) keeps its thinking folded, and
// subagent transcripts (sub:/acp: ids) are never promoted.
func n1PromoteIndex(m *api.Message, streaming bool) int {
	if streaming || strings.HasPrefix(m.ID, "sub:") || strings.HasPrefix(m.ID, "acp:") || msgMetaBool(m, "stopped") {
		return -1
	}
	parts := m.Message.Parts
	last := -1
	for i := len(parts) - 1; i >= 0; i-- {
		p := &parts[i]
		if p.Type == "step-start" || (p.Type == "text" && strings.TrimSpace(p.Text) == "") {
			continue
		}
		last = i
		break
	}
	if last < 0 || parts[last].Type != "reasoning" || strings.TrimSpace(parts[last].Text) == "" {
		return -1
	}
	for i := last - 1; i >= 0; i-- {
		p := &parts[i]
		if p.IsTool() {
			break
		}
		if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
			return -1
		}
	}
	return last
}

// n1MsgSigExtra widens msgSignature so a late metadata.stopped mark
// re-derives the groups.
func n1MsgSigExtra(m *api.Message) string {
	if msgMetaBool(m, "stopped") {
		return "|stopped"
	}
	return ""
}

// n1ImageResultTool is isImageResultToolPart (8d041733): a finished tool
// call whose result is an image ends its activity segment, so the picture
// stays where it was taken.
func (a *App) n1ImageResultTool(pt *api.Part) bool {
	return pt.IsTool() && a.mzToolImagesOf(pt) != nil
}
