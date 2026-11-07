package herdr

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

type n3bCell struct {
	row, col int
	text     string
}

func n3bCursorCellOf(raw string) *n3bCell {
	for row, spans := range AnsiLines(raw) {
		col := 0
		for _, s := range spans {
			if s.Style.Cursor {
				return &n3bCell{row, col, s.Text}
			}
			col += TextWidth(s.Text)
		}
	}
	return nil
}

func n3bWant(t *testing.T, got *n3bCell, row, col int, text string) {
	t.Helper()
	if got == nil || *got != (n3bCell{row, col, text}) {
		t.Fatalf("cursor cell = %+v, want {%d %d %q}", got, row, col, text)
	}
}

func TestN3bCursorMarksItsCell(t *testing.T) {
	raw := WithCursor("\x1b[32m$ ls\x1b[0m\nab", 0, 2)
	n3bWant(t, n3bCursorCellOf(raw), 0, 2, "l")
	found := false
	for _, s := range ParseAnsi(raw) {
		if s.Style.Cursor {
			found = s.Style.Fg.Set()
		}
	}
	if !found {
		t.Fatal("the cursor's cell lost its color")
	}
	if got := StripAnsi(raw); got != "$ ls\nab" {
		t.Fatalf("StripAnsi = %q", got)
	}
}

func TestN3bCursorPastTheEnd(t *testing.T) {
	n3bWant(t, n3bCursorCellOf(WithCursor("$ ", 0, 2)), 0, 2, " ")
	n3bWant(t, n3bCursorCellOf(WithCursor("ab", 0, 5)), 0, 5, " ")
	n3bWant(t, n3bCursorCellOf(WithCursor("ab", 2, 0)), 2, 0, " ")
	n3bWant(t, n3bCursorCellOf(TrimTrailingBlankLines(WithCursor("ab\n\n", 1, 0))), 1, 0, " ")
}

func TestN3bCursorWide(t *testing.T) {
	n3bWant(t, n3bCursorCellOf(WithCursor("中文x", 0, 4)), 0, 4, "x")
	n3bWant(t, n3bCursorCellOf(WithCursor("中文x", 0, 3)), 0, 2, "文")
}

func TestN3bCursorThroughReflow(t *testing.T) {
	line := strings.TrimRight(strings.Repeat("word ", 20), " ")
	out := Reflow(WithCursor(line, 0, 98), 100, 30)
	if c := n3bCursorCellOf(out); c == nil || c.text != "d" {
		t.Fatalf("reflowed cursor = %+v", c)
	}
	if got := strings.ReplaceAll(StripAnsi(out), "\n", " "); got != line {
		t.Fatalf("reflowed text = %q", got)
	}
	n3bWant(t, n3bCursorCellOf(Reflow(WithCursor("> ", 0, 2), 100, 30)), 0, 2, " ")
	if c := n3bCursorCellOf(FittingRules(WithCursor("──────────", 0, 1), 5)); c == nil || c.text != "─" {
		t.Fatalf("rules cursor = %+v", c)
	}
}

func TestN3bCursorFrom(t *testing.T) {
	if got := CursorFrom(map[string]any{"row": 3.0, "col": 4.0, "visible": false}); got == nil || *got != (TerminalCursor{3, 4, false}) {
		t.Fatalf("got %+v", got)
	}
	if got := CursorFrom(map[string]any{"row": 3.0, "col": 4.0}); got == nil || *got != (TerminalCursor{3, 4, true}) {
		t.Fatalf("got %+v", got)
	}
	if CursorFrom(nil) != nil || CursorFrom(map[string]any{"row": -1.0, "col": 0.0}) != nil {
		t.Fatal("a missing or negative cursor is none")
	}
}

func TestN3bNerdFallbacks(t *testing.T) {
	installed := []string{"Arial", "JetBrainsMono Nerd Font", "JetBrainsMono Nerd Font Mono", "Hack NF", "Menlo", "Symbols Nerd Font Mono"}
	want := []string{"Symbols Nerd Font Mono", "JetBrainsMono Nerd Font Mono", "Hack NF", "JetBrainsMono Nerd Font"}
	if got := NerdFallbacks(installed); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestN3bTerminalFontStack(t *testing.T) {
	stack := TerminalFontStack(`"Fira Code", monospace`, []string{"FiraCode Nerd Font Mono"})
	if !strings.HasPrefix(stack, `"Fira Code", "FiraCode Nerd Font Mono", "Symbols Nerd Font Mono", "Symbols Nerd Font"`) {
		t.Fatalf("stack = %s", stack)
	}
	if !strings.HasSuffix(stack, "monospace") || strings.Count(stack, "monospace") != 2 {
		t.Fatalf("stack = %s", stack)
	}
	if s := TerminalFontStack("", nil); !strings.HasPrefix(s, `Menlo, Monaco, "Courier New"`) {
		t.Fatalf("default stack = %s", s)
	}
}

func TestN3bPageKeys(t *testing.T) {
	key := func(k string, shift, ctrl, alt, meta bool) KeyPress {
		return KeyPress{Key: k, Shift: shift, Ctrl: ctrl, Alt: alt, Meta: meta}
	}
	n, zero := 1200, 0
	shell, full := &n, &zero
	for _, sb := range []*int{shell, full, nil} {
		if PageKeyScrollsView(key("PageUp", true, false, false, false), sb, false) != "up" ||
			PageKeyScrollsView(key("PageDown", true, false, false, false), sb, false) != "down" {
			t.Fatal("Shift pages the view")
		}
	}
	if PageKeyScrollsView(key("PageUp", false, false, false, false), shell, false) != "up" {
		t.Fatal("a shell's history pages")
	}
	if PageKeyScrollsView(key("PageUp", false, false, false, false), full, false) != "" ||
		PageKeyScrollsView(key("PageDown", false, false, false, false), nil, false) != "" {
		t.Fatal("a full-screen app takes the key")
	}
	if in := TerminalKeyInput(KeyPress{Key: "PageUp", Code: "PageUp"}); in == nil || in.Text != "\x1b[5~" {
		t.Fatalf("PageUp bytes = %+v", in)
	}
	if PageKeyScrollsView(key("PageDown", false, false, false, false), full, true) != "down" {
		t.Fatal("scrolled back keeps paging")
	}
	if PageKeyScrollsView(key("PageUp", false, true, false, false), shell, true) != "" ||
		PageKeyScrollsView(key("PageDown", true, false, true, false), shell, false) != "" ||
		PageKeyScrollsView(key("PageUp", false, false, false, true), shell, false) != "" ||
		PageKeyScrollsView(key("ArrowUp", true, false, false, false), shell, true) != "" {
		t.Fatal("modified page keys and other keys are left alone")
	}
}

func TestN3bWidestOnlyGrows(t *testing.T) {
	f := &ScreenFeed{wake: make(chan struct{}, 1)}
	a, b := "a long line here", "short"
	f.apply(&a, -1, -1)
	f.apply(&b, -1, -1)
	if w := f.State().Widest; w != len(a) {
		t.Fatalf("widest = %d", w)
	}
}

func TestN3bFeedCursor(t *testing.T) {
	f := &ScreenFeed{wake: make(chan struct{}, 1)}
	s := "$ "
	f.apply(&s, -1, -1, map[string]any{"row": 0.0, "col": 2.0})
	if c := f.State().Cursor; c == nil || *c != (TerminalCursor{0, 2, true}) {
		t.Fatalf("cursor = %+v", c)
	}
	v := f.State().Version
	f.apply(&s, -1, -1, map[string]any{"row": 0.0, "col": 3.0})
	if f.State().Version == v {
		t.Fatal("a moved cursor is a change")
	}
	f.apply(&s, -1, -1)
	if f.State().Cursor != nil {
		t.Fatal("a read without a cursor says there is none")
	}
	if c := n3bPushCursor(map[string]any{"read": map[string]any{"cursor": map[string]any{"row": 1.0, "col": 0.0}}}); CursorFrom(c) == nil {
		t.Fatal("a push's read carries the cursor")
	}
}

func TestN3bNapWakes(t *testing.T) {
	w := make(chan struct{}, 1)
	go func() {
		time.Sleep(30 * time.Millisecond)
		w <- struct{}{}
	}()
	t0 := time.Now()
	n3bNap(context.Background(), 5*time.Second, w)
	if d := time.Since(t0); d > 2*time.Second || d < 60*time.Millisecond {
		t.Fatalf("nap took %v", d)
	}
}
