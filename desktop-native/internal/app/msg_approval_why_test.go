package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestMsgApprovalWhy: a Bash card says why it asks (the tool model's
// description, a local rule, or no check) and how risky, with the command
// on its own; a card without the analysis keeps its message.
func TestMsgApprovalWhy(t *testing.T) {
	i18n.SetLanguage("en")
	bash := func(md map[string]any) *api.ApprovalRequest {
		return &api.ApprovalRequest{Source: "bash", ThreadID: "t1", Message: "whole message", Metadata: md}
	}
	w := msgApprovalWhyOf(bash(map[string]any{"command": "ffmpeg -i a.mov b.mp4", "description": "Renders the video to b.mp4", "riskLevel": "medium", "mightModifyFiles": true, "basis": "model"}))
	if w == nil || w.reason != "Renders the video to b.mp4" || w.command != "ffmpeg -i a.mov b.mp4" || w.risk != "Medium risk · May modify files" {
		t.Fatalf("model: %+v", w)
	}
	w = msgApprovalWhyOf(bash(map[string]any{"command": "rm -rf x", "description": "Execute: rm -rf x", "riskLevel": "medium", "mightModifyFiles": true, "basis": "rule"}))
	if w == nil || w.reason == "Execute: rm -rf x" || w.reason == "" {
		t.Fatalf("rule: %+v", w)
	}
	w = msgApprovalWhyOf(bash(map[string]any{"command": "make", "description": "Execute command: make", "riskLevel": "high", "mightModifyFiles": false, "basis": "unchecked"}))
	if w == nil || w.reason == "Execute command: make" || w.risk != "High risk" || w.level != "high" {
		t.Fatalf("unchecked: %+v", w)
	}
	// An older server (no basis), another source, or no command: as before.
	for _, r := range []*api.ApprovalRequest{
		bash(map[string]any{"command": "make", "riskLevel": "medium"}),
		bash(map[string]any{"basis": "model"}),
		{Source: "acp", Metadata: map[string]any{"command": "x", "basis": "model"}},
		{Source: "bash"},
	} {
		if w := msgApprovalWhyOf(r); w != nil {
			t.Errorf("%+v: want the message as it is, got %+v", r, w)
		}
	}
	if got := msgAlwaysAllowLabel(&api.ApprovalRequest{ThreadID: "t1"}); got != "Allow in This Chat" {
		t.Errorf("thread label %q", got)
	}
	if got := msgAlwaysAllowLabel(&api.ApprovalRequest{}); got != "Always Allow" {
		t.Errorf("threadless label %q", got)
	}
}
