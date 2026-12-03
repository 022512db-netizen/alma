package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The Reasoning card would not open in a side chat's pane (Discord:
// Kayphoon): both panes' composers fed one hover state, the main thread's
// "not hovered" undoing the side chat's "hovered" every frame. The card
// now belongs to the composer whose trigger has the pointer.
func TestUx34SplitReasoningCardOpens(t *testing.T) {
	a, tt, frames := ux34SplitSeed(t)
	a.cmp.models = []api.CmpModel{{ProviderID: "c", ProviderName: "Mine", ProviderType: "custom", ID: "m", Name: "M",
		Capabilities: api.CmpCaps{FunctionCalling: true, Reasoning: true}}}
	a.state("t1").data.Model = "c:m"
	a.state("side").data.Model = "c:m"
	frames(20)
	hits := tt.FindAll("Reasoning")
	if len(hits) < 2 {
		t.Fatalf("want a Reasoning button in each pane, got %d: %q", len(hits), tt.Texts())
	}
	r := hits[0]
	for _, h := range hits {
		if h.X > r.X {
			r = h // the side chat's
		}
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	frames(2)
	h := &a.cmp.effortP
	if h.owner != "side" || !h.want {
		t.Fatalf("hovering the side chat's trigger: owner %q want %v", h.owner, h.want)
	}
	gen := h.gen
	frames(10)
	if h.gen != gen || !h.want {
		t.Fatalf("the hover state flipped while the pointer stayed: gen %d→%d want %v", gen, h.gen, h.want)
	}
	h.open = true // the open delay runs on a real timer
	frames(20)
	cards := tt.FindAll("Adjust the reasoning effort for models that support extended thinking.")
	if len(cards) != 1 {
		t.Fatalf("%d Reasoning cards shown, want the side chat's alone: %q", len(cards), tt.Texts())
	}
	if cards[0].X+cards[0].W < r.X {
		t.Fatalf("the card %+v is not under the side chat's trigger %+v", cards[0], r)
	}
	if err := tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	frames(4)
	if got := a.cmpEffort("side", a.cmpModel("c:m")); got != "high" {
		t.Fatalf("side chat effort %q, want high", got)
	}
	if got := a.cmpEffort("t1", a.cmpModel("c:m")); got == "high" {
		t.Fatal("the pick landed on the main thread too")
	}
}
