package app

// ry_retrychain.go: one reply, however many attempts it took.
//
// A retry resumes a turn that broke off mid-stream (an upstream that went
// quiet for a minute between two tool steps: STREAM_INACTIVITY_TIMEOUT), but
// it stores what it streams as a NEW assistant row, the child of the
// attempt it resumed. Each row drew as a message of its own: its own
// "N tools used", its own empty toolbar row under it, and none of them with
// a word of text — one turn of a slow model read as four broken replies.
//
// The rows stay as they are (the ledger, the version pager and the server
// all keep them); only the drawing joins them. The first row of the chain
// draws every row's parts as one reply, under one toolbar, and the rows it
// took in draw nothing. Each row keeps its index in the list, so jumps,
// find and the timeline still land where they did.
//
// A row is a resumed attempt's when it is an assistant row right under an
// assistant row that never ended: the interrupted attempt has no
// turnEndReason (a finished turn always writes one). A background agent's
// later reply, a personal-agent post, a compaction and a subagent's rows
// keep drawing as their own.

import (
	"encoding/json"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ryWallKey carries the joined reply's wall clock to msgDerive's Worked
// for: the last attempt's usage alone times only that attempt.
const ryWallKey = "_ryWallMs"

// ryJoins: b is the attempt that resumed a, and draws inside a's reply.
func ryJoins(a, b *api.Message) bool {
	if a.Role() != "assistant" || b.Role() != "assistant" {
		return false
	}
	if a.ParentToolCallID != nil && *a.ParentToolCallID != "" || b.ParentToolCallID != nil && *b.ParentToolCallID != "" {
		return false
	}
	if a.Metadata.Depth != nil && b.Metadata.Depth != nil && *b.Metadata.Depth != *a.Metadata.Depth+1 {
		return false
	}
	var end string
	if msgMeta(a, "turnEndReason", &end) && end != "" {
		return false // a ended: b is a turn of its own
	}
	for _, m := range [2]*api.Message{a, b} {
		var raw json.RawMessage
		if msgMetaBool(m, "isCompactionIndicator") || msgMetaBool(m, "isCompactionSummary") || msgMeta(m, "personal", &raw) || y1IsHiddenDuplicateReply(m) {
			return false
		}
	}
	var cut int
	if msgMeta(b, "compactedPartsBefore", &cut) {
		return false // its compaction pill is placed by its own part indices
	}
	return true
}

// ryJoined: msgs[i] draws inside the reply above it.
func ryJoined(msgs []api.Message, i int) bool {
	return i > 0 && i < len(msgs) && ryJoins(&msgs[i-1], &msgs[i])
}

// ryChainEnd is the last row of the reply msgs[i] opens (i when none
// follows, or when msgs[i] is itself a joined row).
func ryChainEnd(msgs []api.Message, i int) int {
	if i < 0 || i >= len(msgs) || ryJoined(msgs, i) {
		return i
	}
	j := i
	for j+1 < len(msgs) && ryJoins(&msgs[j], &msgs[j+1]) {
		j++
	}
	return j
}

// ryMerged is msgs[i..j] as one reply: the first row's id, slot and
// version (regenerate, the pager and the menu act on the turn), every
// row's parts in order, and the metadata of the attempt that finished it.
// The rows are copied, never written: they are the ledger's.
func ryMerged(msgs []api.Message, i, j int) *api.Message {
	h := msgs[i]
	n := 0
	for k := i; k <= j; k++ {
		n += len(msgs[k].Message.Parts)
	}
	parts := make([]api.Part, 0, n)
	extra := make(map[string]json.RawMessage, len(h.Metadata.Extra)+1)
	for k := i; k <= j; k++ {
		parts = append(parts, msgs[k].Message.Parts...)
		for key, v := range msgs[k].Metadata.Extra {
			extra[key] = v
		}
	}
	h.Message.Parts = parts
	h.Metadata.Extra = extra
	h.UpdatedAt = msgs[j].UpdatedAt
	if from, ok := ryTime(h.CreatedAt, h.Timestamp); ok {
		if to, ok := ryTime(msgs[j].UpdatedAt, ""); ok && to.After(from) {
			extra[ryWallKey], _ = json.Marshal(float64(to.Sub(from).Milliseconds()))
		}
	}
	return &h
}

func ryTime(s, alt string) (time.Time, bool) {
	if s == "" {
		s = alt
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}
