package app

import (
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
		})
	}
}
