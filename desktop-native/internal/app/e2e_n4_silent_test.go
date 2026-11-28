//go:build e2e

package app

// A reply that is only the no-output sentinel ("（无输出）") draws no bubble
// in the main thread: neither one already in the history, nor one streamed
// live, at any frame of its stream (2026-11-28).

import (
	"strings"
	"testing"
	"time"
)

const n4SilentSeed = `{"threads": [{"id": "n4s-t", "title": "Silent replies", "model": "fake:fake-1", "metadata": {"activePath": ["n4s-1", "n4s-2", "n4s-3", "n4s-4"]}, "createdAt": "2026-11-28T10:00:00.000Z", "updatedAt": "2026-11-28T10:00:20.000Z", "messages": [
 {"id": "n4s-1", "role": "user", "parts": [{"type": "text", "text": "Check the inbox every hour."}], "_parentId": null, "_depth": 0, "_metadata": {}, "_createdAt": "2026-11-28T10:00:00.000Z"},
 {"id": "n4s-2", "role": "assistant", "parts": [{"type": "step-start"}, {"type": "text", "text": "Checked: two new mails, both newsletters.", "state": "done"}], "_parentId": "n4s-1", "_depth": 1, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-11-28T10:00:02.000Z"},
 {"id": "n4s-3", "role": "user", "parts": [{"type": "text", "text": "<system-reminder>background task finished</system-reminder>"}], "_parentId": "n4s-2", "_depth": 2, "_metadata": {}, "_createdAt": "2026-11-28T10:00:04.000Z"},
 {"id": "n4s-4", "role": "assistant", "parts": [{"type": "step-start"}, {"type": "reasoning", "text": "", "state": "done"}, {"type": "text", "text": "（无输出）", "state": "done"}], "_parentId": "n4s-3", "_depth": 3, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-11-28T10:00:06.000Z"}]}]}`

func TestE2EN4SilentReply(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, n4SilentSeed)
	defer a.Close()
	a.msgUI = msgUIState{}
	sentinelOnScreen := func() string {
		for _, s := range tt.Texts() {
			if strings.Contains(s, "（无") || strings.Contains(s, "无输出") {
				return s
			}
		}
		return ""
	}

	a.openThread("n4s-t")
	p.until(t, "thread", 10*time.Second, tt, func() bool {
		ts := a.states["n4s-t"]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 4 && tt.HasText("Checked: two new mails, both newsletters.")
	})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if s := sentinelOnScreen(); s != "" {
		shot(t, tt, "n4-silent-history-FAIL")
		t.Fatalf("the sentinel in the history drew: %q", s)
	}
	shot(t, tt, "n4-silent-history")

	// Live: the model streams （无输出） a character at a time.
	a.send("Anything new?")
	// The new reply: an assistant message other than the seeded one.
	live := func() (text string, ok bool) {
		ts := a.states["n4s-t"]
		if ts == nil || ts.data == nil {
			return "", false
		}
		for i := range ts.data.Messages {
			if m := &ts.data.Messages[i]; m.Role() == "assistant" && m.ID != "n4s-2" && m.ID != "n4s-4" {
				return messageText(m), true
			}
		}
		return "", false
	}
	frames, streamed, flashed := 0, map[string]bool{}, ""
	p.until(t, "the reply streams and ends", 30*time.Second, tt, func() bool {
		frames++
		text, ok := live()
		if ok && a.generating["n4s-t"] {
			streamed[text] = true
		}
		if s := sentinelOnScreen(); s != "" && flashed == "" {
			flashed = s
			shot(t, tt, "n4-silent-live-FLASH")
		}
		return ok && text == "（无输出）" && !a.generating["n4s-t"]
	})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if flashed != "" {
		t.Fatalf("the sentinel flashed while streaming: %q", flashed)
	}
	if s := sentinelOnScreen(); s != "" {
		t.Fatalf("the finished sentinel drew: %q", s)
	}
	if !tt.HasText("Anything new?") {
		t.Fatalf("the user's message is gone: %q", tt.Texts())
	}
	if len(streamed) < 2 {
		t.Fatalf("the stream was not seen in parts: %v", streamed)
	}
	t.Logf("checked %d frames of the live stream (texts seen while streaming: %v): no sentinel drawn", frames, streamed)
	shot(t, tt, "n4-silent-live")
}
