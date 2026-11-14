package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A thread whose model this computer no longer offers (the main
// conversation, written by another device or a removed provider) goes out
// with the next usable model, so its chip never reads "Select model...".
func TestPickModelForSkipsUnofferedModels(t *testing.T) {
	a := &App{
		states: map[string]*threadState{},
		models: []api.Model{{ProviderID: "p", ID: "a"}, {ProviderID: "p", ID: "b"}},
	}
	set := func(m string) {
		a.states["t"] = &threadState{id: "t", data: &api.ThreadWithMessages{Thread: api.Thread{ID: "t", Model: m}}}
	}

	set("p:b")
	if got := a.pickModelFor("t"); got != "p:b" {
		t.Fatalf("offered thread model: got %q", got)
	}

	set("gone:x")
	if got := a.pickModelFor("t"); got != "p:a" {
		t.Fatalf("unoffered, no default: got %q, want first model", got)
	}
	a.defaultModel = "p:b"
	if got := a.pickModelFor("t"); got != "p:b" {
		t.Fatalf("unoffered: got %q, want the default", got)
	}
	a.defaultModel = "gone:y"
	set("deepseek-flash") // no provider at all
	if got := a.pickModelFor("t"); got != "p:a" {
		t.Fatalf("stale default too: got %q, want first model", got)
	}

	// Before the list loads, a set model is kept as is.
	a.models = nil
	if got := a.pickModelFor("t"); got != "deepseek-flash" {
		t.Fatalf("list not loaded: got %q", got)
	}
}
