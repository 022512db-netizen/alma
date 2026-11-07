package app

import (
	"encoding/json"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// n1IsSteeringRow is liveTail.ts isSteeringRow (93e4024b): a user message
// inserted into a running turn. The reply above it keeps streaming until
// the server folds it in.
func n1IsSteeringRow(m *api.Message) bool {
	return m.Message.Role == "user" && msgMetaBool(m, "steering")
}

// n1LiveTailIndex is findLiveTailIndex: the row that is the live reply,
// passing over compaction indicators and, while generating, pending
// steers. Scans from the end, so it stops after a row or two.
func n1LiveTailIndex(msgs []api.Message, generating bool) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := &msgs[i]
		if msgMetaBool(m, "isCompactionIndicator") {
			continue
		}
		if generating && n1IsSteeringRow(m) {
			continue
		}
		return i
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if !msgMetaBool(&msgs[i], "isCompactionIndicator") {
			return i
		}
	}
	return len(msgs) - 1
}

// n1SteerSend marks a steer's optimistic bubble (steering: true, as
// Chat.tsx does) and re-engages the bottom pin so the inserted message
// shows even when the pin let go while the reply streamed.
func n1SteerSend(ts *threadState, typ string, opt *api.Message) {
	if typ != "steer_generation" {
		return
	}
	if opt.Metadata.Extra == nil {
		opt.Metadata.Extra = map[string]json.RawMessage{}
	}
	opt.Metadata.Extra["steering"] = json.RawMessage("true")
	ts.list.FollowEnd = true
	ts.list.ScrollToEnd()
}
