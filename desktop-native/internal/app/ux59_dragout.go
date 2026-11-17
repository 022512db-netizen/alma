package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// File cards dragged out as the real file (T3Code #37768): a sent file's
// card in a message, a path the user attached or a gallery-cached
// attachment, drags into Finder or Explorer (or any app taking files) as
// that file, copied, never moved. Only a file on this computer drags: a
// remote Alma's paths are another machine's, and a gone file offers
// nothing. A press that does not move stays a click (preview/open).

// ux59Local reports whether paths the backend names are this computer's.
func (a *App) ux59Local() bool {
	return !a.rcRemote() && (a.client == nil || !a.client.Remote)
}

// ux59Draggable reports whether path can be dragged out: absolute, a
// file (not a folder) that is there, on this computer.
func (a *App) ux59Draggable(path string) bool {
	return path != "" && filepath.IsAbs(path) && a.ux59Local() && ux24PathSize(path) >= 0
}

// ux59DragFile makes card a native drag source of path.
func (a *App) ux59DragFile(card ui.Element, path string) {
	if !a.ux59Draggable(path) {
		return
	}
	card.DragDataFrom(func() transfer.Data {
		a.ux59.last = path
		d, err := transfer.FileData(path)
		if err != nil {
			return transfer.Data{}
		}
		return d
	}, transfer.DragOptions{Operations: transfer.Copy})
}

// ux59State holds gallery attachments' resolved paths, each asked for
// once (a miss stays unknown, and its card simply does not drag).
type ux59State struct {
	paths map[string]string
	asked map[string]bool
	last  string // the file the latest drag out carried
}

// ux59DragAttachment makes a gallery-cache file card drag its cached
// file; the path is asked for the first time the card is hovered, so the
// drag that follows has it.
func (a *App) ux59DragAttachment(card ui.Element, u string) {
	if !a.ux59Local() || a.client == nil {
		return
	}
	s := &a.ux59
	if s.paths == nil {
		s.paths, s.asked = map[string]string{}, map[string]bool{}
	}
	if p := s.paths[u]; p != "" {
		a.ux59DragFile(card, p)
		return
	}
	if !card.Hovered() || s.asked[u] {
		return
	}
	s.asked[u] = true
	cl := a.client
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		abs, err := cl.SrcResolveAttachmentPath(ctx, u)
		a.update(func() {
			if err == nil && abs != "" {
				s.paths[u] = abs
			}
		})
	}()
}
