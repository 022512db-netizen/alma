//go:build e2e

package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// p2d6FixedIDs stand in for the approvals' random request ids in the
// notice shots; p2-out/d6/d6p-ref.mjs writes the same ones into the DOM.
var p2d6FixedIDs = []string{"3f9c2a71", "8be04d65"}

// d6FixIDs rewrites the request ids in the thread's loaded messages, in the
// approvals' order, so the notice shots do not depend on the server's
// random ids.
func d6FixIDs(a *App, threadID string, approvals []api.D6Approval) {
	ts := a.states[threadID]
	if ts == nil || ts.data == nil {
		return
	}
	for i := range ts.data.Messages {
		parts := ts.data.Messages[i].Message.Parts
		for j := range parts {
			for k, ap := range approvals {
				if k < len(p2d6FixedIDs) && ap.ID != "" {
					parts[j].Text = strings.ReplaceAll(parts[j].Text, ap.ID, p2d6FixedIDs[k])
				}
			}
		}
	}
}
