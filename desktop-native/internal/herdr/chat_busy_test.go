package herdr

import (
	"testing"
	"time"
)

func TestChatBusy(t *testing.T) {
	now := time.Date(2026, 12, 7, 14, 20, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	user := ChatItem{ID: "u", Kind: KindUser, Text: "测试12345，忽略这条消息", Time: ago(5 * time.Second)}
	call := func(done bool) ChatItem {
		return ChatItem{ID: "c", Kind: KindTool, Tool: &ToolCall{ID: "c", Name: "Bash", Done: done}, Time: ago(3 * time.Second)}
	}
	for _, tc := range []struct {
		name  string
		items []ChatItem
		want  bool
	}{
		// agy "Generating…" with the message above its input box (X: @Orz_C).
		{"the person's message last", []ChatItem{user}, true},
		{"thinking", []ChatItem{user, {Kind: KindThinking, Time: ago(time.Second)}}, true},
		{"a call that has its result", []ChatItem{user, call(true)}, true},
		// "Run this command? 1. Yes…": the call is written before it waits.
		{"a call waiting", []ChatItem{user, call(false)}, false},
		{"an answer: the turn may be over", []ChatItem{user, {Kind: KindAssistant, Text: "done", Time: ago(time.Second)}}, false},
		{"interrupted", []ChatItem{user, {Kind: KindNotice, Text: "Interrupted", Time: ago(time.Second)}}, false},
		{"an echo the chat put in itself is passed", []ChatItem{user, call(false), {Kind: KindUser, OnTerminal: true, Time: ago(time.Second)}}, false},
		{"untouched for long", []ChatItem{{Kind: KindUser, Time: ago(11 * time.Minute)}}, false},
		{"no time", []ChatItem{{Kind: KindUser}}, false},
		{"empty", nil, false},
	} {
		if got := ChatBusy(tc.items, now); got != tc.want {
			t.Errorf("%s: ChatBusy = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// ChatBusyFor is when ChatBusy's answer turns by the clock alone: the
// newest item it reads growing too old to say.
func TestChatBusyFor(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	items := []ChatItem{{Kind: KindUser, Time: now.Add(-4 * time.Minute)}}
	wait := ChatBusyFor(items, now)
	if wait <= 6*time.Minute || wait > 6*time.Minute+10*time.Millisecond {
		t.Fatalf("wait %v, want just past 6m", wait)
	}
	if !ChatBusy(items, now.Add(wait-10*time.Millisecond)) || ChatBusy(items, now.Add(wait)) {
		t.Fatal("ChatBusy does not turn when ChatBusyFor says")
	}
	if ChatBusyFor(items, now.Add(11*time.Minute)) != 0 || ChatBusyFor(nil, now) != 0 {
		t.Fatal("a chat already too old, or none, still waits")
	}
}
