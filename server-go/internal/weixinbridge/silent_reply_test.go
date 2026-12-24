package weixinbridge

import (
	"slices"
	"testing"
)

// NO_REPLY is Alma choosing not to speak, not a message. Node still gets a
// delivery without text: it is what stops WeChat's typing.
func TestSilentReplyIsNotSent(t *testing.T) {
	r := newG44Rig(t, `{}`)
	for _, text := range []string{"NO_REPLY", "NO_REPLY is the word it uses."} {
		r.b.complete(&gen{threadID: "t1", conversationID: "wx-user", accumulatedText: text}, "t1", "")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.said, []string{"", "NO_REPLY is the word it uses."}) {
		t.Fatalf("said %q", r.said)
	}
}
