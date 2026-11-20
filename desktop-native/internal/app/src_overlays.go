package app

// The src area's window-level pieces: the citation popover, the reference
// HoverCard, and useOpenReference's message jump and file opening.

import (
	"encoding/json"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// srcOverlays runs once a frame after the messages are built: the chips
// have put their anchors down by then.
func (a *App) srcOverlays(c *ui.Context, p *theme.Palette) {
	s := a.srcS()
	a.srcJumpTick(c)
	a.srcCitePopover(c, p)
	a.srcRefCardTick(c)
	a.srcRefCardPopover(c, p)
	clear(s.rects)
	for k, l := range s.anchors {
		s.rects[k] = l.Bounds()
	}
	clear(s.anchors)
}

// srcJumpTo is the message route (/chat/<id>?message=<mid>): open the
// thread, then scroll to the message (by id or slot) once it has loaded.
func (a *App) srcJumpTo(threadID, messageID string) {
	a.navigate(threadID)
	if messageID == "" {
		return
	}
	a.srcS().jump = &srcJump{thread: threadID, msg: messageID, deadline: time.Now().Add(3 * time.Second)}
}

func (a *App) srcJumpTick(c *ui.Context) {
	s := a.srcS()
	j := s.jump
	if j == nil {
		return
	}
	if time.Now().After(j.deadline) || a.current != j.thread {
		s.jump = nil
		return
	}
	ts := a.states[j.thread]
	if ts != nil && ts.data != nil {
		msgs := ts.data.Messages
		for i := range msgs {
			if msgs[i].ID == j.msg || (msgs[i].SlotID != nil && *msgs[i].SlotID == j.msg) {
				// Chat.tsx: the scroll waits 80ms after the list mounted,
				// then glides (cz_jump.go).
				if j.found.IsZero() {
					j.found = time.Now()
				}
				if wait := 80*time.Millisecond - time.Since(j.found); wait > 0 {
					c.After(wait)
					return
				}
				a.czScrollToRow(ts, i)
				s.jump = nil
				return
			}
		}
	}
	c.After(50 * time.Millisecond)
}

// srcOpenFile is useOpenReference's file branch with the artifact
// workspace: a file of this workspace opens by its relative path, another
// by its absolute one, a directory opens Files. False leaves it to the
// caller (no workspace, or nothing to open).
func (a *App) srcOpenFile(payload json.RawMessage) bool {
	s := a.artS()
	if s.wsID == "" {
		return false
	}
	var pl struct {
		AbsolutePath string `json:"absolutePath"`
		RelativePath string `json:"relativePath"`
		WorkspaceID  string `json:"workspaceId"`
		IsDirectory  bool   `json:"isDirectory"`
	}
	_ = json.Unmarshal(payload, &pl)
	path := pl.AbsolutePath
	if pl.WorkspaceID == s.wsID {
		path = pl.RelativePath
	}
	switch {
	case path != "" && !pl.IsDirectory:
		a.artOpenChatFile(path)
		return true
	case pl.IsDirectory:
		a.artOpen(artTabFiles)
		return true
	}
	return false
}
