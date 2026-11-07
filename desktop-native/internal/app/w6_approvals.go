package app

// An approval decided elsewhere (another window, iOS, a channel) reaches
// /ws/handoff/tool-approvals as a "resolved" frame carrying the
// decision. Before msgHandoffApply drops the request, its decision is
// recorded against the tool call so the card turns into the decision
// row at once, as useToolApprovals' resolved handler does, instead of
// vanishing until the persisted approvalDecision arrives. It is view
// state only: no thread snapshot or message array is touched.

import (
	"encoding/json"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func (a *App) w6ApprovalResolved(s *msgPendState, f api.HandoffFrame) {
	if f.Type != "resolved" || s == nil {
		return
	}
	var d api.ApprovalDecision
	if json.Unmarshal(f.Decision, &d) != nil || d.RequestID == "" {
		return
	}
	for _, r := range s.approvals {
		if r.RequestID != d.RequestID {
			continue
		}
		tcid := r.ToolCallID()
		if tcid == "" {
			return
		}
		if _, ok := s.optimistic[tcid]; ok {
			return // this window decided it
		}
		action := d.Action
		switch action {
		case "allow_once", "allow_always", "deny", "deny_with_reason":
		default:
			action = "deny"
			if d.Approved {
				action = "allow_once"
			}
		}
		reason := d.DenyReason
		if reason == "" && action == "deny_with_reason" {
			reason = d.Reason
		}
		if s.optimistic == nil {
			s.optimistic = map[string]api.ApprovalResponse{}
		}
		s.optimistic[tcid] = api.ApprovalResponse{Action: action, Reason: reason}
		return
	}
}
