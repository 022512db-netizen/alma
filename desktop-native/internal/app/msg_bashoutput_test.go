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
)

// The Discord report's result: a shell still running, nothing printed yet.
const msgShellRunningJSON = `{"bash_id":"bash_1764166221002_x7k2","exitCode":null,"finishedAt":null,"running":true,"signal":null,
"startedAt":"2026-11-26T14:23:41.002Z","stderr":"","stderrTruncated":false,"stdout":"","stdoutTruncated":false,"timedOut":false}`

func msgShellJSON(t *testing.T, kv map[string]any) json.RawMessage {
	t.Helper()
	base := map[string]any{"bash_id": "b1", "stdout": "", "stderr": "", "stdoutTruncated": false, "stderrTruncated": false,
		"running": false, "exitCode": nil, "signal": nil, "startedAt": "2026-11-26T14:23:41.002Z", "finishedAt": nil, "timedOut": false}
	for k, v := range kv {
		base[k] = v
	}
	b, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMsgShellStatus(t *testing.T) {
	prev := i18n.Language()
	defer i18n.SetLanguage(prev)
	fin := "2026-11-26T14:23:44.252Z" // 3.25s after the start
	cases := []struct {
		lang string
		raw  json.RawMessage
		want string
		bad  bool
	}{
		{"zh", json.RawMessage(msgShellRunningJSON), "运行中 · 无输出", false},
		{"en", json.RawMessage(msgShellRunningJSON), "Running · No output", false},
		{"en", msgShellJSON(t, map[string]any{"running": true, "stdout": "building…\n"}), "Running", false},
		{"en", msgShellJSON(t, map[string]any{"exitCode": 0, "finishedAt": fin, "stdout": "ok\n"}), "Done · 3.2s", false},
		{"zh", msgShellJSON(t, map[string]any{"exitCode": 0, "finishedAt": fin, "stdout": "ok\n"}), "已结束 · 3.2s", false},
		{"en", msgShellJSON(t, map[string]any{"exitCode": 2, "finishedAt": fin, "stderr": "boom"}), "Exit code 2 · 3.2s", true},
		{"zh", msgShellJSON(t, map[string]any{"exitCode": 2, "finishedAt": fin, "stderr": "boom"}), "退出码 2 · 3.2s", true},
		{"zh", msgShellJSON(t, map[string]any{"exitCode": 124, "timedOut": true, "finishedAt": "2026-11-26T14:25:41.002Z"}), "已超时 · 2m 0s · 无输出", true},
		{"en", msgShellJSON(t, map[string]any{"signal": "SIGTERM", "finishedAt": "2026-11-26T15:25:41.002Z", "stdout": "x"}), "Killed by SIGTERM · 1h 2m", true},
	}
	for i, tc := range cases {
		i18n.SetLanguage(tc.lang)
		r, ok := msgShellReadOf(tc.raw)
		if !ok {
			t.Fatalf("%d: not read as a shell result: %s", i, tc.raw)
		}
		got, bad := msgShellStatus(r)
		if got != tc.want || bad != tc.bad {
			t.Errorf("%d: status = %q, %v; want %q, %v", i, got, bad, tc.want, tc.bad)
		}
	}
}

func TestMsgShellReadOfOtherShapes(t *testing.T) {
	for _, raw := range []string{``, `"plain text"`, `{"stdout":"x","stderr":""}`, `{"running":true}`, `[1,2]`} {
		if _, ok := msgShellReadOf(json.RawMessage(raw)); ok {
			t.Errorf("%q read as a BashOutput result", raw)
		}
	}
}

func TestMsgShellText(t *testing.T) {
	overflow := "... [this command has produced more than 1048576 characters of stdout; everything before this point was dropped by the shell buffer and cannot be recovered. Re-run redirecting output to a file if you need the beginning.] ...\n\n"
	elided := "\n\n... [5000 characters (120 lines) elided from the middle of this output — only the first 12000 and last 18000 characters are shown. Re-run with grep/head/tail/sed, or redirect to a file and Read the part you need, if the middle matters.] ...\n\n"
	got := msgShellText(overflow + "line 9000\n\x1b[32mok\x1b[0m" + elided + "line 9999\n")
	if want := "line 9000\nok\n…\nline 9999"; got != want {
		t.Errorf("msgShellText = %q, want %q", got, want)
	}
	if strings.Contains(got, "[") {
		t.Errorf("a model notice survived: %q", got)
	}
}

func TestMsgShellDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond:                     "0.4s",
		9500 * time.Millisecond:                    "9.5s",
		42 * time.Second:                           "42s",
		3*time.Minute + 5*time.Second:              "3m 5s",
		time.Hour + 2*time.Minute + 59*time.Second: "1h 2m",
	} {
		if got := msgShellDuration(d); got != want {
			t.Errorf("msgShellDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

// TestMsgBashOutputShots draws the BashOutput card's states, light and
// dark; with $ALMA_SHELLOUT_SHOTS set it writes them there for review.
func TestMsgBashOutputShots(t *testing.T) {
	dir := os.Getenv("ALMA_SHELLOUT_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)
	fin := "2026-11-26T14:23:52.640Z"
	part := func(id string, out json.RawMessage) *api.Part {
		return &api.Part{Type: "tool-BashOutput", ToolCallID: id, State: "output-available",
			Input: json.RawMessage(`{"bash_id":"bash_1764166221002_x7k2","timeout":60000}`), Output: out}
	}
	parts := []*api.Part{
		part("r1", json.RawMessage(msgShellRunningJSON)),
		part("r2", msgShellJSON(t, map[string]any{"running": true, "stdout": "vite v6.2.0 building for production...\ntransforming (812) src/main.tsx\n", "stdoutTruncated": true})),
		part("r3", msgShellJSON(t, map[string]any{"exitCode": 0, "finishedAt": fin, "stdout": "✓ 1204 modules transformed.\ndist/index.html   0.46 kB\ndist/assets/index.js  412.80 kB\n✓ built in 11.42s\n"})),
		part("r4", msgShellJSON(t, map[string]any{"exitCode": 1, "finishedAt": fin, "stdout": "Running 42 tests\n", "stderr": "FAIL src/app.test.ts > renders\nAssertionError: expected 2 to be 3\n"})),
		{Type: "tool-BashOutput", ToolCallID: "r5", State: "input-available", Input: json.RawMessage(`{"bash_id":"b2"}`)},
	}
	for _, mode := range []string{"light", "dark"} {
		a, _ := liveApp()
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		tt := ui.NewTester(func(c *ui.Context) {
			p := a.palette(c)
			ui.Column(c).FillWidth().FillHeight().Background(p.Background).Padding(20).Gap(10).Children(func() {
				for _, pt := range parts {
					ui.Column(c.Key(pt.ToolCallID)).Width(640).Children(func() { a.msgToolDetail(c, p, pt) })
				}
			})
		}, 700, 760)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		for i := 0; i < 10; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		for _, want := range []string{"运行中 · 无输出", "已结束 · 11s", "退出码 1 · 11s", "… 仅显示部分输出", "等待输出"} {
			if !tt.HasText(want) {
				t.Errorf("%s: no %q in %q", mode, want, tt.Texts())
			}
		}
		for _, raw := range []string{"bash_id", "stdoutTruncated", "exitCode"} {
			for _, s := range tt.Texts() {
				if strings.Contains(s, raw) {
					t.Errorf("%s: the card still shows the raw %q: %q", mode, raw, s)
				}
			}
		}
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bashoutput-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
