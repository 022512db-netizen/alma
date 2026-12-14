package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// /fast switches Fast for a Codex-over-ACP chat, whose agent has no /fast
// of its own; the text is not sent as a prompt (Discord: Sloan).
func TestCmpFastCommand(t *testing.T) {
	for in, want := range map[string]string{"/fast": "flip", " /FAST ": "flip", "/fast on": "on", "/fast off": "off", "/fast now": "", "/faster": "", "fast": "", "/fast on please": ""} {
		on, ok := cmpFastCommand(in)
		got := ""
		switch {
		case ok && on == nil:
			got = "flip"
		case ok && *on:
			got = "on"
		case ok:
			got = "off"
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}

	a, ts := liveApp()
	a.cmpInit()
	ts.data.Model = "codex:gpt-5.5"
	a.threads[0].Model = "codex:gpt-5.5"
	a.cmp.models = []api.CmpModel{{ProviderID: "codex", ProviderType: "acp", ID: "gpt-5.5", Name: "GPT-5.5", Capabilities: api.CmpCaps{Reasoning: true, AcpFastMode: true}}}
	m := a.cmpModel(a.pickModelFor("t1"))
	if !a.cmpFastOffered("t1") {
		t.Fatal("/fast is not offered for an ACP model with a Fast switch")
	}
	s := a.cmpSlashRefresh("t1", "/fa")
	found := false
	for _, it := range s.items {
		found = found || it.label == "/fast"
	}
	if !found {
		t.Fatalf("/fast is not in the slash menu: %+v", s.items)
	}
	a.cmpRunFastCommand("t1", nil)
	if !a.cmpFast("t1", m) {
		t.Fatal("/fast left Fast off")
	}
	a.cmpRunFastCommand("t1", nil)
	if a.cmpFast("t1", m) {
		t.Fatal("a second /fast left Fast on")
	}
	off := false
	a.cmpRunFastCommand("t1", &off)
	if a.cmpFast("t1", m) {
		t.Fatal("/fast off turned Fast on")
	}

	// A model without Fast: not offered, and the switch is left alone.
	a.cmp.models[0].Capabilities.AcpFastMode = false
	if a.cmpFastOffered("t1") {
		t.Fatal("/fast is offered for a model without Fast")
	}
	a.cmpRunFastCommand("t1", nil)
	if v := a.cmp.fast["t1"]; v == nil || *v {
		t.Fatalf("a model without Fast changed the switch: %v", v)
	}
	// Typed out in full it is still the first row, ahead of a skill whose
	// description says "faster": Enter picked that skill (Discord: Sloan).
	a.cmp.skillList = []api.SKSkill{{ID: "enliven", Name: "enliven", Description: "Make an app measurably faster", Enabled: true}}
	s = a.cmpSlashRefresh("t1", "/fast")
	if len(s.items) == 0 || s.items[s.sel].label != "/fast" {
		t.Fatalf("Enter on a typed /fast picks %+v", s.items)
	}
}

// Turning Fast off on a model whose defaultServiceTier is "priority" stays off
// after the thread reloads from the server (Discord: tangcuyu).
func TestCmpFastExplicitFalseSurvivesPriorityDefault(t *testing.T) {
	a, ts := liveApp()
	a.cmpInit()
	m := &api.CmpModel{
		ProviderID: "p1",
		ID:         "m-priority",
		Capabilities: api.CmpCaps{
			ServiceTiers:       []string{"priority"},
			DefaultServiceTier: "priority",
		},
	}
	// Before any choice, priority default makes Fast on.
	if !a.cmpFast("t1", m) {
		t.Fatal("priority-default model should start with Fast on")
	}
	// User turns Fast off, then in-memory cache is cleared (simulating reload).
	a.cmpSetFast("t1", false)
	delete(a.cmp.fast, "t1")
	if ts.data.FastMode == nil || *ts.data.FastMode {
		t.Fatalf("thread data FastMode = %v, want *false", ts.data.FastMode)
	}
	if a.cmpFast("t1", m) {
		t.Fatal("explicit fastMode=false reverted to true on priority-default model")
	}
}
