package app

// Pending tool approvals (the inline card ToolCallBlock draws under a tool
// waiting for permission, PendingApprovalCards for one with no tool part)
// and AskUserQuestion (the interactive card pinned above the composer, and
// AskUserQuestionResultCard at the tool call). The requests come from the
// server's /api/handoff routes and /ws/handoff sockets.

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type msgQDraft struct {
	idx    int
	sel    [][]string
	custom []string
	thread string // the thread whose composer gets the answers back (ux_qreturn.go)
	focus  bool   // Enter moved on from an own answer: the next field takes the keys
}

// msgQResolved is what the user submitted for a question, kept so the
// thread's summary card can show it (recordResolvedUserQuestion).
type msgQResolved struct {
	action    string
	questions []api.Question
	answers   []api.QuestionAnswer
}

type msgPendState struct {
	client *api.Client
	cancel context.CancelFunc

	approvals []api.ApprovalRequest
	questions []api.QuestionRequest

	optimistic map[string]api.ApprovalResponse // by toolCallId
	responding map[string]bool                 // by requestId
	reasonOpen map[string]bool
	reason     map[string]*string
	drafts     map[string]*msgQDraft
	resolved   map[string]*msgQResolved // by toolCallId
	summaryIdx map[string]int
	qErr       map[string]string
}

var msgDupSuffix = regexp.MustCompile(`_dup_\d+$`)

func msgCanonCallID(id string) string { return msgDupSuffix.ReplaceAllString(id, "") }

// msgPending returns the pending state, (re)starting the watchers when the
// client changed.
func (a *App) msgPending() *msgPendState {
	s := a.msgPend
	if s == nil {
		s = &msgPendState{
			optimistic: map[string]api.ApprovalResponse{}, responding: map[string]bool{},
			reasonOpen: map[string]bool{}, reason: map[string]*string{}, drafts: map[string]*msgQDraft{},
			resolved: map[string]*msgQResolved{}, summaryIdx: map[string]int{}, qErr: map[string]string{},
		}
		a.msgPend = s
	}
	if a.client != nil && s.client != a.client {
		if s.cancel != nil {
			s.cancel()
		}
		cl := a.client
		ctx, cancel := context.WithCancel(a.ctx)
		s.client, s.cancel = cl, cancel
		s.approvals, s.questions = nil, nil
		go cl.WatchHandoff(ctx, api.HandoffApprovalsWS, func() {
			list, err := cl.HandoffApprovals(ctx)
			if err == nil {
				a.update(func() {
					if s.client == cl {
						s.approvals = list
						s.forgetStale()
						a.ux31Settle(s)
					}
				})
			}
		}, func(f api.HandoffFrame) {
			a.update(func() {
				if s.client == cl {
					a.w6ApprovalResolved(s, f) // w6_approvals.go
					if f.Type == "show" {
						var r api.ApprovalRequest
						if json.Unmarshal(f.Request, &r) == nil {
							a.ux31ApprovalShown(s, r) // ux31_approval_notify.go
						}
					}
					s.approvals = msgHandoffApply(s.approvals, f, func(r api.ApprovalRequest) string { return r.RequestID })
					s.forgetStale()
					a.ux31Settle(s)
				}
			})
		})
		go cl.WatchHandoff(ctx, api.HandoffQuestionsWS, func() {
			list, err := cl.HandoffQuestions(ctx)
			if err == nil {
				a.update(func() {
					if s.client == cl {
						s.questions = list
						s.forgetStale()
						a.msgQReturnDrafts(s) // ux_qreturn.go
						a.ux31Settle(s)
					}
				})
			}
		}, func(f api.HandoffFrame) {
			a.update(func() {
				if s.client == cl {
					if f.Type == "show" {
						var q api.QuestionRequest
						if json.Unmarshal(f.Request, &q) == nil {
							a.ux31QuestionShown(s, q) // ux31_approval_notify.go
						}
					}
					s.questions = msgHandoffApply(s.questions, f, func(r api.QuestionRequest) string { return r.RequestID })
					s.forgetStale()
					a.msgQReturnDrafts(s) // ux_qreturn.go
					a.ux31Settle(s)
				}
			})
		})
	}
	return s
}

// forgetStale drops a local decision or answer whose tool call id is
// pending again: ids repeat across turns with some providers.
func (s *msgPendState) forgetStale() {
	for _, r := range s.approvals {
		if id := r.ToolCallID(); id != "" {
			delete(s.optimistic, id)
			delete(s.optimistic, msgCanonCallID(id))
		}
	}
	for _, r := range s.questions {
		if id := r.ToolCallID(); id != "" {
			delete(s.resolved, id)
			delete(s.resolved, msgCanonCallID(id))
		}
	}
}

// msgHandoffApply adds a shown request or drops a resolved one.
func msgHandoffApply[T any](list []T, f api.HandoffFrame, id func(T) string) []T {
	switch f.Type {
	case "show":
		var r T
		if json.Unmarshal(f.Request, &r) != nil || id(r) == "" {
			return list
		}
		for i := range list {
			if id(list[i]) == id(r) {
				list[i] = r
				return list
			}
		}
		return append(list, r)
	case "resolved":
		var d struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(f.Decision, &d) != nil || d.RequestID == "" {
			return list
		}
		return msgDropReq(list, d.RequestID, id)
	}
	return list
}

func msgDropReq[T any](list []T, rid string, id func(T) string) []T {
	out := list[:0:0]
	for _, r := range list {
		if id(r) != rid {
			out = append(out, r)
		}
	}
	return out
}

// msgApprovalFor is the pending approval of a tool call.
func (a *App) msgApprovalFor(toolCallID string) *api.ApprovalRequest {
	if a.msgPend == nil || toolCallID == "" {
		return nil
	}
	canon := msgCanonCallID(toolCallID)
	for i := range a.msgPend.approvals {
		r := &a.msgPend.approvals[i]
		if id := r.ToolCallID(); id == toolCallID || id == canon {
			return r
		}
	}
	return nil
}

// msgDecision is the part's persisted approvalDecision, else the local one.
func (a *App) msgDecision(pt *api.Part) *api.ApprovalResponse {
	if d := msgDecisionOf(pt.Raw); d != nil {
		c := *d
		return &c
	}
	if a.msgPend != nil {
		if d, ok := a.msgPend.optimistic[pt.ToolCallID]; ok {
			return &d
		}
		if d, ok := a.msgPend.optimistic[msgCanonCallID(pt.ToolCallID)]; ok {
			return &d
		}
	}
	return nil
}

// msgApprovalBlock is what follows a tool's content: the approval card
// while it waits, the decision row once decided.
func (a *App) msgApprovalBlock(c *ui.Context, p *theme.Palette, pt *api.Part) {
	a.msgPending()
	if d := a.msgDecision(pt); d != nil {
		a.msgDecisionRow(c, p, d)
		return
	}
	if r := a.msgApprovalFor(pt.ToolCallID); r != nil {
		// space-y-2 after the my-1 tool content: 8px less its 4px margin.
		ui.Column(c.Key("appr")).Margin(3.25, 0, 0, 0).Children(func() { a.msgApprovalCard(c, p, r) })
	}
}

func (a *App) msgDecisionRow(c *ui.Context, p *theme.Palette, d *api.ApprovalResponse) {
	ui.Row(c.Key("decision")).Gap(4.875).Padding(6.5, 8.125).Margin(0, 0, 0, -8.125).AlignItems(ui.Center).Children(func() {
		if d.Action == "deny" || d.Action == "deny_with_reason" {
			ui.Icon(c, msgIcShieldAlert).Size(9.75, 9.75).TextColor(p.Destructive).Shrink(0)
		} else {
			ui.Icon(c, luCheck).Size(9.75, 9.75).TextColor(ui.Hex("#7da991")).Shrink(0)
		}
		ui.Text(c, msgDecisionLabel(d.Action)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		if d.Reason != "" {
			ui.Text(c, "· "+d.Reason).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(.7)).Shrink(1).MinWidth(0)
		}
	})
}

func msgDecisionLabel(action string) string {
	switch action {
	case "allow_always":
		return i18n.T("chat.toolPermission.alwaysAllow", "Always Allow")
	case "allow_once":
		return i18n.T("chat.toolPermission.allowOnce", "Allow Once")
	case "deny_with_reason":
		return i18n.T("chat.toolPermission.denyWithReason", "Deny With Reason")
	case "deny":
		return i18n.T("chat.toolPermission.deny", "Deny")
	}
	return action
}

func (a *App) msgRespondApproval(r *api.ApprovalRequest, resp api.ApprovalResponse) {
	s := a.msgPending()
	if s.responding[r.RequestID] || s.client == nil {
		return
	}
	s.responding[r.RequestID] = true
	rid, tcid, cl := r.RequestID, r.ToolCallID(), s.client
	go func() {
		err := cl.RespondApproval(a.ctx, rid, resp)
		a.update(func() {
			delete(s.responding, rid)
			if err != nil {
				// The card stays to try again; say why nothing happened.
				a.pushToast(toastError, i18n.T("chat.toolPermission.respondFailed", "Couldn't send your decision"), err.Error())
				return
			}
			if tcid != "" {
				s.optimistic[tcid] = resp
			}
			delete(s.reasonOpen, rid)
			delete(s.reason, rid)
			s.approvals = msgDropReq(s.approvals, rid, func(r api.ApprovalRequest) string { return r.RequestID })
			a.ux31Settle(s)
		})
	}()
}

// msgCardBg is `bg-gradient-to-br from-background/96 via-background/92
// to-muted/35` (danger: from-destructive/8.5 via-background/96
// to-background/90), the angle CSS gives "to bottom right" for the box.
func msgCardBg(e ui.Element, p *theme.Palette, danger bool) {
	b := e.LayoutBounds()
	ang := float32(135)
	if b.W > 0 && b.H > 0 {
		ang = 90 + float32(math.Atan2(float64(b.H), float64(b.W))*180/math.Pi)
	}
	stops := []ui.GradientStop{{Color: p.Background.Alpha(.96), At: 0}, {Color: p.Background.Alpha(.92), At: .5}, {Color: p.Muted.Alpha(.35), At: 1}}
	if danger {
		stops = []ui.GradientStop{{Color: p.Destructive.Alpha(.085), At: 0}, {Color: p.Background.Alpha(.96), At: .5}, {Color: p.Background.Alpha(.9), At: 1}}
	}
	e.LinearGradient(ui.LinearGradient{Angle: ang, Oklab: true, Stops: stops})
}

var msgSlate = ui.RGBA(15, 23, 42, 1)

// msgApprovalCard is the approval card (ToolCallBlock's, and
// PendingApprovalCards' ApprovalCard).
func (a *App) msgApprovalCard(c *ui.Context, p *theme.Palette, r *api.ApprovalRequest) {
	s := a.msgPending()
	rid := r.RequestID
	danger := r.Type == "danger"
	busy := s.responding[rid]
	border, tint := p.Border.Alpha(.75), p.Primary
	if danger {
		border, tint = p.Destructive.Alpha(.35), p.Destructive
	}
	card := ui.Column(c.Key("card"+rid)).Radius(radiusXl).Border(1, border).Padding(9.75, 11.375).
		Shadow(0, 2, 6, 0, msgSlate.Alpha(.08)).Shadow(0, 6, 18, 0, msgSlate.Alpha(.06)).InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, .05))
	msgCardBg(card, p, danger)
	card.Children(func() {
		ui.Row(c).Gap(6.5).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Margin(1.625, 0, 0, 0).Size(19.5, 19.5).Shrink(0).Radius(radiusMd).Border(1, tint.Alpha(.3)).
				Background(tint.Alpha(.12)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, msgIcShieldAlert).Size(11.375, 11.375).TextColor(tint)
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, strings.ToUpper(i18n.T("chat.permissionRequest", "Permission Request"))).FontSize(11).LineHeight(15.714 / 11).
					FontWeight(500).LetterSpacing(1.32).TextColor(p.MutedForeground.Alpha(.8))
				title := r.Title
				if title == "" {
					title = i18n.T("chat.toolPermission.toolPermissionRequired", "Tool permission required")
				}
				ui.Text(c, title).FontSize(textSm).LineHeight(1.25).FontWeight(600).TextColor(p.Foreground).Margin(1.625, 0, 0, 0)
				// Why it asks, apart from what it runs (a Bash card that
				// carries the analysis); else the request's own message.
				why := msgApprovalWhyOf(r)
				body := r.Message
				if why != nil {
					body = why.command
					ui.Text(c, why.reason).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground.Alpha(.85)).Margin(4.875, 0, 0, 0).Selectable()
					if why.risk != "" {
						ui.Text(c, why.risk).FontSize(textXs).LineHeight(lhXs).TextColor(msgRiskColor(p, why.level)).Margin(3.25, 0, 0, 0)
					}
				}
				ui.Scroll(c).Margin(6.5, 0, 0, 0).MaxHeight(117).Radius(8.125).Border(1, p.Border.Alpha(.6)).Background(p.Background.Alpha(.45)).Children(func() {
					ui.Text(c, body).Font(theme.FontMono).FontSize(12).LineHeight(1.625).TextColor(p.Foreground.Alpha(.85)).
						Padding(6.5, 8.125).Selectable()
				})
				open := s.reasonOpen[rid]
				if open {
					v := s.reason[rid]
					if v == nil {
						v = new(string)
						s.reason[rid] = v
					}
					ph := i18n.T("chat.denialReasonPlaceholder", "Enter denial reason...")
					in := ui.TextInputBase(c.Key("reason"), v).Placeholder(ph).Label(ph).
						PlaceholderColor(p.MutedForeground.Alpha(.7)).TextColor(p.Foreground).FontSize(textXs).LineHeight(lhXs).
						Margin(6.5, 0, 0, 0).Height(29.25).Radius(8.125).Border(1, tint.Alpha(.3)).Background(p.Background.Alpha(.7)).Padding(0, 9.75)
					if busy {
						in.Disabled(true)
					}
					if in.Focused() {
						// Electron computes this ring-2 as an inset shadow.
						in.InsetShadow(0, 0, 0, 2, tint.Alpha(.3))
					}
					if in.Submitted() && strings.TrimSpace(*v) != "" {
						a.msgRespondApproval(r, api.ApprovalResponse{Action: "deny_with_reason", Reason: strings.TrimSpace(*v)})
					}
				}
				ui.Row(c).Margin(8.125, 0, 0, 0).Gap(6.5).Wrap().Justify(ui.End).Children(func() {
					cancel := r.CancelLabel
					if cancel == "" {
						cancel = i18n.T("chat.toolPermission.deny", "Deny")
					}
					if a.msgApprBtn(c, p, "deny", "deny", cancel, busy).Clicked() {
						a.msgRespondApproval(r, api.ApprovalResponse{Action: "deny"})
					}
					reasonLabel := i18n.T("chat.toolPermission.denyWithReason", "Deny With Reason")
					kind := "reason"
					reasonText := ""
					if v := s.reason[rid]; v != nil {
						reasonText = strings.TrimSpace(*v)
					}
					if open {
						reasonLabel, kind = i18n.T("chat.toolPermission.submitDenyReason", "Submit Deny Reason"), "always"
					}
					if a.msgApprBtn(c, p, "reason", kind, reasonLabel, busy || (open && reasonText == "")).Clicked() {
						if !open {
							s.reasonOpen[rid] = true
						} else if reasonText != "" {
							a.msgRespondApproval(r, api.ApprovalResponse{Action: "deny_with_reason", Reason: reasonText})
						}
					}
					confirm := r.ConfirmLabel
					if confirm == "" {
						confirm = i18n.T("chat.toolPermission.allow", "Allow")
					}
					k := "allow"
					if danger {
						k = "danger"
					}
					if a.msgApprBtn(c, p, "allow", k, confirm, busy).Clicked() {
						a.msgRespondApproval(r, api.ApprovalResponse{Action: "allow_once"})
					}
					if a.msgApprBtn(c, p, "always", "always", msgAlwaysAllowLabel(r), busy).Clicked() {
						a.msgRespondApproval(r, api.ApprovalResponse{Action: "allow_always"})
					}
				})
				a.msgApproveAllLink(c, p, r, busy)
			})
		})
	})
}

// msgApprovalWhy is a Bash card's reason, risk and command, read from the
// analysis the server puts in its metadata (description, riskLevel,
// mightModifyFiles, basis).
type msgApprovalWhy struct {
	reason, risk, level, command string
}

// msgApprovalWhyOf is nil for a card without that analysis (run_script,
// ACP, an older server): those show their message as it is.
func msgApprovalWhyOf(r *api.ApprovalRequest) *msgApprovalWhy {
	if r.Source != "bash" || r.Metadata == nil {
		return nil
	}
	command, _ := r.Metadata["command"].(string)
	basis, _ := r.Metadata["basis"].(string)
	if strings.TrimSpace(command) == "" || basis == "" {
		return nil
	}
	w := &msgApprovalWhy{command: command}
	desc, _ := r.Metadata["description"].(string)
	switch {
	case basis == "model" && strings.TrimSpace(desc) != "":
		w.reason = strings.TrimSpace(desc)
	case basis == "rule":
		w.reason = i18n.T("chat.toolPermission.reasonRule", "Commands like this can delete or overwrite files, change the repository, or install software.")
	default:
		w.reason = i18n.T("chat.toolPermission.reasonUnchecked", "Alma couldn't check this command (no tool model, or the check failed), so it asks first.")
	}
	w.level, _ = r.Metadata["riskLevel"].(string)
	var bits []string
	switch w.level {
	case "low":
		bits = append(bits, i18n.T("chat.toolPermission.riskLow", "Low risk"))
	case "medium":
		bits = append(bits, i18n.T("chat.toolPermission.riskMedium", "Medium risk"))
	case "high":
		bits = append(bits, i18n.T("chat.toolPermission.riskHigh", "High risk"))
	}
	if m, _ := r.Metadata["mightModifyFiles"].(bool); m {
		bits = append(bits, i18n.T("chat.toolPermission.mayModifyFiles", "May modify files"))
	}
	w.risk = strings.Join(bits, " · ")
	return w
}

func msgRiskColor(p *theme.Palette, level string) ui.Color {
	if level == "high" {
		return p.Destructive
	}
	return p.MutedForeground
}

// msgAlwaysAllowLabel says what Always Allow covers: the grant is kept for
// this chat (tool-approval.ts policy keys are thread-scoped), so a long
// task is asked once, not at every step or after a restart.
func msgAlwaysAllowLabel(r *api.ApprovalRequest) string {
	if r.ThreadID == "" {
		return i18n.T("chat.toolPermission.alwaysAllow", "Always Allow")
	}
	return i18n.T("chat.toolPermission.alwaysAllowChat", "Allow in This Chat")
}

// msgApprBtn is one of the card's h-9 rounded-lg px-3 text-sm
// font-semibold buttons. kind: deny, reason (outline), always (primary
// tint), allow (default), danger (destructive).
func (a *App) msgApprBtn(c *ui.Context, p *theme.Palette, key, kind, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c.Key("btn"+key)).Height(29.25).Padding(0, 9.75).Radius(8.125).AlignItems(ui.Center).Justify(ui.Center).Label(label)
	hov := b.Hovered() && !disabled
	var bg, border, fg ui.Color
	outline := kind == "deny" || kind == "reason" || kind == "always"
	switch kind {
	case "deny":
		bg, border, fg = p.Background.Alpha(.55), p.Destructive.Alpha(.35), p.Destructive
		if hov {
			bg, border, fg = p.Destructive.Alpha(.12), p.Destructive.Alpha(.55), p.Foreground
		}
	case "reason":
		bg, border, fg = p.Background.Alpha(.55), p.Border.Alpha(.75), p.Foreground.Alpha(.85)
		if hov {
			bg, fg = p.Muted.Alpha(.65), p.Foreground
		}
	case "always":
		bg, border, fg = p.Primary.Alpha(.12), p.Primary.Alpha(.35), p.Primary
		if hov {
			bg, fg = p.Primary.Alpha(.2), p.Foreground
		}
	case "allow":
		bg, border, fg = p.Primary, p.Primary.Alpha(0), p.PrimaryForeground
		if hov {
			bg = p.Primary.Alpha(.9)
		}
	case "danger":
		bg, border, fg = p.Destructive, p.Destructive.Alpha(0), ui.RGBA(255, 255, 255, 1)
		if hov {
			bg = p.Destructive.Alpha(.9)
		}
	}
	if outline && p.Dark {
		// dark:bg-input/30 dark:border-input dark:text-foreground.
		bg, border, fg = p.Input.Alpha(.3), p.Input, p.Foreground
		if hov {
			bg = p.Input.Alpha(.5)
		}
	}
	sa := float32(1)
	if !outline {
		sa = 1.5
	}
	bw := float32(1)
	if !outline {
		bw = 0 // the default and destructive variants have no border
	}
	// disabled:opacity-50, folded into the colors (a group Opacity here
	// dims the label twice).
	op := float32(1)
	if disabled {
		op = .5
		b.Disabled(true)
	}
	b.Background(fadeColor(b, "bg", bg, hoverDuration).Alpha(op)).Border(bw, fadeColor(b, "bd", border, hoverDuration).Alpha(op)).
		Shadow(0, 1, 3, 0, msgSlate.Alpha(.08*sa*op)).Shadow(0, 3, 8, 0, msgSlate.Alpha((.05*sa+.005*(sa-1)*10)*op)).
		InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, .04*sa*op))
	b.Children(func() {
		ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).FontWeight(600).TextColor(fadeColor(b, "fg", fg, hoverDuration).Alpha(op)).NoWrap()
	})
	return b
}

// msgPendingFooter is PendingApprovalCards: approvals of this thread no
// tool part shows.
func (a *App) msgPendingFooter(c *ui.Context, p *theme.Palette, ts *threadState) {
	s := a.msgPending()
	if len(s.approvals) == 0 || ts.data == nil {
		return
	}
	ids := map[string]bool{}
	for _, m := range ts.data.Messages {
		for _, pt := range m.Message.Parts {
			if pt.ToolCallID != "" {
				ids[pt.ToolCallID] = true
				ids[msgCanonCallID(pt.ToolCallID)] = true
			}
		}
	}
	var list []*api.ApprovalRequest
	for i := range s.approvals {
		r := &s.approvals[i]
		if r.ThreadID != ts.id {
			continue
		}
		if id := r.ToolCallID(); id == "" || !ids[id] {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return
	}
	ui.Column(c.Key("pending-approvals")).Gap(9.75).Padding(0, 39, 13, 19.5+7.75).Children(func() {
		for _, r := range list {
			ui.Column(c.Key(r.RequestID)).MaxWidth(468).MinWidth(300).Children(func() { a.msgApprovalCard(c, p, r) })
		}
	})
}

// ---- AskUserQuestion ----

func msgQAnswered(d *msgQDraft, i int) bool {
	return len(d.sel[i]) > 0 || strings.TrimSpace(d.custom[i]) != ""
}

// msgQAdvance is Enter on an answered question: on to the next one, or,
// on the last, back to one left unanswered, else the answers go. It
// reports whether Enter did anything.
func (a *App) msgQAdvance(q *api.QuestionRequest, d *msgQDraft) bool {
	if a.msgPending().responding[q.RequestID] || !msgQAnswered(d, d.idx) {
		return false
	}
	defer a.update(func() {})
	if d.idx < len(q.Questions)-1 {
		d.idx++
		return true
	}
	for j := range q.Questions {
		if !msgQAnswered(d, j) {
			d.idx = j
			return true
		}
	}
	a.msgRespondQuestion(q, "accept", d)
	return true
}

// msgQCustomEnter is Enter in a question's own-answer field (Discord:
// chasezhang.): text is the field's, as typed so far. Shift+Enter breaks
// the line instead.
func (a *App) msgQCustomEnter(rid string, i int, text string) bool {
	s := a.msgPending()
	d := s.drafts[rid]
	if d == nil || i >= len(d.custom) || d.idx != i {
		return false
	}
	for k := range s.questions {
		q := &s.questions[k]
		if q.RequestID != rid || len(q.Questions) != len(d.custom) {
			continue
		}
		if d.custom[i] != text {
			d.custom[i], d.sel[i] = text, nil
		}
		if !msgQAnswered(d, i) {
			return true // nothing written: Enter adds no empty line either
		}
		if a.msgQAdvance(q, d) && d.idx != i {
			d.focus = true
		}
		return true
	}
	return false
}

func msgQTitle(q api.Question) string {
	if t := strings.TrimSpace(q.Question); t != "" {
		return t
	}
	if t := strings.TrimSpace(q.Header); t != "" {
		return t
	}
	return i18n.T("askUserQuestion.fallbackTitle", "Your input is needed")
}

// msgQuestionCards is PendingUserQuestionCards, pinned above the composer:
// `flex flex-col gap-3 pb-4 pl-3`.
func (a *App) msgQuestionCards(c *ui.Context, p *theme.Palette, ts *threadState) {
	s := a.msgPending()
	var list []*api.QuestionRequest
	for i := range s.questions {
		if q := &s.questions[i]; q.ThreadID == ts.id && len(q.Questions) > 0 {
			list = append(list, q)
		}
	}
	if len(list) == 0 {
		return
	}
	ui.Column(c.Key("pending-questions")).Gap(9.75).Padding(0, 0, 13, 9.75).Children(func() {
		for _, q := range list {
			ui.Row(c.Key(q.RequestID)).Children(func() { a.msgQuestionCard(c, p, q) })
		}
	})
}

func (a *App) msgRespondQuestion(q *api.QuestionRequest, action string, d *msgQDraft) {
	s := a.msgPending()
	if s.responding[q.RequestID] || s.client == nil {
		return
	}
	s.responding[q.RequestID] = true
	delete(s.qErr, q.RequestID)
	answers := make([]api.QuestionAnswer, len(q.Questions))
	for i := range answers {
		answers[i] = api.QuestionAnswer{Selected: []string{}}
		if d != nil {
			answers[i] = api.QuestionAnswer{Selected: append([]string{}, d.sel[i]...), Custom: strings.TrimSpace(d.custom[i])}
		}
	}
	resp := api.QuestionResponse{Action: action}
	if d != nil {
		resp.Answers = answers
	}
	rid, tcid, cl, qs := q.RequestID, q.ToolCallID(), s.client, q.Questions
	go func() {
		err := cl.RespondQuestion(a.ctx, rid, resp)
		a.update(func() {
			delete(s.responding, rid)
			if err != nil {
				s.qErr[rid] = i18n.T("askUserQuestion.responseFailed", "Could not submit your answer. Please reconnect and try again.")
				return
			}
			if tcid != "" {
				s.resolved[tcid] = &msgQResolved{action: action, questions: qs, answers: answers}
			}
			delete(s.drafts, rid)
			s.questions = msgDropReq(s.questions, rid, func(r api.QuestionRequest) string { return r.RequestID })
			a.ux31Settle(s)
		})
	}()
}

// msgQuestionCard is AskUserQuestionCard.
func (a *App) msgQuestionCard(c *ui.Context, p *theme.Palette, q *api.QuestionRequest) {
	s := a.msgPending()
	rid := q.RequestID
	d := s.drafts[rid]
	if d == nil || len(d.sel) != len(q.Questions) {
		d = &msgQDraft{sel: make([][]string, len(q.Questions)), custom: make([]string, len(q.Questions)), thread: q.ThreadID}
		s.drafts[rid] = d
	}
	total := len(q.Questions)
	d.idx = min(max(d.idx, 0), total-1)
	cur := q.Questions[d.idx]
	busy := s.responding[rid]
	isLast := d.idx == total-1
	answered := msgQAnswered(d, d.idx)
	all := true
	for i := range q.Questions {
		all = all && msgQAnswered(d, i)
	}
	card := ui.Column(c.Key("qcard")).Width(468).MinWidth(320).Shrink(1).Radius(13).Border(1, p.Border.Alpha(.7)).Background(p.Card.Alpha(.95)).Padding(11.375).
		Shadow(0, 2, 6, 0, msgSlate.Alpha(.1)).Shadow(0, 10, 28, 0, msgSlate.Alpha(.1)).InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, .05))
	card.Children(func() {
		ui.Row(c).Gap(9.75).AlignItems(ui.Start).Children(func() {
			ui.Text(c, msgQTitle(cur)).FontSize(textSm).LineHeight(1.375).FontWeight(600).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0)
			ui.Row(c).Shrink(0).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if total > 1 {
					ui.Text(c, itoa(d.idx+1)+"/"+itoa(total)).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground.Alpha(.7))
				}
				x := ui.ButtonBase(c.Key("qclose")).Label(i18n.T("common.cancel", "Cancel"))
				fg := p.MutedForeground.Alpha(.6)
				if x.Hovered() {
					fg = p.Foreground
				}
				if busy {
					x.Disabled(true) // disabled:opacity-50: Disabled fades by half
				}
				x.Children(func() { ui.Icon(c, msgIcX).Size(13, 13).TextColor(fadeColor(x, "fg", fg, hoverDuration)) })
				if x.Clicked() {
					a.msgRespondQuestion(q, "cancel", nil)
				}
			})
		})
		if e := s.qErr[rid]; e != "" {
			ui.Text(c, e).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).Margin(6.5, 0, 0, 0)
		}
		ui.Column(c.Key(itoa(d.idx))).Margin(9.75, 0, 0, 0).Gap(4.875).Children(func() {
			for n, o := range cur.Options {
				checked := false
				for _, l := range d.sel[d.idx] {
					checked = checked || l == o.Label
				}
				if a.msgQOption(c, p, o, cur.MultiSelect, checked, busy, n+1).Clicked() && !busy {
					msgQPick(d, cur, o.Label)
				}
			}
			if cur.CustomAllowed() {
				before := d.custom[d.idx]
				// Enter answers and moves on (submits on the last question);
				// Shift+Enter breaks the line. A secret stays on one line.
				var in ui.Element
				i := d.idx
				if cur.IsSecret {
					in = ui.TextInputBase(c.Key("custom"), &d.custom[i]).Password().Height(32.5).Padding(0, 9.75)
				} else {
					in = ui.TextAreaBase(c.Key("custom"), &d.custom[i]).Lines(1, 6).MinHeight(32.5).Padding(7.125, 9.75).
						OnTextKey(func(k ui.TextKey) bool {
							// Enter while an input method composes commits the word.
							return k.Key == ui.KeyEnter && k.Mods == 0 && !k.Composing() && a.msgQCustomEnter(rid, i, k.Text())
						})
				}
				ph := i18n.T("askUserQuestion.customPlaceholder", "Enter a custom answer...")
				in.Placeholder(ph).Label(ph).
					PlaceholderColor(p.MutedForeground.Alpha(.6)).TextColor(p.Foreground).FontSize(textSm).LineHeight(lhSm).
					Margin(1.625, 0, 0, 0).Radius(radiusXl).Border(1, p.Border.Alpha(.6)).Background(p.Background.Alpha(.4))
				if d.focus {
					in.AutoFocus()
					d.focus = false
				}
				if cur.IsSecret && in.Submitted() && !busy {
					a.msgQCustomEnter(rid, i, d.custom[i])
				}
				if busy {
					in.Disabled(true)
				}
				if in.Focused() {
					in.BorderColor(p.Primary.Alpha(.6)).Shadow(0, 0, 0, 2, p.Primary.Alpha(.25))
				}
				if d.custom[d.idx] != before {
					d.sel[d.idx] = nil
				}
			}
		})
		ui.Row(c).Margin(11.375, 0, 0, 0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			if a.msgQNav(c, p, "prev", d.idx > 0 && !busy).Clicked() && d.idx > 0 {
				d.idx--
			}
			if total > 1 {
				ui.Row(c).Gap(4.875).AlignItems(ui.Center).Children(func() {
					for i := range q.Questions {
						dot := ui.ButtonBase(c.Key("dot"+itoa(i))).Padding(4.875, 0).Label(i18n.T("askUserQuestion.goToQuestion", "Go to question {{index}}", "index", i+1))
						hv := dot.Hovered()
						col, w := p.MutedForeground.Alpha(.25), float32(4.875)
						switch {
						case i == d.idx:
							col, w = p.MutedForeground.Alpha(.8), 13
						case msgQAnswered(d, i) && hv:
							col = p.MutedForeground.Alpha(.75)
						case msgQAnswered(d, i):
							col = p.MutedForeground.Alpha(.5)
						case hv:
							col = p.MutedForeground.Alpha(.45)
						}
						dot.Children(func() {
							ui.Column(c).Height(4.875).Width(fadeValue(dot, "w", w, hoverDuration)).Radius(999).Background(fadeColor(dot, "c", col, hoverDuration))
						})
						if dot.Clicked() && !busy {
							d.idx = i
						}
					}
				})
			}
			enabled := !busy && answered && (!isLast || all)
			b := ui.ButtonBase(c.Key("primary")).Gap(3.25).Padding(4.875, 9.75).Radius(8.125).AlignItems(ui.Center)
			bg, fg := p.Muted.Alpha(.6), p.MutedForeground.Alpha(.6)
			if enabled {
				bg, fg = p.Primary, p.PrimaryForeground
				if b.Hovered() {
					bg = p.Primary.Alpha(.9)
				}
			}
			b.Background(fadeColor(b, "bg", bg, hoverDuration))
			fg = fadeColor(b, "fg", fg, hoverDuration)
			label := i18n.T("askUserQuestion.next", "Next")
			if isLast {
				label = i18n.T("askUserQuestion.submit", "Submit")
			}
			b.Label(label).Children(func() {
				if isLast {
					ui.Icon(c, msgIcArrowUp).Size(11.375, 11.375).TextColor(fg)
				}
				ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).FontWeight(600).TextColor(fg)
			})
			if !enabled {
				b.Disabled(true)
			}
			if b.Clicked() && enabled {
				if !isLast {
					d.idx++
				} else {
					a.msgRespondQuestion(q, "accept", d)
				}
			}
		})
	})
}

// msgQNav is the footer's Previous / Next text button (`flex items-center
// gap-1 text-xs font-medium text-muted-foreground`), invisible when off.
func (a *App) msgQNav(c *ui.Context, p *theme.Palette, which string, on bool) ui.Element {
	label := i18n.T("askUserQuestion.previous", "Previous")
	if which == "next" {
		label = i18n.T("askUserQuestion.next", "Next")
	}
	b := ui.ButtonBase(c.Key("nav" + which)).Gap(3.25).AlignItems(ui.Center).Label(label)
	fg := p.MutedForeground
	if b.Hovered() && on {
		fg = p.Foreground
	}
	fg = fadeColor(b, "fg", fg, hoverDuration)
	if !on {
		b.Opacity(0).Disabled(true)
	}
	b.Children(func() {
		if which == "prev" {
			ui.Icon(c, msgIcChevronLeft).Size(11.375, 11.375).TextColor(fg)
		}
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg)
		if which == "next" {
			ui.Icon(c, msgIcChevronRight).Size(11.375, 11.375).TextColor(fg)
		}
	})
	return b
}

// msgQMark is the option's size-4 radio / checkbox.
func msgQMark(c *ui.Context, p *theme.Palette, multi, checked bool, idle ui.Color) {
	r := float32(999)
	if multi {
		r = 5
	}
	m := ui.Column(c).Size(13, 13).Shrink(0).Radius(r).AlignItems(ui.Center).Justify(ui.Center)
	if checked {
		m.Border(1, p.Primary).Background(p.Primary).Children(func() {
			ui.Icon(c, msgIc3Check).Size(9.75, 9.75).TextColor(p.PrimaryForeground)
		})
	} else {
		m.Border(1, idle)
	}
}

// msgQOption is OptionRow.
func (a *App) msgQOption(c *ui.Context, p *theme.Palette, o api.QuestionOption, multi, checked, disabled bool, n int) ui.Element {
	b := ui.ButtonBase(c.Key("opt"+o.Label)).Gap(8.125).Padding(8.125, 9.75).Radius(radiusXl).AlignItems(ui.Center).Label(o.Label)
	hov := b.Hovered() && !disabled
	bg, border := p.Background.Alpha(.4), p.Border.Alpha(.6)
	switch {
	case checked:
		bg, border = p.Primary.Alpha(.1), p.Primary.Alpha(.6)
	case hov:
		bg, border = p.Muted.Alpha(.5), p.Border
	}
	b.Background(fadeColor(b, "bg", bg, hoverDuration)).Border(1, fadeColor(b, "bd", border, hoverDuration))
	if disabled {
		// disabled + opacity-60: 0.6 in all, which Disabled's half would
		// halve again; the caller drops its clicks.
		b.Opacity(.6).Cursor(ui.CursorNotAllowed)
	}
	b.Children(func() {
		msgQMark(c, p, multi, checked, p.MutedForeground.Alpha(.45))
		ui.Text(c, o.Label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground.Alpha(.9)).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
		if o.Description != "" || o.Preview != "" {
			tip := o.Description
			if o.Preview != "" {
				tip = strings.TrimSpace(tip + "\n\n" + o.Preview)
			}
			info := ui.Column(c.Key("info")).Shrink(0).Tooltip(tip)
			fg := p.MutedForeground.Alpha(.6)
			if info.Hovered() {
				fg = p.MutedForeground
			}
			info.Children(func() { ui.Icon(c, msgIcInfo).Size(11.375, 11.375).TextColor(fg) })
		}
		if n >= 1 && n <= 9 { // the digit that picks it from the composer (ux1_keys.go)
			ui.Text(c, itoa(n)).Shrink(0).FontSize(11).LineHeight(1.4).FontFeatures("tnum").Padding(0, 4.875).Radius(4.875).
				Border(1, p.Border.Alpha(.6)).TextColor(p.MutedForeground.Alpha(.7))
		}
	})
	return b
}

// msgQPick picks (or, in a multi-select, toggles) an option of the current
// question.
func msgQPick(d *msgQDraft, cur api.Question, label string) {
	i := d.idx
	if cur.MultiSelect {
		for k, l := range d.sel[i] {
			if l == label {
				d.sel[i] = append(append([]string{}, d.sel[i][:k]...), d.sel[i][k+1:]...)
				d.custom[i] = ""
				return
			}
		}
		d.sel[i] = append(d.sel[i], label)
	} else {
		d.sel[i] = []string{label}
	}
	d.custom[i] = ""
}

// ---- AskUserQuestionResultCard ----

type msgQSummaryRow struct {
	q        api.Question
	selected []string
	custom   string
}

func msgParseQuestions(pt *api.Part) []api.Question {
	var root struct {
		Questions []api.Question `json:"questions"`
		RawInput  *struct {
			Questions []api.Question `json:"questions"`
		} `json:"rawInput"`
	}
	if json.Unmarshal(pt.Input, &root) != nil {
		return nil
	}
	qs := root.Questions
	if len(qs) == 0 && root.RawInput != nil {
		qs = root.RawInput.Questions
	}
	return qs
}

// msgQSummary is the answered summary: the resolved answers, else parsed
// from the tool output `{answers: {question: value}, skipped}`.
func (a *App) msgQSummary(pt *api.Part) (rows []msgQSummaryRow, dismissed, ok bool) {
	var res *msgQResolved
	if a.msgPend != nil {
		res = a.msgPend.resolved[pt.ToolCallID]
		if res == nil {
			res = a.msgPend.resolved[msgCanonCallID(pt.ToolCallID)]
		}
	}
	action := ""
	if res != nil {
		for i, q := range res.questions {
			r := msgQSummaryRow{q: q}
			if i < len(res.answers) {
				if r.custom = strings.TrimSpace(res.answers[i].Custom); r.custom == "" {
					r.selected = res.answers[i].Selected
				}
			}
			rows = append(rows, r)
		}
		action = res.action
	} else {
		qs := msgParseQuestions(pt)
		var out struct {
			Answers map[string]any `json:"answers"`
			Skipped bool           `json:"skipped"`
		}
		if len(qs) == 0 || len(pt.Output) == 0 || json.Unmarshal(pt.Output, &out) != nil || out.Answers == nil {
			return nil, false, false
		}
		has := false
		for _, q := range qs {
			v := ""
			switch t := out.Answers[q.Question].(type) {
			case string:
				v = t
			case []any:
				var ss []string
				for _, x := range t {
					if s, ok := x.(string); ok {
						ss = append(ss, s)
					}
				}
				v = strings.Join(ss, ", ")
			}
			r := msgQSummaryRow{q: q}
			if v != "" {
				parts := []string{v}
				if q.MultiSelect {
					parts = nil
					for _, s := range strings.Split(v, ",") {
						if s = strings.TrimSpace(s); s != "" {
							parts = append(parts, s)
						}
					}
				}
				labels := map[string]bool{}
				for _, o := range q.Options {
					labels[o.Label] = true
				}
				var custom []string
				for _, s := range parts {
					if labels[s] {
						r.selected = append(r.selected, s)
					} else {
						custom = append(custom, s)
					}
				}
				r.custom = strings.Join(custom, ", ")
			}
			has = has || len(r.selected) > 0 || r.custom != ""
			rows = append(rows, r)
		}
		action = "accept"
		if out.Skipped || !has {
			action = "decline"
		}
	}
	skipped := action != "accept"
	if !skipped {
		skipped = true
		for _, r := range rows {
			if len(r.selected) > 0 || r.custom != "" {
				skipped = false
			}
		}
	}
	return rows, skipped, len(rows) > 0
}

// msgAskResultCard is AskUserQuestionResultCard.
func (a *App) msgAskResultCard(c *ui.Context, p *theme.Palette, pt *api.Part) {
	a.msgPending()
	if rows, dismissed, ok := a.msgQSummary(pt); ok {
		a.msgQSummaryCard(c, p, pt.ToolCallID, rows, dismissed)
		return
	}
	qs := msgParseQuestions(pt)
	errored := pt.State == "output-error"
	if errored && len(qs) > 0 {
		rows := make([]msgQSummaryRow, len(qs))
		for i, q := range qs {
			rows[i] = msgQSummaryRow{q: q}
		}
		a.msgQSummaryCard(c, p, pt.ToolCallID, rows, true)
		return
	}
	title := i18n.T("askUserQuestion.fallbackTitle", "Your input is needed")
	if len(qs) > 0 {
		title = msgQTitle(qs[0])
	}
	ui.Column(c.Key("askph")).MaxWidth(468).MinWidth(300).Radius(13).Border(1, p.Border.Alpha(.6)).Background(p.Card.Alpha(.6)).Padding(11.375).Children(func() {
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
			if !errored {
				dot := ui.Column(c).Size(6.5, 6.5).Shrink(0).Radius(999).Background(p.Primary.Alpha(.7))
				dot.Opacity(g5Pulse(dot)) // d4: animate-pulse's curve, cubic-bezier(.4,0,.6,1)
			}
			ui.Text(c, title).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground.Alpha(.8)).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
		})
		sub := i18n.T("askUserQuestion.waiting", "Waiting for your answer…")
		if errored {
			sub = i18n.T("askUserQuestion.dismissed", "Dismissed")
		}
		ui.Text(c, sub).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(.7)).Margin(4.875, 0, 0, 0)
	})
}

// msgQSummaryCard is AskUserQuestionSummaryCard.
func (a *App) msgQSummaryCard(c *ui.Context, p *theme.Palette, key string, rows []msgQSummaryRow, dismissed bool) {
	s := a.msgPending()
	total := len(rows)
	idx := min(max(s.summaryIdx[key], 0), total-1)
	row := rows[idx]
	sel := map[string]bool{}
	for _, l := range row.selected {
		sel[l] = true
	}
	ui.Column(c.Key("asksum")).MaxWidth(468).MinWidth(320).Radius(13).Border(1, p.Border.Alpha(.6)).Background(p.Card.Alpha(.6)).Padding(11.375).Children(func() {
		ui.Row(c).Gap(9.75).AlignItems(ui.Start).Children(func() {
			ui.Text(c, msgQTitle(row.q)).FontSize(textSm).LineHeight(1.375).FontWeight(600).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0)
			ui.Row(c).Shrink(0).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if total > 1 {
					ui.Text(c, itoa(idx+1)+"/"+itoa(total)).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground.Alpha(.7))
				}
				if dismissed {
					ui.Row(c).Gap(3.25).AlignItems(ui.Center).Children(func() {
						fg := p.MutedForeground.Alpha(.8)
						ui.Icon(c, msgIcX).Size(11.375, 11.375).TextColor(fg)
						ui.Text(c, strings.ToUpper(i18n.T("askUserQuestion.dismissed", "Dismissed"))).FontSize(11).LineHeight(15.714 / 11).FontWeight(500).LetterSpacing(1.32).TextColor(fg)
					})
				} else {
					ui.Column(c).Size(13, 13).Radius(999).Background(p.Primary.Alpha(.15)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(c, msgIc3Check).Size(9.75, 9.75).TextColor(p.Primary)
					})
				}
			})
		})
		ui.Column(c.Key(itoa(idx))).Margin(9.75, 0, 0, 0).Gap(4.875).Children(func() {
			for _, o := range row.q.Options {
				ck := sel[o.Label]
				bg, border, fg := p.Background.Alpha(.3), p.Border.Alpha(.5), p.MutedForeground.Alpha(.65)
				wt := 400
				if ck {
					bg, border, fg, wt = p.Primary.Alpha(.1), p.Primary.Alpha(.6), p.Foreground.Alpha(.9), 500
				}
				ui.Row(c.Key("o"+o.Label)).Gap(8.125).Padding(6.5, 9.75).Radius(radiusXl).Border(1, border).Background(bg).AlignItems(ui.Center).Children(func() {
					msgQMark(c, p, row.q.MultiSelect, ck, p.MutedForeground.Alpha(.35))
					ui.Text(c, o.Label).FontSize(textSm).LineHeight(lhSm).FontWeight(wt).TextColor(fg).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
				})
			}
			if row.custom != "" {
				ui.Row(c.Key("custom")).Gap(8.125).Padding(8.125, 9.75).Radius(radiusXl).Border(1, p.Primary.Alpha(.6)).Background(p.Primary.Alpha(.1)).AlignItems(ui.Center).Children(func() {
					msgQMark(c, p, true, true, p.Primary)
					t := row.custom
					if row.q.IsSecret {
						t = "••••••"
					}
					ui.Text(c, t).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground.Alpha(.9)).Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
				})
			}
			if len(row.q.Options) == 0 && row.custom == "" {
				ui.Text(c, "—").FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(.6))
			}
		})
		if total > 1 {
			ui.Row(c).Margin(11.375, 0, 0, 0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				if a.msgQNav(c, p, "prev", idx > 0).Clicked() && idx > 0 {
					s.summaryIdx[key] = idx - 1
				}
				ui.Row(c).Gap(4.875).AlignItems(ui.Center).Children(func() {
					for i := range rows {
						dot := ui.ButtonBase(c.Key("dot"+itoa(i))).Padding(4.875, 0).Label(i18n.T("askUserQuestion.goToQuestion", "Go to question {{index}}", "index", i+1))
						col, w := p.MutedForeground.Alpha(.3), float32(4.875)
						if i == idx {
							col, w = p.MutedForeground.Alpha(.8), 13
						} else if dot.Hovered() {
							col = p.MutedForeground.Alpha(.55)
						}
						dot.Children(func() {
							ui.Column(c).Height(4.875).Width(fadeValue(dot, "w", w, hoverDuration)).Radius(999).Background(fadeColor(dot, "c", col, hoverDuration))
						})
						if dot.Clicked() {
							s.summaryIdx[key] = i
						}
					}
				})
				if a.msgQNav(c, p, "next", idx < total-1).Clicked() && idx < total-1 {
					s.summaryIdx[key] = idx + 1
				}
			})
		}
	})
}

// msgDecisionOf is the approvalDecision persisted in a part's raw JSON,
// decoded once per part (lt_decodememo.go): the raw part holds its whole
// output, and this is asked every frame.
func msgDecisionOf(raw json.RawMessage) *api.ApprovalResponse {
	if len(raw) == 0 || !bytes.Contains(raw, []byte(`"approvalDecision"`)) {
		return nil
	}
	return ltDecodeOnce(raw, "decision", func() *api.ApprovalResponse {
		var v struct {
			D *api.ApprovalResponse `json:"approvalDecision"`
		}
		if json.Unmarshal(raw, &v) != nil || v.D == nil {
			return nil
		}
		switch v.D.Action {
		case "allow_once", "allow_always", "deny", "deny_with_reason":
			v.D.Reason = strings.TrimSpace(v.D.Reason)
			return v.D
		}
		return nil
	})
}

// msgApproveAllLink turns on Settings › General › "Auto-approve all tool
// requests" from the card that asks, and allows this request: the switch
// was there, but people asked at every step never found it (X:
// @qsx08148863). Off again in Settings.
func (a *App) msgApproveAllLink(c *ui.Context, p *theme.Palette, r *api.ApprovalRequest, busy bool) {
	label := i18n.T("chat.toolPermission.allowAllTools", "Run every tool without asking from now on")
	ui.Row(c).Margin(6.5, 0, 0, 0).Justify(ui.End).Children(func() {
		b := ui.ButtonBase(c.Key("approve-all")).Label(label).Padding(1.625, 1.625).Transition(colorFade(150 * time.Millisecond))
		fg := p.MutedForeground.Alpha(.8)
		if b.Hovered() && !busy {
			fg = p.Foreground
		}
		if busy {
			b.Opacity(.6).Cursor(ui.CursorNotAllowed)
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
		})
		if b.Clicked() && !busy {
			a.msgSetAutoApprove()
			a.msgRespondApproval(r, api.ApprovalResponse{Action: "allow_once"})
		}
	})
}

// msgSetAutoApprove writes security.autoApproveToolRequests: here at once,
// and to the server, whose settings_updated brings the Settings window
// along (bpPipSetChat's way).
func (a *App) msgSetAutoApprove() {
	next, _ := deepCopy(a.settingsTree).(map[string]any)
	if next == nil {
		next = map[string]any{}
	}
	sec, _ := next["security"].(map[string]any)
	if sec == nil {
		sec = map[string]any{}
		next["security"] = sec
	}
	sec["autoApproveToolRequests"] = true
	a.settingsTree = next
	c := a.client
	if c == nil {
		return
	}
	go func() {
		if err := c.UpdateSettings(a.ctx, map[string]any{"security": map[string]any{"autoApproveToolRequests": true}}); err != nil {
			a.update(func() { a.showToast(err.Error()) })
		}
	}()
}
