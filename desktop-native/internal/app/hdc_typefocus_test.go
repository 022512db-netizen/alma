package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// In herdr chat too, typing or pasting after a click into the messages
// goes to the composer, which keeps the focus for what follows.
func TestHerdrTypeToFocus(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	of, oc, or := hdcClipFiles, c3ClipFormats, c3ClipRead
	defer func() { hdcClipFiles, c3ClipFormats, c3ClipRead = of, oc, or }()
	hdcClipFiles = func() ([]string, error) { return nil, nil }
	c3ClipFormats = func() []transfer.Format { return nil }
	c3ClipRead = func(transfer.Format) ([]byte, error) { return nil, nil }
	a := New()
	p := theme.Light()
	s := &hdcState{panes: map[string]*hdcPaneSt{}, drafts: map[string]*hdcDraft{}}
	ps := &hdcPaneSt{key: "h:p1", sel: &hdcSel{Pane: herdr.ChatPane{ID: "p1", Agent: "claude"}}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Children(func() {
			ui.Text(c.Key("reply"), "a reply from the agent").Selectable()
			a.hdcComposer(c, p, s, ps, herdr.ChatState{}, func() {})
		})
	}, 600, 400)
	tt.Frame()
	tt.Frame()
	d := s.draft(ps.key)
	d.text = "draft "
	if err := tt.Click("a reply from the agent"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("x")
	tt.Frame()
	tt.Frame()
	if d.text != "draft x" {
		t.Fatalf("typed: text = %q", d.text)
	}
	tt.Type("y") // the composer has the focus now
	tt.Frame()
	if d.text != "draft xy" {
		t.Fatalf("typed again: text = %q", d.text)
	}
	if err := tt.Click("a reply from the agent"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.SetClipboard(" pasted")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	if d.text != "draft xy pasted" {
		t.Fatalf("pasted: text = %q", d.text)
	}
}

func TestHdcQuoteInto(t *testing.T) {
	for _, c := range []struct{ draft, sel, want string }{
		{"", "one line", "> one line\n\n"},
		{"", "  a\n\nb  ", "> a\n>\n> b\n\n"},
		{"look at\n", "x y", "look at\n\n> x y\n\n"},
	} {
		if got := hdcQuoteInto(c.draft, c.sel); got != c.want {
			t.Errorf("hdcQuoteInto(%q, %q) = %q, want %q", c.draft, c.sel, got, c.want)
		}
	}
}
