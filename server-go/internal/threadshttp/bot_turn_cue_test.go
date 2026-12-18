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

	// Another bot spoke last: its reply is the turn's user message, and the
	// room context rides on it.
	got, err = TurnMessages(ctx, db, "t", TurnHistoryInput{HostZone: "UTC", Ephemeral: "<bot_room>", PerspectiveBotID: "b-critic", OwnerName: "Owner", TagUserSpeaker: true})
	if err != nil {
		t.Fatal(err)
	}
	s = string(jsonx.Marshal(got.Messages))
	last, _ := got.Messages[len(got.Messages)-1].(*jsonx.Object)
	if last == nil || last.Val("id") != "a" || last.Val("role") != "user" || !strings.Contains(string(jsonx.Marshal(last)), "<bot_room>") || !strings.Contains(string(jsonx.Marshal(last)), "[Alma (@alma)]: hi") || strings.Contains(s, "bot-turn-cue") {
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
