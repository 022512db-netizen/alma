package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The Task card names the model a subagent got (Discord: xiaoyumuxi).
func TestTkTaskModelLabel(t *testing.T) {
	a := &App{}
	a.cmp.models = []api.CmpModel{{ProviderID: "p1", ID: "helium-2", Name: "Helium 2"}}
	for _, tc := range []struct{ model, effort, want string }{
		{"", "high", ""},
		{"p1:helium-2", "high", "Helium 2 · high"},
		{"p1:helium-2", "", "Helium 2"},
		{"p9:astra-1", "", "astra-1"},
		{"astra-1", "low", "astra-1 · low"},
	} {
		if got := a.tkTaskModelLabel(tc.model, tc.effort); got != tc.want {
			t.Errorf("%q %q = %q, want %q", tc.model, tc.effort, got, tc.want)
		}
	}
	var ev msgSubEvent
	if err := json.Unmarshal([]byte(`{"context":{"taskId":"t","threadId":"th","subagentMessageId":"subagent-t-1","model":"p1:helium-2","reasoningEffort":"xhigh"}}`), &ev); err != nil {
		t.Fatal(err)
	}
	s := &msgToolStore{subs: map[string]*msgSubRun{}}
	if r := s.subRun(ev.Context); r.model != "p1:helium-2" || r.effort != "xhigh" {
		t.Fatalf("run %q %q", r.model, r.effort)
	}
}
