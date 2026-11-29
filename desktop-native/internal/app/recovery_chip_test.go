package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func recoveryRow(t *testing.T, id, meta, text string) api.Message {
	t.Helper()
	var m api.Message
	raw := `{"id":"` + id + `","threadId":"t","createdAt":"2026-11-29T13:28:00Z","metadata":` + meta +
		`,"message":{"id":"` + id + `","role":"user","parts":[{"type":"text","text":` + strings.TrimSpace(mustJSON(text)) + `}]}}`
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

const recoveryEnvelope = "[System: The app was restarted while you were in the middle of a task. Your previous generation was interrupted.\nLast tools: Bash: {\"command\":\"cd ~/workspace && go test ./...\"}\nPlease review what you were doing and continue where you left off.]"

// Marked rows, rows with only source:"recovery", and rows from before
// either (the envelope alone) are all recovery injections; a user who
// types about it is not.
func TestRecoveryInjectedDetection(t *testing.T) {
	cases := []struct {
		name string
		m    api.Message
		want bool
	}{
		{"marked", recoveryRow(t, "a", `{"isRecoveryInjected":true,"source":"recovery"}`, recoveryEnvelope), true},
		{"source only", recoveryRow(t, "b", `{"source":"recovery","automated":true}`, "anything"), true},
		{"historical, no metadata", recoveryRow(t, "c", `{}`, recoveryEnvelope), true},
		{"historical subagent form", recoveryRow(t, "d", `{}`, "[System: The app was restarted mid-task. 2 interrupted subagent(s) were automatically resumed]"), true},
		{"user quoting it", recoveryRow(t, "e", `{}`, "why did I see [System: The app was restarted mid-task"), false},
		{"plain user", recoveryRow(t, "f", `{"source":"app"}`, "hello"), false},
	}
	for _, tc := range cases {
		if got := recoveryInjected(&tc.m); got != tc.want {
			t.Errorf("%s: recoveryInjected = %v, want %v", tc.name, got, tc.want)
		}
	}
	asst := recoveryRow(t, "g", `{}`, recoveryEnvelope)
	asst.Message.Role = "assistant"
	if recoveryInjected(&asst) {
		t.Error("an assistant row is never a recovery injection")
	}
}

// The list never draws the envelope (no bubble, no JSON); two recoveries
// in a row are one compaction-style chip, which opens a line of
// explanation and still no JSON.
func TestRecoveryRowRendersChipNotBubble(t *testing.T) {
	a := New()
	p := theme.Light()
	ts := &threadState{id: "t"}
	msgs := []api.Message{
		recoveryRow(t, "u1", `{"source":"app"}`, "run the tests"),
		recoveryRow(t, "r1", `{"isRecoveryInjected":true,"source":"recovery","automated":true}`, recoveryEnvelope),
		recoveryRow(t, "r2", `{}`, recoveryEnvelope), // an old row: no mark
	}
	render := func(msgs []api.Message) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(800).Children(func() {
				for i := range msgs {
					ui.Column(c.Key(msgs[i].ID)).Children(func() { a.msgRow(c, p, ts, msgs, i, false, false) })
				}
			})
		}, 900, 900)
		tt.Frame()
		return tt
	}
	// One recovery's chip (its text and its accessible label) is the yardstick.
	one := len(render(msgs[:2]).FindAll("Picked up where it left off"))
	tt := render(msgs)
	check := func(stage string) {
		t.Helper()
		all := strings.Join(tt.Texts(), "\n")
		for _, bad := range []string{"[System:", "Last tools", "\"command\"", "{"} {
			if strings.Contains(all, bad) {
				t.Fatalf("%s: %q on screen:\n%s", stage, bad, all)
			}
		}
		if !tt.HasText("run the tests") {
			t.Fatalf("%s: the user's own message is gone: %q", stage, tt.Texts())
		}
	}
	check("closed")
	if n := len(tt.FindAll("Picked up where it left off")); one == 0 || n != one {
		t.Fatalf("want one chip for the run of two recoveries, got %d: %q", n, tt.Texts())
	}
	if err := tt.Click("Picked up where it left off"); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Alma restarted while this task was running, so it continued from where it stopped. Nothing you need to do.") {
		t.Fatalf("chip did not open: %q", tt.Texts())
	}
	check("open")
}

// TestRecoveryShots writes the whole window with a resumed task, light and
// dark, closed and open, beside a compaction chip, into
// $ALMA_RECOVERY_SHOTS (for review); without it the test only draws them.
func TestRecoveryShots(t *testing.T) {
	dir := os.Getenv("ALMA_RECOVERY_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)
	for _, mode := range []string{"light", "dark"} {
		for _, open := range []bool{false, true} {
			a, ts := liveApp()
			a.threads[0].Title = "跑一遍 Go 测试"
			ts.data.Thread.Title = a.threads[0].Title
			ts.data.Messages = []api.Message{
				ctWithMeta(mustMsg("c0", "assistant", "", 0), map[string]any{"isCompactionIndicator": true, "compactedMessageCount": 213, "originalTokens": 250000, "compactedTokens": 52900}),
				mustMsg("u0", "user", "把 server-go 的测试跑一遍，挂了就修。", 1),
				mustMsg("a0", "assistant", "好，先跑 `go test ./...`。", 2),
				ctWithMeta(mustMsg("r0", "user", recoveryEnvelope, 3), map[string]any{"source": "recovery", "automated": true, "isRecoveryInjected": true}),
				mustMsg("a1", "assistant", "接着刚才的进度：`internal/schema` 两个 golden 缺了一行，已补上，测试全绿。", 4),
			}
			a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
			a.themeSetting = mode
			tt := ui.NewTester(a.View, 1100, 720)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			ctFrames(tt, 20)
			if all := strings.Join(tt.Texts(), "\n"); strings.Contains(all, "[System:") || strings.Contains(all, "\"command\"") {
				t.Fatalf("%s: the envelope is on screen:\n%s", mode, all)
			}
			if !tt.HasText("4 条消息") {
				t.Fatalf("%s: the title counts the recovery: %q", mode, tt.Texts())
			}
			if open {
				if err := tt.Click("已从上次中断处继续"); err != nil {
					t.Fatalf("no chip: %v; %q", err, tt.Texts())
				}
				ctFrames(tt, 30)
			}
			if dir == "" {
				continue
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			name := "desktop-recovery-" + mode + map[bool]string{false: "", true: "-open"}[open] + ".png"
			if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
