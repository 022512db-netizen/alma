package app

import (
	"encoding/json"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// pjA3OnEvent is ReferenceOpenListener (and Chat.tsx's inline case):
// `alma ref open <uri>` from the model or a terminal broadcasts
// reference_open, which opens the reference as a click would.
func (a *App) pjA3OnEvent(ev api.Event) {
	if ev.Type != "reference_open" {
		return
	}
	var d struct {
		URI string `json:"uri"`
	}
	if json.Unmarshal(ev.Data, &d) != nil || d.URI == "" {
		return
	}
	a.pjOpenReference(d.URI, "")
}
