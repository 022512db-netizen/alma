package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestE2PaStillRegistered(t *testing.T) {
	reg := map[string]string{"a": "CmdOrCtrl+Shift+1"}
	cases := []struct {
		id, acc string
		want    bool
	}{
		{"a", "CmdOrCtrl+Shift+1", true},  // disabled from the list: keeps firing
		{"a", "CmdOrCtrl+Shift+2", false}, // a new accelerator is not this run's
		{"b", "CmdOrCtrl+Shift+1", false}, // never registered
		{"a", "", false},
	}
	for _, c := range cases {
		if got := e2PaStillRegistered(reg, c.id, c.acc); got != c.want {
			t.Errorf("e2PaStillRegistered(%q, %q) = %v, want %v", c.id, c.acc, got, c.want)
		}
	}
}

// An Enter while an input method composes does not submit; once the
// candidate is committed, Enter submits.
func TestE2ImeEnter(t *testing.T) {
	var v string
	submits := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() {
			in := ui.TextInputBase(c.Key("in"), &v).Placeholder("Device name").Label("Device name").Width(200).OnTextKey(e2ImeEnter)
			if in.Submitted() {
				submits++
			}
		})
	}, 400, 200)
	tt.Frame()
	if err := tt.Click("Device name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Compose("nihao", 5)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submits != 0 {
		t.Fatalf("Enter during composition submitted (%d)", submits)
	}
	// The input method commits its candidate; Enter then submits.
	tt.Compose("", 0)
	tt.Type("你好")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submits != 1 {
		t.Fatalf("plain Enter: %d submits, want 1 (text %q)", submits, v)
	}
}

// Team's "Ask Alma" default: on unless the user has their own chat model
// (TeamPage: askTeamAlma ?? (settings ? !hasOwnModel : false)). It gates
// on settings.chat.defaultModel, not on the models list.
func TestE2TeamAskGate(t *testing.T) {
	a := &App{}
	st := &cvTeamState{}
	if st.ask(a) {
		t.Error("ask on before settings load")
	}
	a.settingsTree = map[string]any{}
	if !st.ask(a) {
		t.Error("ask off with no default model")
	}
	a.defaultModel = "p:m"
	if st.ask(a) {
		t.Error("ask on with the user's own model")
	}
	off := false
	st.askTeam = &off
	a.defaultModel = ""
	if st.ask(a) {
		t.Error("the toggle must win")
	}
}
