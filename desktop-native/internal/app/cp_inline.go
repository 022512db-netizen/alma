package app

import "github.com/yetone/alma/desktop-native/internal/api"

// A compaction in the middle of a turn is stored when the turn ends: its
// indicator row comes after the whole reply, so the "Context Compacted"
// pill sat under the reply, right above the composer, turn after turn
// (Discord: tangcuyu). The indicator names its reply (liveTurnMessageId)
// and the reply says where the kept tail starts (compactedPartsBefore):
// the pill now draws inside the reply at that step, and the indicator's
// own row draws nothing. A compaction that kept the whole reply stores no
// compactedPartsBefore (the server writes it only when > 0): its pill opens
// the reply, not a row under it (Discord: tangcuyu, 0.4.1412).

// cpScan is how far around a reply its indicator is looked for.
const cpScan = 8

// cpCut is the part a mid-turn compaction kept the reply from; 0: the
// whole reply (or no compaction).
func cpCut(m *api.Message) int {
	var k int
	if !msgMeta(m, "compactedPartsBefore", &k) || k <= 0 {
		return 0
	}
	return min(k, len(m.Message.Parts))
}

func cpTurnEnd(m *api.Message) bool { return m.Role() == "user" && !n1IsSteeringRow(m) }

// cpInlineFor is the indicator of a compaction inside the reply msgs[i].
func cpInlineFor(msgs []api.Message, i int) *api.Message {
	m := &msgs[i]
	if m.Role() != "assistant" {
		return nil
	}
	for j := i + 1; j < len(msgs) && j <= i+cpScan; j++ {
		n := &msgs[j]
		if cpTurnEnd(n) {
			break
		}
		if msgMetaBool(n, "isCompactionIndicator") {
			var id string
			if msgMeta(n, "liveTurnMessageId", &id) && id == m.ID {
				return n
			}
		}
	}
	return nil
}

// cpInlined: the indicator msgs[i] draws inside its reply.
func cpInlined(msgs []api.Message, i int) bool {
	var id string
	if !msgMeta(&msgs[i], "liveTurnMessageId", &id) || id == "" {
		return false
	}
	for j := i - 1; j >= 0 && j >= i-cpScan; j-- {
		if msgs[j].ID == id {
			return msgs[j].Role() == "assistant"
		}
		if cpTurnEnd(&msgs[j]) {
			break
		}
	}
	return false
}
