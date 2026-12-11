package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// bdHereAt is where the person is: the herdr workspace (by name) and the
// folder of the conversation last shown on that computer, else the open
// chat's project folder on this one. A board follows the project it is
// opened from, so New board starts there and the Boards entry shows that
// project's board (Discord: Sloan).
type bdHereAt struct {
	ws, cwd string
	// host: the other computer a herdr chat in the dock is on ("" for this
	// one), so the dock keeps its board apart (bdDockScope).
	host string
}

func (a *App) bdHere(st *bdState) bdHereAt {
	var h bdHereAt
	if pn := a.hds.held; pn != nil && a.hds.heldHost == st.host {
		h.cwd = pn.Cwd
		if a.hds.reg != nil {
			if s := a.hds.reg.Store(st.host); s != nil {
				for _, w := range s.State().Snapshot.Workspaces {
					if w.ID == pn.WorkspaceID || slices.Contains(w.Also, pn.WorkspaceID) {
						h.ws = w.Label
						break
					}
				}
			}
		}
	}
	if h.ws == "" && h.cwd == "" && st.host == herdr.LocalHostID {
		if id, _ := a.palWorkspace(); id != "" {
			if w := a.sbWorkspace(id); w != nil {
				h.cwd = w.Path
			}
		}
	}
	return h
}

// place is New board's place: the workspace's name, else the folder.
func (h bdHereAt) place() string {
	if h.ws != "" {
		return h.ws
	}
	return h.cwd
}

// bdBoardHere is the board whose place is h: by workspace name, else by
// folder. "" when none is.
func bdBoardHere(boards []bdBoard, h bdHereAt) string {
	if h.ws != "" {
		for _, bd := range boards {
			if bd.Workspace == h.ws {
				return bd.ID
			}
		}
	}
	if cwd := bdCleanDir(h.cwd); cwd != "" {
		for _, bd := range boards {
			if bd.Workspace == "" && bdCleanDir(bd.Cwd) == cwd {
				return bd.ID
			}
		}
	}
	return ""
}

func bdCleanDir(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

// bdProjectDirs is the Alma projects' folders, for the place list.
func (a *App) bdProjectDirs() []string {
	var out []string
	for _, w := range a.sb.workspaces {
		if w.Path == "" || w.IsTemporary || w.IsWorktree || w.RemoteHostID != nil {
			continue
		}
		out = append(out, w.Path)
	}
	return out
}
