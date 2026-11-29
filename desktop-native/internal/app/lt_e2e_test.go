//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ltE2EReply is a long English agent reply: prose, a list, a command, a
// path, an error and a code block, the last four never translated.
const ltE2EReply = "I traced the flicker to the reset broadcast. When a thread finishes streaming, the server sends `thread_generating:false` both for a finished turn and for a state reset, so the sidebar re-sorts the list and the row jumps for a frame.\n\n" +
	"## What I changed\n\n" +
	"- The reset broadcast now carries `reason: 'reset'`, and the sidebar only re-sorts on a real turn transition.\n" +
	"- The ledger stays merge-only: a snapshot can remove a message only when it is tombstoned or fetched after the last live write.\n" +
	"- I added a regression test that replays the broadcast order from the bug report.\n\n" +
	"The fix lives in `src/lib/threadStateLedger.ts`, and the guard is a small check before the side effect:\n\n" +
	"```ts\nif (!generating && reason !== 'reset') {\n  onTurnDone(threadId);\n}\n```\n\n" +
	"Before the change the test failed with this error, which matches what users saw:\n\n" +
	"```\nError: expected 3 messages, got 1 (thread t_42 vanished after reset)\n```\n\n" +
	"To check it yourself, run the ledger tests:\n\n" +
	"```sh\npnpm exec vitest run src/lib/threadStateLedger.test.ts\n```\n\n" +
	"All 48 tests pass now. If you still see the row jump, it is most likely the favicon fetch resizing the row, which is a separate issue and worth its own fix.\n"

// TestLiveTranslateE2E streams ltE2EReply into herdr chat against a real
// alma-server ($ALMA_E2E_URL, with a tool model set) and shoots the three
// modes, light and dark, into $ALMA_E2E_SHOTS; the log goes beside them as
// desktop-<scheme>.log.
func TestLiveTranslateE2E(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" || os.Getenv("ALMA_LT_E2E") == "" {
		t.Skip("needs ALMA_E2E_URL and ALMA_LT_E2E")
	}
	for _, dark := range []bool{false, true} {
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(scheme, func(t *testing.T) { ltE2E(t, dark, scheme) })
	}
}

func ltE2E(t *testing.T, dark bool, scheme string) {
	var logs bytes.Buffer
	log.SetOutput(io.MultiWriter(&logs, os.Stderr))
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "desktop-"+scheme+".log"), logs.Bytes(), 0o644)
		}
	})
	item := func(text string) map[string]any {
		return map[string]any{"id": "lt-a1", "kind": "assistant", "text": text, "time": "2026-11-29T10:00:09Z"}
	}
	user := map[string]any{"id": "lt-u1", "kind": "user", "text": "Why does the sidebar flicker when a thread finishes streaming? Find the cause and fix it.", "time": "2026-11-29T10:00:00Z"}
	push := make(chan []byte, 256)
	hdcE2EChatPush = push
	hdcE2EFixture = func(fx *hdcFixture) {
		b, _ := json.Marshal(map[string]any{"page": map[string]any{"start": 0, "end": 1, "items": []any{user}}})
		fx.Chats["p1"] = b
	}
	t.Cleanup(func() { hdcE2EChatPush, hdcE2EFixture = nil, nil })

	e := hdcE2ESetup(t, dark)
	tt := e.tt
	e.until(t, "connected", func() bool { return e.a.client != nil && e.a.settingsTree != nil })
	e.a.ltSetMode(ltBilingual)
	e.until(t, "the question", func() bool { return tt.HasText("Why does the sidebar flicker") })

	// Stream: about 60 characters every 120ms, as an agent writes.
	send := func(text string) {
		m, _ := json.Marshal(map[string]any{"type": "items", "end": 2, "items": []any{item(text)}})
		push <- m
	}
	streamed := 0
	midShot := false
	for streamed < len(ltE2EReply) {
		streamed = min(len(ltE2EReply), streamed+60)
		send(ltE2EReply[:streamed])
		e.idle(120 * time.Millisecond)
		// Mid-stream: the code has arrived and the first blocks are translated.
		if !midShot && strings.Contains(ltE2EReply[:streamed], "onTurnDone(threadId);\n}\n```") && len(e.a.lt().got) >= 2 {
			tt.Move(640, 5)
			shot(t, tt, "lt-streaming-"+scheme)
			midShot = true
		}
	}
	// The turn ends: the reply's last paragraph, held while the agent
	// worked, is asked for now.
	hdcTestSelect(e.a).Pane.AgentStatus = "done"
	e.until(t, "every block translated", func() bool {
		st := e.a.lt()
		return len(st.got) >= 8 && len(st.pending) == 0 && len(st.queue) == 0
	})
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	if !midShot {
		t.Log("no mid-stream shot: the translations came after the stream")
	}
	shot(t, tt, "lt-bilingual-"+scheme)
	// Only whole blocks were asked for, never the half sentence at the tail.
	for src := range e.a.lt().got {
		if !strings.Contains(ltE2EReply, src+"\n") {
			t.Errorf("asked for a block that is not a whole one: %q", src)
		}
	}
	for _, code := range []string{"onTurnDone(threadId);", "pnpm exec vitest run src/lib/threadStateLedger.test.ts", "Error: expected 3 messages, got 1 (thread t_42 vanished after reset)"} {
		if !tt.HasText(code) {
			t.Fatalf("code changed or gone: %q; texts: %s", code, strings.Join(tt.Texts(), " | "))
		}
	}

	e.a.ltSetMode(ltTranslation)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "lt-translation-"+scheme)
	if tt.HasText("I traced the flicker to the reset broadcast.") {
		t.Fatal("translation mode still shows the English paragraph")
	}

	e.a.ltSetMode(ltOriginal)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "lt-original-"+scheme)
	// Off: the reply grows by a paragraph, and nothing is asked.
	before := strings.Count(logs.String(), "livetr: ")
	more := ltE2EReply + "\nOne more paragraph, written while live translation is off, which must not be sent anywhere.\n"
	send(more)
	e.idle(2500 * time.Millisecond)
	if !tt.HasText("One more paragraph, written while live translation is off, which must not be sent anywhere.") {
		t.Fatal("the new paragraph never showed")
	}
	if n := strings.Count(logs.String(), "livetr: ") - before; n != 0 {
		t.Fatalf("off: %d livetr lines, want none:\n%s", n, logs.String())
	}
	log.Printf("livetr-e2e: mode original for 2.5s while a paragraph streamed: no livetr request")

	// Back on: the session's cache answers what was translated; only the
	// new paragraph is asked for.
	e.a.ltSetMode(ltBilingual)
	e.until(t, "the new paragraph translated", func() bool { st := e.a.lt(); return len(st.pending) == 0 && len(st.queue) == 0 && len(st.got) >= 9 })
	e.idle(1500 * time.Millisecond)
	shot(t, tt, "lt-bilingual-more-"+scheme)
}
