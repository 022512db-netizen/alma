package app

import (
	"encoding/json"
	"strings"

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

// n1SteerDeliveryState returns the UI delivery state for a steering user row:
// "queued" (received by Alma, waiting to enter the model), "delivered" (folded
// into the model or answered by a later turn), "dropped" (the turn was stopped
// before this steer reached the model and no later reply has followed it yet),
// or "" (not a steering row, or a legacy completed steer without state).
func n1SteerDeliveryState(msgs []api.Message, i int, generating bool) string {
	if i < 0 || i >= len(msgs) || !n1IsSteeringRow(&msgs[i]) {
		return ""
	}
	if strings.HasPrefix(msgs[i].ID, "optimistic-") || msgMetaBool(&msgs[i], "personalBusy") {
		return ""
	}
	var personalDispatch string
	if msgMeta(&msgs[i], "personalDispatch", &personalDispatch) && personalDispatch != "" {
		return ""
	}
	hasAssistantAfter := false
	for j := i + 1; j < len(msgs); j++ {
		if msgs[j].Role() == "assistant" {
			hasAssistantAfter = true
			break
		}
	}
	var state string
	msgMeta(&msgs[i], "steeringState", &state)
	switch state {
	case "delivered":
		return "delivered"
	case "dropped":
		if hasAssistantAfter || generating {
			return "delivered"
		}
		return "dropped"
	case "queued":
		if hasAssistantAfter {
			return "delivered"
		}
		if generating {
			return "queued"
		}
		return "dropped"
	default:
		if generating && !hasAssistantAfter {
			return "queued"
		}
		return ""
	}
}
