package app

// Each herdr workspace's own logo (GET /api/herdr/workspace-icons): the
// host's Alma finds it in the folder the workspace's panes are in (an app
// icon, a build icon, a logo, a favicon; electron/herdr/project-icon.ts),
// and the Cards look shows it in place of the name's first letter. iOS and
// Android show the same. A card's menu sets an icon of one's own (Change
// icon…), kept by the host's Alma (custom-icons.ts) for every client, and
// Reset icon goes back to the one found.

import (
	"context"
	"encoding/base64"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsIconHost is what is known of one computer's workspace logos.
type hdsIconHost struct {
	byWs    map[string]string // workspace id → data: URL
	custom  map[string]bool   // the ones someone chose (Reset icon)
	canSet  bool              // the host's Alma keeps chosen icons (it lists `custom`)
	at      time.Time         // last asked
	folders string            // the pane folders last asked about
	busy    bool
	off     bool // the host's Alma doesn't have the route
}

// hdsIconEvery: a logo rarely changes; a new folder is asked about at once.
const hdsIconEvery = 5 * time.Minute

// hdsIconFolders is the host's workspace and pane folders, as one string to compare.
func hdsIconFolders(snap herdr.Snapshot) string {
	seen := map[string]bool{}
	var l []string
	for _, ws := range snap.Workspaces {
		if ws.Folder != "" && !seen[ws.Folder] {
			seen[ws.Folder] = true
			l = append(l, ws.Folder)
		}
	}
	for _, p := range snap.Panes {
		if p.Cwd != "" && !seen[p.Cwd] {
			seen[p.Cwd] = true
			l = append(l, p.Cwd)
		}
	}
	sort.Strings(l)
	return strings.Join(l, "\x00")
}

// hdsPollWsIcons asks the selected computer every few minutes, and at once
// when a workspace or pane opens in a folder not asked about yet, while the
// cards show. Called each frame.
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
	folders := hdsIconFolders(sel.State.Snapshot)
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
				custom := map[string]bool{}
				ids, canSet := m["custom"].([]any)
				h.canSet = canSet
				for _, v := range ids {
					if id, ok := v.(string); ok {
						custom[id] = true
					}
				}
				h.byWs, h.custom = next, custom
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

// hdsWsIconExts are the pictures Change icon… offers: what the host's Alma
// can draw (project-icon.ts squareIcon).
var hdsWsIconExts = []string{"png", "jpg", "jpeg", "webp", "svg", "ico"}

// hdsWsIconMenu says whether a workspace's menu offers its icon (the cards
// show one; the host's Alma keeps them), and whether it has one of its own.
func (a *App) hdsWsIconMenu(sel hdsSel, ws *herdr.Workspace) (offer, custom bool) {
	if ws == nil || sel.Host == nil || sel.Store == nil || a.hds.wsStyle != hdsWsCards {
		return false, false
	}
	h := a.hds.wsIcons[sel.Host.ID]
	if h == nil || h.off || !h.canSet {
		return false, false
	}
	return true, h.custom[ws.ID]
}

// hdsPickWsIcon is Change icon…: a picture from disk, sent to the host's
// Alma, which draws it into the card's square and keeps it.
func (a *App) hdsPickWsIcon(sel hdsSel, ws herdr.Workspace) {
	if sel.Host == nil || sel.Store == nil {
		return
	}
	win, hostID, be := a.win, sel.Host.ID, sel.Store.Backend
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Filters: []mygo.FileFilter{
			{Name: "Images", Extensions: hdsWsIconExts},
		}})
		if err != nil || len(paths) == 0 {
			return
		}
		b, err := os.ReadFile(paths[0])
		if err != nil {
			a.hdsFail("herdr.menu.iconFailed", "Couldn't change the icon: {{error}}", err)
			return
		}
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(paths[0])))
		if mt == "" {
			mt = "application/octet-stream"
		}
		a.hdsPutWsIcon(be, hostID, ws.ID, "data:"+mt+";base64,"+base64.StdEncoding.EncodeToString(b))
	}()
}

// hdsResetWsIcon is Reset icon: the logo found in the folder again.
func (a *App) hdsResetWsIcon(sel hdsSel, ws herdr.Workspace) {
	if sel.Host == nil || sel.Store == nil {
		return
	}
	be, hostID := sel.Store.Backend, sel.Host.ID
	go a.hdsPutWsIcon(be, hostID, ws.ID, "")
}

// hdsPutWsIcon sends a workspace's icon ("" for none) and shows the answer
// at once; after a reset the next look brings the found logo back.
func (a *App) hdsPutWsIcon(be *herdr.Backend, hostID, wsID, image string) {
	var v any
	if image != "" {
		v = image
	}
	ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
	defer cancel()
	r, err := be.Put(ctx, "/api/herdr/workspace-icons", map[string]any{"workspace": wsID, "image": v})
	if err == nil && !r.OK {
		msg := "The computer answered with HTTP " + strconv.Itoa(r.Status) + "."
		if m, ok := r.JSON.(map[string]any); ok {
			if e, ok := m["error"].(map[string]any); ok {
				if t, ok := e["message"].(string); ok && t != "" {
					msg = t
				}
			}
		}
		err = &herdr.AgentError{Message: msg}
	}
	if err != nil {
		a.hdsFail("herdr.menu.iconFailed", "Couldn't change the icon: {{error}}", err)
		return
	}
	m, _ := r.JSON.(map[string]any)
	icon, _ := m["icon"].(string)
	a.update(func() {
		h := a.hds.wsIcons[hostID]
		if h == nil {
			return
		}
		if h.byWs == nil {
			h.byWs = map[string]string{}
		}
		if h.custom == nil {
			h.custom = map[string]bool{}
		}
		if icon != "" {
			h.byWs[wsID], h.custom[wsID] = icon, true
			return
		}
		delete(h.byWs, wsID)
		delete(h.custom, wsID)
		h.at = time.Time{} // ask again for the one found
	})
}
