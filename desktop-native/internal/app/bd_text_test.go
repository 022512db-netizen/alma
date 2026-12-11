package app

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestBdPlain: a tile shows a card's Markdown as its words, one line, with
// no `**`, `#`, fences or link targets (X: @JonahFu).
func TestBdPlain(t *testing.T) {
	cases := []struct{ in, want string }{
		{"## Steps\n\n- Open **Settings**\n- [ ] Click [the docs](https://x.dev/d)", "Steps Open Settings Click the docs"},
		{"Run:\n```sh\npnpm test\n```\nthen `go vet`", "Run: pnpm test then go vet"},
		{"<!-- template: describe the bug -->\n> quoted *note* and ~~old~~ __new__\n\n---\n1. one", "quoted note and old new one"},
		{"![shot](https://x.dev/a.png) snake_case_name stays", "snake_case_name stays"},
		{"plain text", "plain text"},
	}
	for _, c := range cases {
		if got := bdPlain(c.in); got != c.want {
			t.Errorf("bdPlain(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestBdCardMarkdown: an opened card draws its text and its last reply as
// Markdown, not their source; the pencil turns the text into its source
// to edit, and it turns back once the field lets go (X: @JonahFu). The
// shots go to $HDS_SHOTS.
func TestBdCardMarkdown(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	st := a.bdSt()
	body := "## Steps to fix\n\n- Open **Settings**\n- Read [the docs](https://example.com/docs)\n\n```sh\npnpm test\n```"
	st.cards = []bdCard{{ID: "c1", Column: "review", Title: "Fix the login timeout", Body: body,
		LastReply: "Done: **all green**.\n\n1. `go test ./...` passed\n2. Shipped"}}
	a.bdOpenCard("c1")
	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Box(c).Fill().Background(p.Background).Children(func() { a.bdCardDialog(c, p) })
	}, 720, 860)
	tt.SetScale(2)
	frames := func() {
		for range 30 {
			tt.Frame()
			tt.Advance(16 * time.Millisecond)
		}
	}
	frames()
	all := strings.Join(tt.Texts(), "\n")
	for _, s := range []string{"Steps to fix", "Settings", "the docs", "pnpm test", "all green", "Shipped"} {
		if !strings.Contains(all, s) {
			t.Errorf("%q not shown; texts: %q", s, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "**") || strings.Contains(s, "```") || strings.HasPrefix(s, "## ") || strings.Contains(s, "](https://") {
			t.Errorf("raw Markdown shown: %q", s)
		}
	}
	bdShot(t, tt, "board-card-markdown")

	if err := tt.Click("Edit text"); err != nil {
		t.Fatalf("%v; texts: %q", err, tt.Texts())
	}
	frames()
	if !st.detEdit {
		t.Fatal("the pencil did not open the source")
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "Steps to fix") {
		t.Errorf("the drawn text stayed beside the field; texts: %q", tt.Texts())
	}
	bdShot(t, tt, "board-card-markdown-edit")
	if st.detForm.body != body {
		t.Fatalf("body changed to %q", st.detForm.body)
	}
	// Focus elsewhere: back to the drawn text.
	if !st.detFocused {
		t.Fatal("the pencil did not focus the field")
	}
	// The title field, just under the column chip.
	r, ok := tt.Find("Review")
	if !ok {
		t.Fatalf("no column chip; texts: %q", tt.Texts())
	}
	tt.ClickAt(r.X+40, r.Y+r.H+30)
	frames()
	if st.detEdit {
		t.Error("the text stayed in its source after the field let go")
	}
}

func bdShot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("HDS_SHOTS")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/"+name+".png", buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
