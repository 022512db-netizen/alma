package app

import (
	"image/png"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func TestMsgCapText(t *testing.T) {
	if s, cut := msgCapText("short"); cut || s != "short" {
		t.Fatalf("short text cut: %q %v", s, cut)
	}
	lines := strings.Repeat("a line of text\n", msgRenderCap/10)
	s, cut := msgCapText(lines)
	if !cut || len(s) > msgRenderCap || !strings.HasSuffix(s, "\n") || len(s) < msgRenderCap/2 {
		t.Fatalf("lines: cut=%v len=%d, want a whole line at most %d", cut, len(s), msgRenderCap)
	}
	// One line of multi-byte characters: cut on a character's boundary.
	wide := strings.Repeat("中", msgRenderCap)
	s, cut = msgCapText(wide)
	if !cut || !utf8.ValidString(s) || len(s) > msgRenderCap {
		t.Fatalf("wide: cut=%v len=%d valid=%v", cut, len(s), utf8.ValidString(s))
	}
}

// GitHub #392: a 4.5 MB message laid out every line of itself, the first
// frame taking minutes (a user message's hard-broken paragraph worst).
// The chat now shows its start and offers the rest as a file.
func TestMsgHugeMessageStaysResponsive(t *testing.T) {
	var b strings.Builder
	for b.Len() < 4_500_000 {
		b.WriteString("Some **log** line with `code` and words here, more words to fill.\n")
	}
	huge := b.String()
	for _, role := range []string{"assistant", "user"} {
		t.Run(role, func(t *testing.T) {
			a := New()
			t.Cleanup(a.Close)
			a.threadsReady, a.connected = true, true
			tt := ui.NewTester(a.View, 1200, 800)
			a.BenchLoad(1)
			benchEvent(a, "thread_generating", map[string]any{"id": "bench", "isGenerating": false})
			benchEvent(a, "message_added", benchMsg("huge", role, huge, 10))
			t0 := time.Now()
			tt.Frame()
			first := time.Since(t0)
			t0 = time.Now()
			tt.Frame()
			next := time.Since(t0)
			// Uncapped: 28 s (assistant) and 90 s (user) for the first frame,
			// 0.35 s for each after it, on an M5 Pro.
			if first > 8*time.Second || next > 2*time.Second {
				t.Fatalf("frames took %v then %v", first, next)
			}
			if !tt.HasText("Open full text") {
				t.Fatalf("no Open full text under the cut message")
			}
			// Open full text shows it all in Alma, not in another app
			// (Discord: Taichi94), and stays as quick: its list lays out
			// only the blocks in view.
			if err := tt.Click("Open full text"); err != nil {
				t.Fatal(err)
			}
			t0 = time.Now()
			tt.Frame()
			tt.Frame()
			opened := time.Since(t0)
			f := &a.msgState().full
			if !f.open || strings.Join(f.blocks, "") != huge {
				t.Fatalf("dialog open=%v, blocks join to the text: %v", f.open, strings.Join(f.blocks, "") == huge)
			}
			if opened > 4*time.Second {
				t.Fatalf("the full-text dialog's frames took %v", opened)
			}
		})
	}
}

func TestMsgFullBlocks(t *testing.T) {
	const max = 64
	para := strings.Repeat("word ", 20) + "\n\n"
	code := "```go\n" + strings.Repeat("x := 1 // a line of code\n", 30) + "```\n\n"
	wide := strings.Repeat("中", 200) + "\n"
	s := para + para + code + para + wide + para + "~~~~\n" + strings.Repeat("y\n", 10) + "~~~~\n" + para + "```json\n{}\n" + strings.Repeat("{\"k\":1},", 100) + "\n{}\n```\n" + para
	blocks := msgFullBlocks(s, max)
	if len(blocks) < 5 {
		t.Fatalf("%d blocks", len(blocks))
	}
	for i, b := range blocks {
		if !utf8.ValidString(b) {
			t.Fatalf("block %d cut inside a character", i)
		}
		if len(b) > 4*max+len("```go\n")*2+64 {
			t.Fatalf("block %d is %d bytes", i, len(b))
		}
		// Each block's fences balance, so it renders alone as in the whole.
		open := ""
		for _, line := range strings.Split(b, "\n") {
			if f := msgFenceMark(strings.TrimLeft(line, " ")); f != "" {
				if open == "" {
					open = f
				} else if strings.HasPrefix(line, open) {
					open = ""
				}
			}
		}
		if open != "" {
			t.Fatalf("block %d leaves a fence open: %q", i, b)
		}
	}
	// Text with no fence long enough to be cut joins back to itself.
	plain := strings.Repeat(para, 40) + wide
	if got := strings.Join(msgFullBlocks(plain, max), ""); got != plain {
		t.Fatalf("plain text did not join back")
	}
}

// TestMsgFullDialogShot draws the full-text dialog over a long reply, for
// a look (ALMA_FULL_SHOTS=dir).
func TestMsgFullDialogShot(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 120_000; i++ {
		b.WriteString("## 第 " + strconv.Itoa(i+1) + " 节\n\n今天的定时汇报：市场整体平稳，**重点**关注三件事。这里是一段比较长的正文，用来把消息撑到超过聊天里显示的上限。\n\n- 第一条\n- 第二条\n\n")
	}
	a := New()
	t.Cleanup(a.Close)
	a.threadsReady, a.connected = true, true
	tt := ui.NewTester(a.View, 1200, 800)
	a.BenchLoad(1)
	benchEvent(a, "thread_generating", map[string]any{"id": "bench", "isGenerating": false})
	benchEvent(a, "message_added", benchMsg("long", "assistant", b.String(), 10))
	for i := 0; i < 6; i++ {
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	if dir := os.Getenv("ALMA_FULL_SHOTS"); dir != "" {
		f, _ := os.Create(dir + "/full-chat.png")
		png.Encode(f, tt.Image())
		f.Close()
	}
	if err := tt.Click("Open full text"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("第 1 节") {
		t.Fatalf("the dialog does not show the text's start")
	}
	if dir := os.Getenv("ALMA_FULL_SHOTS"); dir != "" {
		f, err := os.Create(dir + "/full-dialog.png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, tt.Image())
	}
}
