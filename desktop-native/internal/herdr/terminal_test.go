package herdr

// Ports of origin herdr.test.ts's reflow cases and terminalKeys.test.ts.

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestReflowJoinsWrappedParagraph(t *testing.T) {
	raw := "⏺ The quick brown fox jumps over the lazy\n  dog and keeps on running far away"
	if got := Reflow(raw, 44, 80); got != "⏺ The quick brown fox jumps over the lazy dog and keeps on running far away" {
		t.Fatalf("wide: %q", got)
	}
	narrow := strings.Split(Reflow(raw, 44, 30), "\n")
	if len(narrow) <= 2 {
		t.Fatalf("narrow rows: %q", narrow)
	}
	for _, l := range narrow[1:] {
		if !strings.HasPrefix(l, "  ") {
			t.Fatalf("continuation %q does not hang", l)
		}
	}
}

func TestReflowKeepsListItems(t *testing.T) {
	raw := "- one\n- two\n\nlast"
	if got := Reflow(raw, 40, 80); got != raw {
		t.Fatalf("%q", got)
	}
}

func TestReflowMeters(t *testing.T) {
	bar := func(full int) string {
		return "   \x1b[38;5;153m\x1b[48;5;102m" + strings.Repeat("█", full) + strings.Repeat(" ", 50-full) + "\x1b[39m\x1b[49m " + itoa(full*2) + "% used"
	}
	raw := strings.Join([]string{bar(5), "", bar(0), "", "   \x1b[1m\x1b[38;5;153mSettings\x1b[0m  Status  \x1b[1m\x1b[48;5;153m Usage \x1b[0m  Stats"}, "\n")
	rows := strings.Split(Reflow(raw, 80, 40), "\n")
	var plain []string
	for _, r := range rows {
		plain = append(plain, StripAnsi(r))
	}
	for _, p := range plain {
		if TextWidth(p) > 40 {
			t.Fatalf("too wide: %q", p)
		}
	}
	if !regexp.MustCompile(`^ {3}█{3,4}\x{a0}+ 10% used$`).MatchString(plain[0]) {
		t.Fatalf("row 0 %q", plain[0])
	}
	if !regexp.MustCompile(`^ {3}\x{a0}{8,} 0% used$`).MatchString(plain[2]) {
		t.Fatalf("row 2 %q", plain[2])
	}
	if !strings.Contains(plain[4], " Usage ") {
		t.Fatalf("row 4 %q", plain[4])
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestCellWidth(t *testing.T) {
	for s, w := range map[string]int{"a": 1, "中": 2, "😀": 2, "❤️": 2, "é": 1, "─": 1, "👍🏽": 2} {
		if got := CellWidth(s); got != w {
			t.Errorf("%q: %d want %d", s, got, w)
		}
	}
	if g := Graphemes("éx👍🏽"); len(g) != 3 {
		t.Fatalf("graphemes %q", g)
	}
}

func TestParseAnsi(t *testing.T) {
	sp := ParseAnsi("\x1b[31mred\x1b[0m \x1b[1;38;5;208mx\x1b[38;2;1;2;3my\x1b]0;title\x07z\r")
	if len(sp) != 4 || sp[0].Text != "red" || sp[0].Style.Fg != (Color{Kind: ColorRGB, R: 204, G: 61, B: 61}) {
		t.Fatalf("%+v", sp)
	}
	if sp[2].Style.Fg != (Color{Kind: ColorRGB, R: 255, G: 135, B: 0}) || !sp[2].Style.Bold {
		t.Fatalf("208: %+v", sp[2])
	}
	if sp[3].Style.Fg != (Color{Kind: ColorRGB, R: 1, G: 2, B: 3}) || sp[3].Text != "yz" {
		t.Fatalf("true: %+v", sp[3:])
	}
	if l := AnsiLines("\x1b[32ma\nb\x1b[0m\nc"); len(l) != 3 || l[1][0].Style.Fg.Kind != ColorRGB || l[2][0].Style.Fg.Set() {
		t.Fatalf("lines %+v", l)
	}
	if got := FittingRules("ab──────cd", 6); StripAnsi(got) != "ab──cd" {
		t.Fatalf("rules %q", got)
	}
	// Wide CJK characters occupy 2 cells each; FittingRules must measure cell
	// width rather than grapheme count so boxed headers stay on a single line.
	cjk := "╭─ 中文标题测试项目 " + strings.Repeat("─", 40) + "╮"
	if got := FittingRules(cjk, 36); TextWidth(StripAnsi(got)) != 36 {
		t.Fatalf("cjk rules width = %d (%q), want 36", TextWidth(StripAnsi(got)), got)
	}
	if rows := strings.Split(Reflow(cjk, 62, 36), "\n"); len(rows) != 1 || TextWidth(StripAnsi(rows[0])) > 36 {
		t.Fatalf("cjk reflowed box rows = %q, want single line <= 36 cells", rows)
	}
}

func press(key, code string, mods ...string) *TerminalInput {
	e := KeyPress{Key: key, Code: code}
	for _, m := range mods {
		switch m {
		case "meta":
			e.Meta = true
		case "ctrl":
			e.Ctrl = true
		case "alt":
			e.Alt = true
		case "shift":
			e.Shift = true
		}
	}
	return TerminalKeyInput(e)
}

func keys(k ...string) *TerminalInput { return &TerminalInput{Keys: k} }
func text(s string) *TerminalInput    { return &TerminalInput{Text: s} }

func TestTerminalInput(t *testing.T) {
	cases := []struct {
		got, want *TerminalInput
	}{
		{press("a", "KeyA"), nil},
		{press("A", "KeyA", "shift"), nil},
		{press(" ", "Space"), nil},
		{press("Enter", ""), keys("enter")},
		{press("Enter", "Enter", "shift"), keys("shift+enter")},
		{press("Tab", "Tab", "shift"), keys("shift+tab")},
		{press("Escape", ""), keys("esc")},
		{press("ArrowUp", ""), keys("up")},
		{press("ArrowLeft", "ArrowLeft", "alt"), keys("alt+left")},
		{press("Backspace", "Backspace", "alt"), keys("alt+backspace")},
		{press("F5", ""), keys("f5")},
		{press("c", "KeyC", "ctrl"), keys("ctrl+c")},
		{press("∫", "KeyB", "alt"), keys("alt+b")},
		{press("Ï", "KeyF", "alt", "shift"), keys("alt+shift+f")},
		{press(" ", "Space", "ctrl"), keys("ctrl+space")},
		{press("Home", ""), text("\x1b[H")},
		{press("End", ""), text("\x1b[F")},
		{press("PageUp", ""), text("\x1b[5~")},
		{press("Delete", ""), text("\x1b[3~")},
		{press("PageDown", "PageDown", "shift"), text("\x1b[6;2~")},
		{press("End", "End", "ctrl"), text("\x1b[1;5F")},
		{press("c", "KeyC", "meta"), nil},
		{press("ArrowLeft", "ArrowLeft", "meta"), keys("ctrl+a")},
		{press("ArrowRight", "ArrowRight", "meta"), keys("ctrl+e")},
		{press("Backspace", "Backspace", "meta"), keys("ctrl+u")},
	}
	for i, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("case %d: got %+v want %+v", i, c.got, c.want)
		}
	}
	if PastedText("ls -la") != "ls -la" || PastedText("a\nb\r\nc") != "\x1b[200~a\rb\rc\x1b[201~" {
		t.Error("pastedText")
	}
	zero, some := 0, 120
	if !WheelGoesToApp("claude", &zero) || WheelGoesToApp("claude", &some) || WheelGoesToApp("claude", nil) || WheelGoesToApp("", &zero) || WheelGoesToApp("codex", &zero) {
		t.Error("wheelGoesToApp")
	}
	// pi and omp scroll their full-screen views themselves; with lines above
	// the screen the view scrolls herdr's history instead.
	if !WheelGoesToApp("pi", &zero) || !WheelGoesToApp("omp", &zero) || WheelGoesToApp("pi", &some) || WheelGoesToApp("omp", &some) || WheelGoesToApp("omp", nil) {
		t.Error("wheelGoesToApp")
	}
	if WheelInput(-2) != "\x1b[<64;1;1M\x1b[<64;1;1M" || WheelInput(1) != "\x1b[<65;1;1M" || WheelInput(0) != "" || len(WheelInput(50)) != 10*len("\x1b[<65;1;1M") {
		t.Error("wheelInput")
	}
	if KeyUsage("KeyA") != 4 || KeyUsage("Digit0") != 39 || KeyUsage("Digit1") != 30 || KeyUsage("F1") != 58 || KeyUsage("ArrowUp") != 82 || KeyUsage("Foo") != 0 {
		t.Error("keyUsage")
	}
	if ScreenRadius(402, 874) != 52 || ScreenRadius(820, 1180) != 29 {
		t.Errorf("screenRadius %v %v", ScreenRadius(402, 874), ScreenRadius(820, 1180))
	}
}

// origin herdr.test.ts "screenBackground".

func TestScreenBackgroundFindsThePaintedScreen(t *testing.T) {
	// The color a full-screen app paints, which a screen read leaves only behind the text.
	row := func(s string) string { return "\x1b[48;2;20;20;20m  " + s + "\x1b[0m" }
	bg, fg, ok := ScreenBackground(AnsiLines(strings.Join([]string{row("~/projects"), row("你好"), "", row("Thought for 0.3s"), row("Worked")}, "\n")))
	if !ok || bg != (Color{Kind: ColorRGB, R: 20, G: 20, B: 20}) || fg != (Color{Kind: ColorRGB, R: 230, G: 230, B: 230}) {
		t.Fatalf("got bg %+v fg %+v ok %v", bg, fg, ok)
	}
}

func TestScreenBackgroundLeavesABottomInputBox(t *testing.T) {
	// codex's composer, grown by Ctrl+J newlines under a short screen, is
	// most of the rows read but only at the bottom: not the screen's color.
	box := func(s string) string { return "\x1b[48;2;46;46;46m" + s + "\x1b[0m" }
	screen := strings.Join([]string{
		">_ OpenAI Codex (v0.172.0)", "model: gpt-5.5", "directory: ~/proj", "",
		box(" "), box("> hello"), box(" "), box(" "), box(" "), box(" "), box(" "),
	}, "\n")
	if _, _, ok := ScreenBackground(AnsiLines(screen)); ok {
		t.Fatal("the bottom input box painted the whole screen")
	}
}

func TestScreenBackgroundLeavesPlainShell(t *testing.T) {
	// A plain shell, and a few highlighted rows, stay on the view's own background.
	if _, _, ok := ScreenBackground(AnsiLines("$ ls\na b c\n$ ")); ok {
		t.Fatal("plain shell painted")
	}
	if _, _, ok := ScreenBackground(AnsiLines("$ git status\n\x1b[41mhighlight\x1b[0m\nfile1\nfile2\n$ ")); ok {
		t.Fatal("one highlighted row painted the screen")
	}
}
