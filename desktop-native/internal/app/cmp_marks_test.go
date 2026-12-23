package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// What is a link in a draft, and what stays as typed.
func TestCmpLinks(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"https://github.com/yetone/alma", []string{"https://github.com/yetone/alma"}},
		{"看看 https://x.com/a/status/1。谢谢", []string{"https://x.com/a/status/1"}},
		{"看看https://x.com，还有http://localhost:3000/a", []string{"https://x.com", "http://localhost:3000/a"}},
		{"(see https://en.wikipedia.org/wiki/Go_(game)).", []string{"https://en.wikipedia.org/wiki/Go_(game)"}},
		{"http://127.0.0.1:8080/ and http://[::1]:80/", []string{"http://127.0.0.1:8080/", "http://[::1]:80/"}},
		{"https://", nil},
		{"https://git", nil},
		{"https://github.c", nil},
		{"[docs](https://alma.now/docs)", nil},
		{"`https://alma.now`", nil},
		{"x=https://alma.now", nil},
		{"```\ncurl https://alma.now\n```\nhttps://alma.now/docs", []string{"https://alma.now/docs"}},
	} {
		var got []string
		for _, l := range cmpLinks(tc.text) {
			got = append(got, tc.text[l.start:l.end])
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.text, got, tc.want)
		}
	}
}

// The commands and names drawn whole in an agent's draft are ones it has.
func TestHdcTokens(t *testing.T) {
	builtins := []herdr.SlashCommand{{Name: "compact"}}
	own := []herdr.SlashCommand{{Name: "plugin:deploy"}}
	names := []herdr.SlashCommand{{Name: "pdf"}, {Name: "reviewer"}}
	for _, tc := range []struct {
		text, sigil string
		want        []string
	}{
		{"/compact keep the plan", "$", []string{"/compact"}},
		{"/plugin:deploy", "", []string{"/plugin:deploy"}},
		{"/comp", "$", nil},
		{"/Users/me/a.txt", "$", nil},
		{"run /compact", "$", nil},
		{"use $pdf, then $pdf。and $5 or a$pdf", "$", []string{"$pdf"}},
		{"use $pdf, then $pdf", "$", []string{"$pdf", "$pdf"}},
		{"ask @agent-reviewer or @reviewer", "@", []string{"@agent-reviewer"}},
	} {
		var got []string
		for _, r := range hdcTokens(tc.text, builtins, own, tc.sigil, names) {
			got = append(got, tc.text[r[0]:r[1]])
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.text, got, tc.want)
		}
	}
}

// The caret goes over a link's icon in one step each way, and Backspace
// after the icon opens the link's address up again.
func TestCmpLinkCaret(t *testing.T) {
	var m cmpMarks
	text := "see https://alma.now/docs"
	at, sel := -1, 0
	tt := ui.NewTester(func(c *ui.Context) {
		ta := ui.TextAreaBase(c.Key("ta"), &text).Lines(1, 9).FillWidth().FontSize(textSm).AutoFocus()
		if at >= 0 {
			ta.SetTextSelection(at, at)
			at = -1
		}
		m.apply(c, ta, text, theme.Light(), textSm, "", nil)
		sel, _ = ta.TextSelection()
	}, 500, 120)
	caret := func() int {
		tt.Frame()
		tt.Frame()
		return sel
	}
	at = 4
	if got := caret(); got != 4 {
		t.Fatalf("caret %d, want 4", got)
	}
	tt.Key(0, ui.KeyRight)
	if got := caret(); got != 12 {
		t.Errorf("right over the icon: %d, want 12", got)
	}
	tt.Key(0, ui.KeyRight)
	if got := caret(); got != 13 {
		t.Errorf("right in the address: %d, want 13", got)
	}
	tt.Key(0, ui.KeyLeft)
	if got := caret(); got != 12 {
		t.Errorf("left to the address: %d, want 12", got)
	}
	tt.Key(0, ui.KeyLeft)
	if got := caret(); got != 4 {
		t.Errorf("left over the icon: %d, want 4", got)
	}
	at = 12
	caret()
	tt.Key(0, ui.KeyBackspace)
	if got := caret(); got != 11 || text != "see https:/alma.now/docs" || len(m.slots) != 0 {
		t.Errorf("backspace after the icon: caret %d, %q, slots %v", got, text, m.slots)
	}
}

// ALMA_SHOTS=<dir> saves an agent's composer with a link, a command and a
// mention in its draft, light and dark.
func TestCmpMarksShots(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	a := New()
	defer a.Close()
	for _, tc := range []struct{ name, agent, text string }{
		{"link", "claude", "看看这个 https://github.com/yetone/alma/pull/576 能不能合，文档在 https://alma.now/docs/bots。"},
		{"long", "claude", "这个链接很长，会折行：https://github.com/yetone/alma-releases/actions/runs/20461234567/job/58812345678?pr=576#step:7:1234 看一下最后一步"},
		{"command", "claude", "/compact 保留计划和没做完的事"},
		{"mention", "codex", "用 $pdf 读一下 https://arxiv.org/abs/1706.03762 再总结"},
	} {
		for _, dark := range []bool{false, true} {
			p, mode := theme.Light(), "light"
			if dark {
				p, mode = theme.Dark(), "dark"
			}
			pane := herdr.ChatPane{ID: "p1", Agent: tc.agent, Cwd: "/w", AgentStatus: "idle"}
			s := &hdcState{panes: map[string]*hdcPaneSt{}, drafts: map[string]*hdcDraft{}}
			ps := &hdcPaneSt{key: "local:p1", sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1"), Pane: pane}}
			d := s.draft(ps.key)
			d.text = tc.text
			d.mentions, d.mentionsFor, d.mentionsAt = []herdr.SlashCommand{{Name: "pdf"}}, tc.agent, time.Now()
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Width(640).Padding(16).Background(p.Background).Children(func() {
					a.hdcComposer(c, p, s, ps, herdr.ChatState{})
				})
			}, 672, 170)
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			if len(d.marks.ranges) == 0 {
				t.Errorf("%s: nothing drawn whole in %q", tc.name, tc.text)
			}
			if d.text != tc.text {
				t.Errorf("%s: the draft became %q", tc.name, d.text)
			}
			if dir := os.Getenv("ALMA_SHOTS"); dir != "" {
				var b bytes.Buffer
				_ = png.Encode(&b, tt.Image())
				_ = os.WriteFile(filepath.Join(dir, "marks-"+tc.name+"-"+mode+".png"), b.Bytes(), 0o644)
			}
		}
	}
}
