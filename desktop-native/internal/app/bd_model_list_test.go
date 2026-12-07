package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestBdModelList: a board's Model field lists the agent's models where its
// computer gives them, picks one, and takes a name as typed; with no list
// it stays a text field (Discord: Lifesign). Shots go to $HDS_SHOTS.
func TestBdModelList(t *testing.T) {
	a := &App{ctx: context.Background()}
	st := a.bdSt()
	st.models = map[string][]chModelOpt{
		"codex": {{value: "gpt-6.2-sol", label: "GPT-6.2-Sol", modelID: "gpt-6.2-sol"}, {value: "gpt-6-luna", label: "gpt-6-luna"}},
		"agy":   nil,
	}
	f := &bdForm{agent: "codex"}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).FillWidth().FillHeight().Background(p.Background).Padding(20).Children(func() {
			a.bdModelField(c, p, "m", f, false)
		})
	}, 420, 460)
	frames := func() {
		for i := 0; i < 20; i++ {
			tt.Frame()
			tt.Advance(16 * time.Millisecond)
		}
	}
	frames()
	if err := tt.Click("Default"); err != nil {
		t.Fatal(err)
	}
	frames()
	if dir := os.Getenv("HDS_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(dir+"/board-models.png", buf.Bytes(), 0o644)
	}
	if err := tt.Click("GPT-6.2-Sol"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.model != "gpt-6.2-sol" {
		t.Fatalf("model %q", f.model)
	}
	// A name the list doesn't have, typed into the search, is taken as is.
	pk := st.modelPick["m"]
	pk.open, pk.search = true, "gpt-7-preview"
	frames()
	if err := tt.Click("gpt-7-preview"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.model != "gpt-7-preview" {
		t.Fatalf("model %q", f.model)
	}
	// An agent with no list: the text field.
	f.agent, f.model = "agy", ""
	frames()
	if err := tt.Click("GPT-6.2-Sol"); err == nil {
		t.Fatal("agy listed codex's models")
	}
}
