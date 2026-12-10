package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Discord (starryard): a card opened its thread, and back on the lead's
// conversation its panel was closed. It opens again where it was; X, Esc
// and the strip close it for good.
func TestLeadPanelFollowsItsConversation(t *testing.T) {
	lead := &leadRef{ref: "t:lead", links: &api.LeadLinks{Lead: &api.LeadInfo{}}}
	h := &leadHub{refs: map[string]*leadRef{"t:lead": lead}}
	show := func(on bool) (*leadRef, bool) {
		h.frame++
		if on {
			lead.want = h.frame
		}
		return h.panelFollow()
	}
	h.panelRef = "t:lead"
	if _, open := show(true); !open {
		t.Fatal("the panel is not open on its conversation")
	}
	if _, open := show(false); open || h.panelRef != "" {
		t.Fatal("the panel stayed open on another chat")
	}
	show(false)
	if r, open := show(true); !open || r != lead || h.panelRef != "t:lead" {
		t.Fatal("back on the lead's conversation, the panel stayed closed")
	}
	h.panelClose()
	show(false)
	if _, open := show(true); open {
		t.Fatal("a panel closed by hand opened again")
	}
}
