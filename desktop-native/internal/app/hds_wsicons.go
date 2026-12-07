package app

// Each herdr workspace's own logo (GET /api/herdr/workspace-icons): the
// host's Alma finds it in the folder the workspace's panes are in (an app
// icon, a build icon, a logo, a favicon; electron/herdr/project-icon.ts),
// and the Cards look shows it in place of the name's first letter. iOS and
// Android show the same.

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// hdsIconHost is what is known of one computer's workspace logos.
type hdsIconHost struct {
	byWs    map[string]string // workspace id → data: URL
	at      time.Time         // last asked
	folders string            // the pane folders last asked about
	busy    bool
	off     bool // the host's Alma doesn't have the route
}

// hdsIconEvery: a logo rarely changes; a new folder is asked about at once.
const hdsIconEvery = 5 * time.Minute

// hdsPollWsIcons asks the selected computer every few minutes, and at once
// when a pane opens in a folder not asked about yet, while the cards show.
// Called each frame.
func (a *App) hdsPollWsIcons(sel hdsSel) {
	if a.hds.wsStyle != hdsWsCards || sel.Host == nil || sel.Store == nil || !sel.State.Connected || !sel.State.HerdrOnline {
		return
	}
	s := &a.hds
	if s.wsIcons == nil {
		s.wsIcons = map[string]*hdsIconHost{}
	}
	h := s.wsIcons[sel.Host.ID]
	if h == nil {
		h = &hdsIconHost{}
		s.wsIcons[sel.Host.ID] = h
	}
	folders := hdsPRFolders(sel.State.Snapshot) // hds_prs.go
	if h.busy || h.off || (time.Since(h.at) < hdsIconEvery && !hdsPRNewFolder(h.folders, folders)) {
		return
	}
	h.busy, h.at, h.folders = true, time.Now(), folders
	be := sel.Store.Backend
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
		defer cancel()
		r, err := be.Get(ctx, "/api/herdr/workspace-icons")
		a.update(func() {
			h.busy = false
			switch {
			case err != nil:
			case r.Status == 404 || (r.OK && r.JSON == nil):
				h.off = true // an older Alma
			case r.OK:
				m, _ := r.JSON.(map[string]any)
				raw, _ := m["icons"].(map[string]any)
				next := map[string]string{}
				for ws, v := range raw {
					if u, ok := v.(string); ok && u != "" {
						next[ws] = u
					}
				}
				h.byWs = next
			}
		})
	}()
}

// hdsWsIcon is a space's logo, nil for none: its own workspace's, else one
// folded into it (same name, another id).
func (a *App) hdsWsIcon(sel hdsSel, id string) ui.ImageSource {
	if sel.Host == nil || id == "" {
		return nil
	}
	h := a.hds.wsIcons[sel.Host.ID]
	if h == nil || len(h.byWs) == 0 {
		return nil
	}
	u := h.byWs[id]
	if u == "" {
		for _, pn := range sel.State.Snapshot.Panes {
			if w := sel.State.Snapshot.SpaceOf(pn.WorkspaceID); w != nil && w.ID == id && h.byWs[pn.WorkspaceID] != "" {
				u = h.byWs[pn.WorkspaceID]
				break
			}
		}
	}
	if u == "" {
		return nil
	}
	img, _ := pjDataImage(u) // pj_identity.go: decoded once per URL
	return img
}
