package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ui "github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Done in the picker stages its notes in the composer: rounds of picking
// add up, a chip's × takes one out (with its region shot), and the send
// carries every pick's block ahead of the typed words (Discord: JoeyBase).
func TestPkStageAddsUpAndSendsWithText(t *testing.T) {
	a := New()
	key := "th1"
	a.pkStage(key, []bpPickEl{{Kind: "element", Tag: "button", Selector: "button.buy", Message: "make it blue"}}, "http://localhost:3000/", "Demo", nil)
	a.cmpAppend(key, &cmpAtt{name: "region-pick.png", mediaType: "image/png"})
	shot := a.cmp.atts[key][0].id
	a.pkStage(key, []bpPickEl{
		{Kind: "region", Message: "drop this panel"},
		{Kind: "element", Tag: "h1", Message: "bigger title"},
	}, "http://localhost:3000/", "Demo", map[int]string{0: shot})
	if n := len(a.cmp.picks[key]); n != 3 {
		t.Fatalf("staged = %d, want 3", n)
	}
	if !a.cmpCanSubmit(key, "") && a.pickModel() != "" {
		t.Fatal("staged picks alone should be sendable")
	}
	// The region's chip goes with its shot.
	a.pkRemove(key, a.cmp.picks[key][1])
	if n := len(a.cmp.atts[key]); n != 0 {
		t.Fatalf("region shot kept after its pick was removed: %d", n)
	}
	msg := pkWithText(pkBlock(a.cmp.picks[key]), "and tidy up")
	if strings.Count(msg, "<picked-element>") != 1 {
		t.Fatalf("one page should make one block:\n%s", msg)
	}
	for _, want := range []string{`[1] requested change: "make it blue"`, `[2] requested change: "bigger title"`, "page: http://localhost:3000/ (Demo)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in\n%s", want, msg)
		}
	}
	if !strings.HasSuffix(msg, "</system-reminder>\n\nand tidy up") {
		t.Fatalf("typed words should follow the block:\n%s", msg)
	}
	// The bubble: the typed words, and one card per pick.
	var words []string
	cards := 0
	for _, sg := range msgSplitReminders(msgStripHidden(msg)) {
		if sg.reminder {
			if m := msgParsePicked(sg.text); m != nil {
				cards += len(m.Els)
			}
		} else if w := strings.TrimSpace(sg.text); w != "" {
			words = append(words, w)
		}
	}
	if strings.Join(words, " ") != "and tidy up" || cards != 2 {
		t.Fatalf("bubble words %q, cards %d", words, cards)
	}
}

// Picks from different pages keep their own page line.
func TestPkBlockSplitsByPage(t *testing.T) {
	list := []*pkItem{
		{el: bpPickEl{Kind: "element", Tag: "a", Message: "one"}, url: "http://a/"},
		{el: bpPickEl{Kind: "element", Tag: "b", Message: "two"}, url: "http://b/"},
	}
	if got := strings.Count(pkBlock(list), "<picked-element>"); got != 2 {
		t.Fatalf("blocks = %d, want 2", got)
	}
	if pkWithText("", "") != "" {
		t.Fatal("no picks, no text should stay empty")
	}
}

// The picker's primary button says Done: it no longer sends by itself.
func TestPkScriptLabels(t *testing.T) {
	if !strings.Contains(bpInspectScript, "<span>Send</span>") || !strings.Contains(bpInspectScript, "'Send ' + pending : 'Send'") {
		t.Fatal("the picker script changed: update pkScriptLabels")
	}
	if strings.Contains(bpInspectScriptStaged, "<span>Send</span>") || !strings.Contains(bpInspectScriptStaged, "'Done · ' + pending : 'Done'") {
		t.Fatal("labels not replaced")
	}
}

// A file quote stays at the front of the turn, where the bubble reads it.
func TestPkWithTextKeepsQuoteFirst(t *testing.T) {
	q := "<quote><file_path>a.go</file_path><start_line>1</start_line><end_line>2</end_line><content>x</content></quote>"
	got := pkWithText("<picked-element>\nb\n</picked-element>", q+"\n\nwhy")
	quote, rest := msgParseQuote(got)
	if quote == nil || quote.filePath != "a.go" {
		t.Fatalf("quote lost:\n%s", got)
	}
	if !strings.HasSuffix(rest, "why") || strings.Contains(msgStripHidden(rest), "picked-element") {
		t.Fatalf("rest = %q", rest)
	}
}

// The chips draw over the textarea and their × takes one out.
func TestPkChipsDrawAndRemove(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	theme.RegisterFonts()
	a, _ := liveApp()
	a.pkStage("t1", []bpPickEl{
		{Kind: "element", Tag: "button", Selector: "button.on", Text: "开灯", Message: "按钮改成圆角，再大一点"},
		{Kind: "element", Tag: "div", Selector: "div.panel", Message: "make the panel quieter, drop the border and the shadow under it"},
	}, "http://localhost:3000/", "Demo", nil)
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Dark()
		ui.Column(c).Fill().Padding(10).Background(p.Background).TextColor(p.Foreground).Children(func() {
			ui.Column(c).Width(620).Radius(24).Background(p.Card).Border(1, p.Border).Children(func() {
				a.pkChips(c, p, "t1")
				ui.Text(c, "Ask anything").Padding(13).TextColor(p.MutedForeground)
			})
		})
	}, 660, 200)
	tt.SetScale(2)
	tt.SetDark(true)
	for range 5 {
		tt.Frame()
	}
	if dir := os.Getenv("ALMA_SHOT_DIR"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "pk-chips.png"), b.Bytes(), 0o644)
	}
	if !tt.HasText("按钮改成圆角，再大一点") {
		t.Fatalf("no note on the chip: %q", tt.Texts())
	}
	xs := tt.FindAll("Remove")
	if len(xs) == 0 {
		t.Fatalf("no remove button: %q", tt.Texts())
	}
	tt.ClickAt(xs[0].X+xs[0].W/2, xs[0].Y+xs[0].H/2)
	tt.Frame()
	if n := len(a.cmp.picks["t1"]); n != 1 {
		t.Fatalf("after ×: %d picks, want 1", n)
	}
}
