package app

// FileExplorer's "Add as reference": the file goes on the scratch
// references board (useAddScratchReference), with the toast's
// "Add to this message" action.

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// apEncodeSegment is references/core encodeSegment.
func apEncodeSegment(s string) string {
	e := strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
	// encodeURIComponent leaves -_.!~*'() alone; QueryEscape escapes ~ too.
	e = strings.ReplaceAll(e, "%7E", "~")
	var b strings.Builder
	for _, r := range e {
		switch r {
		case '(', ')', '!', '\'', '*':
			fmt.Fprintf(&b, "%%%X", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// apFileURI is formatFileUri.
func apFileURI(wsID, rel string) string {
	var segs []string
	for _, s := range strings.Split(rel, "/") {
		if s != "" {
			segs = append(segs, apEncodeSegment(s))
		}
	}
	return "alma://file/" + apEncodeSegment(wsID) + "/" + strings.Join(segs, "/")
}

func (a *App) apAddFileScratch(s *artState, n *api.ArtFileNode) {
	if s.wsID == "" || a.client == nil {
		return
	}
	cl, ctx, thread, ws := a.client, a.ctx, a.current, s.wsID
	label, uri := n.Name, apFileURI(s.wsID, n.Path)
	go func() {
		it, err := cl.PjCreateScratch(ctx, "file", label, api.PjScratchPayload{FileURI: uri}, thread, ws)
		a.update(func() {
			if err != nil {
				a.showError(err.Error())
				return
			}
			a.mxScratchAdded(it)
		})
	}()
}
