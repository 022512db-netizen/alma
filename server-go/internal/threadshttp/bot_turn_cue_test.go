package threadshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A bot's room turn never ends on an assistant message: a thinking-mode
// model takes that as a reply to continue, and DeepSeek refuses it with
// "The reasoning_text in the thinking mode must be passed back"
// (Discord: wembyfmvp).
func TestBotTurnEndsOnItsOwnUserMessage(t *testing.T) {
	db, _, _ := setupB26(t)
	settled(t, db)
	ctx := context.Background()

	// The bot spoke last ("a" is the default bot's): the room context is the
	// turn's own trailing user message, and the thread's first message is
	// left as it was.
	got, err := TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", Ephemeral: "<bot_room>", PerspectiveBotID: "alma", OwnerName: "Owner", TagUserSpeaker: true})
	if err != nil {
		t.Fatal(err)
	}
	s := string(jsonx.Marshal(got.Messages))
	if !strings.HasSuffix(s, `{"id":"bot-turn-cue","role":"user","parts":[{"type":"text","text":"<bot_room>"}]}]`) {
		t.Fatalf("own last reply: no trailing cue:\n%s", s)
	}
	if strings.Count(s, "<bot_room>") != 1 {
		t.Fatalf("room context also on another message:\n%s", s)
	}

	// Another bot spoke last: its post stays a message of its own, exactly
	// as posted, and the room context follows it. Prepended to it, the long
	// room block buried the newest post (yetone, room "all": a relay's next
	// bot took "[Alma (@alma)]: 别" for unposted and said 别 again).
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", Ephemeral: "<bot_room>", PerspectiveBotID: "b-critic", OwnerName: "Owner", TagUserSpeaker: true})
	if err != nil {
		t.Fatal(err)
	}
	s = string(jsonx.Marshal(got.Messages))
	if !strings.HasSuffix(s, `{"id":"bot-turn-cue","role":"user","parts":[{"type":"text","text":"<bot_room>"}]}]`) || strings.Count(s, "<bot_room>") != 1 {
		t.Fatalf("peer's last reply: room context not trailing:\n%s", s)
	}
	peer, _ := got.Messages[len(got.Messages)-2].(*jsonx.Object)
	if peer == nil || peer.Val("id") != "a" || peer.Val("role") != "user" || !strings.Contains(string(jsonx.Marshal(peer)), `"text":"[Alma (@alma)]: hi"`) {
		t.Fatalf("peer's last reply:\n%s", s)
	}

	// Not a bot turn: unchanged, the context goes on the last user message.
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", Ephemeral: "CTX"})
	if err != nil {
		t.Fatal(err)
	}
	if s = string(jsonx.Marshal(got.Messages)); strings.Contains(s, "bot-turn-cue") || !strings.Contains(s, `"text":"CTX\n\n`) {
		t.Fatalf("plain turn:\n%s", s)
	}
}
