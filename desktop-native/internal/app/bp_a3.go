package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// bpTabTip is a tab's title attribute: "env · Opened by agent · url".
func (a *App) bpTabTip(t *bpTab, label string) string {
	tip := ""
	if e, ok := a.bpEnvByID(t.envID); ok {
		tip = e.Name + " · "
	}
	if t.origin == "agent" {
		tip += i18n.T("artifactsUi.openedByAgent", "Opened by agent") + " · "
	}
	if t.url != "" {
		return tip + t.url
	}
	return tip + label
}

// bpPopupURLOK is the window-open handler's filter: only http, https and
// file pages open a tab (main.ts setWindowOpenHandler).
func bpPopupURLOK(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "file://")
}

// bpA3AgentReveal is ArtifactSidebar's agent-tab effect: a dock already
// open on this workspace but on another tab switches to the Browser; a
// closed dock stays closed while auto-PiP is enabled (the PiP shows the
// tab), and opens on the Browser tab inside the main window when auto-PiP
// is disabled so browser calls open in a normal Stage-Manager-grouped
// window instead of disappearing or popping a floating PiP (Discord: cheng).
func (a *App) bpA3AgentReveal(wsID string) {
	s := a.artS()
	if s.open {
		if s.tab == artTabPreview {
			return
		}
		if wsID != "" {
			if s.wsID != wsID {
				return
			}
		} else if s.wsID != "" || a.bpPipAutoShow() {
			return
		}
		a.artSetTab(artTabPreview)
		return
	}
	if a.bpPipAutoShow() {
		return
	}
	own := a.artOwner()
	if own == "" {
		return
	}
	if wsID != "" {
		if s.wsID != wsID || (s.threadID != "" && s.threadID != own) {
			return
		}
	} else if s.wsID != "" {
		return
	}
	a.artOpen(artTabPreview)
}
