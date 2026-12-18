package server

// Settings → Notifications → "Mute Lead child threads" (X: @liukaybee).
// A lead runs many children at once and reports each one's stop to its
// lead, so a notification for every child's finished round is noise. The
// relation is read when a notification is decided (leads.json, or a
// chat's metadata.leadParentId), so children attached later are covered
// with nothing written per thread. The top lead is never muted, and only
// the notification is: the child runs and reports as before.
//
// Mirrors electron/lead/notifyMute.ts and desktop-native lead_mute.go.

import (
	"context"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/lead"
	"github.com/yetone/alma/server-go/internal/mobilepush"
)

const (
	// leadMuteKey: settings.ui, on unless set false.
	leadMuteKey = "muteLeadChildNotifications"
	// leadNeedsYouKey: settings.ui, on unless set false. A muted child
	// still notifies when it waits on the user (approval, question, a
	// blocked or failed agent).
	leadNeedsYouKey = "notifyLeadChildNeedsYou"
)

// leadMutePrefs is the two settings, defaults applied.
type leadMutePrefs struct{ Mute, NeedsYou bool }

func leadMutePrefsOf(st *jsonx.Object) leadMutePrefs {
	p := leadMutePrefs{Mute: true, NeedsYou: true}
	if st == nil {
		return p
	}
	ui, ok := jsonx.AsObject(st.Val("ui"))
	if !ok {
		return p
	}
	if v, ok := ui.Val(leadMuteKey).(bool); ok {
		p.Mute = v
	}
	if v, ok := ui.Val(leadNeedsYouKey).(bool); ok {
		p.NeedsYou = v
	}
	return p
}

// muted: a lead child's notification is dropped unless it waits on the
// user and those are kept.
func (p leadMutePrefs) muted(child, needsYou bool) bool {
	return p.Mute && child && !(needsYou && p.NeedsYou)
}

// leadChildPushMuted is mobilepush.Sender.Mute: every phone push (reply,
// question/approval, herdr agent) of a lead child, by the settings above.
// Legion's own pushes speak for the lead and are never muted.
func (s *Server) leadChildPushMuted(ctx context.Context, c mobilepush.Content) bool {
	if c.Kind == "legion" || c.ThreadID == "" {
		return false
	}
	p := s.leadMutePrefs(ctx)
	if !p.Mute {
		return false
	}
	needsYou := mobilepush.Urgent(c)
	if needsYou && p.NeedsYou {
		return false
	}
	return p.muted(s.isLeadChildRef(ctx, c.ThreadID), needsYou)
}

func (s *Server) leadMutePrefs(ctx context.Context) leadMutePrefs {
	if s.Settings == nil {
		return leadMutePrefsOf(nil)
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return leadMutePrefsOf(nil)
	}
	return leadMutePrefsOf(st)
}

// isLeadChildRef: id is a push's thread id, an Alma chat's or
// "herdr:<pane>" for a terminal agent on this computer.
func (s *Server) isLeadChildRef(ctx context.Context, id string) bool {
	if strings.HasPrefix(id, "herdr:") {
		if s.leads != nil {
			return s.leads.IsChild(id)
		}
		return lead.IsChildInFile(s.leadsFile(), id)
	}
	if s.leads == nil && lead.IsChildInFile(s.leadsFile(), lead.AlmaRef(id)) {
		return true
	}
	return s.isLeadChildThread(ctx, s.DB(), id)
}
