//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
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

// ltMixedReply mixes English and Chinese blocks, with a code block.
const ltMixedReply = "I traced the flicker to the reset broadcast: the sidebar re-sorts the whole list on every `thread_generating:false`, even a reset.\n\n" +
	"我先确认了一下：这个问题只在线程结束流式输出时出现，重新进入会话不会复现。\n\n" +
	"- The reset broadcast now carries `reason: 'reset'`, and nothing re-sorts on it.\n" +
	"- 侧边栏只在真正的回合切换时才重新排序，`src/lib/threadStateLedger.ts` 里加了测试。\n\n" +
	"```ts\nif (!generating && reason !== 'reset') {\n  onTurnDone(threadId);\n}\n```\n\n" +
	"All 48 tests pass now, and the row no longer jumps when a thread finishes.\n"

// TestLiveTranslateLangE2E: a reply of English and Chinese blocks, against
// a real alma-server. Auto → 简体中文 translates only the English blocks;
// English → 日本語 writes Japanese and leaves the Chinese; the same
// language both sides sends nothing and Settings says so; Settings names
// the model in use. Shots and desktop-lang-<scheme>.log in $ALMA_E2E_SHOTS.
func TestLiveTranslateLangE2E(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" || os.Getenv("ALMA_LT_E2E") == "" {
		t.Skip("needs ALMA_E2E_URL and ALMA_LT_E2E")
	}
	for _, dark := range []bool{false, true} {
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(scheme, func(t *testing.T) { ltLangE2E(t, dark, scheme) })
	}
}

func ltLangE2E(t *testing.T, dark bool, scheme string) {
	var logs bytes.Buffer
	log.SetOutput(io.MultiWriter(&logs, os.Stderr))
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "desktop-lang-"+scheme+".log"), logs.Bytes(), 0o644)
		}
	})
	user := map[string]any{"id": "lm-u1", "kind": "user", "text": "Why does the sidebar flicker? 顺便用中文说一下你确认了什么。", "time": "2026-11-29T12:00:00Z"}
	reply := map[string]any{"id": "lm-a1", "kind": "assistant", "text": ltMixedReply, "time": "2026-11-29T12:00:09Z"}
	hdcE2EFixture = func(fx *hdcFixture) {
		b, _ := json.Marshal(map[string]any{"page": map[string]any{"start": 0, "end": 2, "items": []any{user, reply}}})
		fx.Chats["p1"] = b
	}
	t.Cleanup(func() { hdcE2EFixture = nil })

	e := hdcE2ESetup(t, dark)
	tt := e.tt
	a := e.a
	e.until(t, "connected", func() bool { return a.client != nil && a.settingsTree != nil })
	hdcTestSelect(a).Pane.AgentStatus = "done"
	// The languages as Settings writes them: to the server, which sends
	// them back to every window.
	setLangs := func(src, dst string) {
		t.Helper()
		c := a.client
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := c.UpdateSettings(ctx, map[string]any{"liveTranslation": map[string]any{"source": src, "target": dst}}); err != nil {
				log.Printf("livetr-e2e: saving the languages: %v", err)
			}
		}()
		e.until(t, "languages "+src+" > "+dst, func() bool {
			s, d := a.ltLangs()
			return s == src && d == dst
		})
	}
	setLangs(ltAuto, "zh-Hans")
	a.ltSetMode(ltBilingual)
	e.until(t, "the reply", func() bool {
		return tt.HasText("All 48 tests pass now, and the row no longer jumps when a thread finishes.")
	})
	english := []string{"I traced the flicker", "- The reset broadcast now carries", "All 48 tests pass now"}
	chinese := []string{"我先确认了一下", "- 侧边栏只在真正的回合切换时才重新排序"}
	settled := func(n int) func() bool {
		return func() bool {
			st := a.lt()
			return len(st.pending) == 0 && len(st.queue) == 0 && len(st.got)+len(st.skip) >= n
		}
	}
	has := func(m map[string]string, prefix string) (string, bool) {
		for k, v := range m {
			if strings.HasPrefix(k, prefix) {
				return v, true
			}
		}
		return "", false
	}
	skipped := func(prefix string) bool {
		for k := range a.lt().skip {
			if strings.HasPrefix(k, prefix) {
				return true
			}
		}
		return false
	}
	check := func(stage string, kana bool) {
		t.Helper()
		st := a.lt()
		for _, p := range english {
			v, ok := has(st.got, p)
			if !ok {
				t.Errorf("%s: no translation of %q (got %d, skip %d)", stage, p, len(st.got), len(st.skip))
				continue
			}
			if kana && !strings.ContainsAny(v, "あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわをんがぎぐげござじずぜぞだでどばびぶべぼアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワヲンー") {
				t.Errorf("%s: %q is not Japanese: %q", stage, p, v)
			}
		}
		for _, p := range chinese {
			if _, ok := has(st.got, p); ok {
				t.Errorf("%s: the Chinese block %q got a translation", stage, p)
			}
			if !skipped(p) {
				t.Errorf("%s: the Chinese block %q is not marked skip", stage, p)
			}
		}
		if !tt.HasText("onTurnDone(threadId);") {
			t.Errorf("%s: the code changed or went", stage)
		}
	}

	// 1. Auto → 简体中文: English blocks translated, Chinese ones skipped.
	e.until(t, "auto → zh-Hans settled", settled(5))
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	check("auto → zh-Hans", false)
	shot(t, tt, "lt-mixed-bilingual-"+scheme)

	// 2. English → 日本語: the store starts over; English becomes Japanese.
	setLangs("en", "ja")
	e.idle(100 * time.Millisecond)
	e.until(t, "en → ja settled", settled(5))
	e.idle(600 * time.Millisecond)
	check("en → ja", true)
	shot(t, tt, "lt-en-ja-bilingual-"+scheme)
	a.ltSetMode(ltTranslation)
	e.idle(600 * time.Millisecond)
	shot(t, tt, "lt-en-ja-translation-"+scheme)
	if !tt.HasText("我先确认了一下：这个问题只在线程结束流式输出时出现，重新进入会话不会复现。") {
		t.Error("en → ja translation mode: the Chinese paragraph is not shown as written")
	}
	a.ltSetMode(ltBilingual)

	// 3. 简体中文 → 简体中文: nothing is sent, and Settings says why.
	setLangs("zh-Hans", "zh-Hans")
	e.idle(100 * time.Millisecond)
	before := strings.Count(logs.String(), "block(s)")
	e.idle(2500 * time.Millisecond)
	if n := strings.Count(logs.String(), "block(s)") - before; n != 0 {
		t.Fatalf("source = target: %d request line(s), want none:\n%s", n, logs.String())
	}
	if len(a.lt().got) != 0 {
		t.Errorf("source = target: %d translation(s) shown", len(a.lt().got))
	}
	log.Printf("livetr-e2e: source = target (zh-Hans) for 2.5s: no livetr request")
	tt.Move(640, 5)
	shot(t, tt, "lt-same-"+scheme)

	// The dark run reads Settings in Chinese: the same words as the phones'.
	if dark {
		prev := i18n.Tag()
		if prev == "" {
			prev = i18n.Language()
		}
		i18n.SetLanguage("zh")
		t.Cleanup(func() { i18n.SetLanguage(prev) })
	}
	sw := ui.NewTester(a.SettingsView, 980, 740)
	sw.SetScale(2)
	sw.SetDark(dark)
	frames := func(d time.Duration) {
		for el := time.Duration(0); el < d; el += 16 * time.Millisecond {
			e.drain()
			sw.Advance(16 * time.Millisecond)
		}
		e.drain()
	}
	a.showSettings("chat", "settings-chat-live-lang")
	frames(1500 * time.Millisecond)
	if !sw.HasText(i18n.T("liveTranslate.same", "")) {
		t.Errorf("Settings does not say source = target; texts: %s", strings.Join(sw.Texts(), " | "))
	}
	shot(t, sw, "lt-settings-same-"+scheme)

	// 4. Settings names the model translations go to.
	setLangs(ltAuto, "zh-Hans")
	sAdvOpen = map[string]bool{}
	a.showSettings("chat", "settings-chat-live-model")
	for i := 0; i < 200 && !a.ltModelInfo().known; i++ {
		frames(50 * time.Millisecond)
	}
	frames(1500 * time.Millisecond)
	m := a.ltModelInfo()
	line := ltModelLine(m)
	if !m.known || m.info.Model == "" || !sw.HasText(line) {
		t.Errorf("Settings does not name the model: known=%v info=%+v line=%q", m.known, m.info, line)
	}
	log.Printf("livetr-e2e: Settings says %q (model %s, from %s)", line, m.info.Model, m.info.From)
	shot(t, sw, "lt-settings-model-"+scheme)

	// The languages are stored on the server, where the phones read them.
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	if err := a.client.UpdateSettings(ctx, map[string]any{"liveTranslation": map[string]any{"source": "en", "target": "ja"}}); err != nil {
		t.Fatal(err)
	}
	got, err := a.client.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var lt struct{ Source, Target string }
	_ = json.Unmarshal(got["liveTranslation"], &lt)
	if lt.Source != "en" || lt.Target != "ja" {
		t.Errorf("stored liveTranslation = %+v, want en → ja", lt)
	}
	log.Printf("livetr-e2e: the server stores liveTranslation source=%s target=%s", lt.Source, lt.Target)
	_ = a.client.UpdateSettings(ctx, map[string]any{"liveTranslation": map[string]any{"source": "auto", "target": "zh-Hans", "mode": "original"}})
}
