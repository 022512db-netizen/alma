package app

// Marking up a chat image (origin lib/herdr/annotate.ts and the lightbox's
// annotate mode): the lightbox draws the marks; what comes out goes back
// to the chat's composer as an attachment, with words for each mark,
// instead of to an Alma thread.

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

var (
	// hdcLbChats names the chat (host:pane) an image in the lightbox came
	// from, by its URL; hdcLbReplace the attachment the result replaces.
	hdcLbChats   = map[string]string{}
	hdcLbReplace = map[string]string{}
)

// hdcAnnotationDraft is annotationDraft: the header and a line per labelled
// mark, then the note.
func hdcAnnotationDraft(header string, regions []gwRegion, note string) string {
	var lines []string
	for _, r := range regions {
		if l := strings.TrimSpace(r.label); l != "" {
			lines = append(lines, gwCircled(r.index)+" "+l)
		}
	}
	var parts []string
	if len(lines) > 0 {
		parts = append(parts, header+"\n"+strings.Join(lines, "\n"))
	}
	if n := strings.TrimSpace(note); n != "" {
		parts = append(parts, n)
	}
	return strings.Join(parts, "\n\n")
}

// hdcLbChat reports whether the lightbox's image is a herdr chat's, which
// can be marked up though it belongs to no thread.
func (a *App) hdcLbChat(cur *api.GwImage) bool {
	if cur == nil {
		return false
	}
	key := hdcLbChats[cur.URL]
	return key != "" && a.hdcSt().panes[key] != nil
}

// hdcLbAnnotated takes the lightbox's marked-up image for a herdr chat: it
// is flattened, the lightbox closes, and the composer uploads it with the
// words appended to its text. false: not a chat's image.
func (a *App) hdcLbAnnotated(lb *gwLb, cur *api.GwImage, pic *gwPic) bool {
	if !a.hdcLbChat(cur) {
		return false
	}
	an := lb.anno
	if an == nil || pic == nil || pic.data == nil || an.applying {
		return true
	}
	s := a.hdcSt()
	u := cur.URL
	key := hdcLbChats[u]
	replace := hdcLbReplace[u]
	an.applying, an.err = true, ""
	regions := make([]gwRegion, len(an.regions))
	for i, r := range an.regions {
		regions[i] = *r
		regions[i].pts = append([][2]float32(nil), r.pts...)
	}
	snap := *an
	note := an.note
	data := pic.data
	go func() {
		out, err := gwFlatten(data, &snap, regions)
		a.update(func() {
			if err != nil {
				if lb.anno == an {
					an.applying, an.err = false, err.Error()
				}
				return
			}
			ps := s.panes[key]
			if ps == nil || ps.sel == nil {
				a.gwCloseLightbox()
				return
			}
			d := s.draft(key)
			d.err = ""
			a.hdcUpload(ps, d, hdcFile{data: out, mime: "image/png", size: int64(len(out))}, "", true, replace)
			draft := hdcAnnotationDraft(i18n.T("herdr.annotate.header", "Marks on the image (numbers match the regions):"), regions, note)
			if draft != "" {
				if strings.TrimSpace(d.text) != "" {
					d.text = strings.TrimRight(d.text, " \t\r\n") + "\n\n" + draft
				} else {
					d.text = draft
				}
			}
			d.caret, d.focus = len([]rune(d.text)), true
			delete(hdcLbReplace, u)
			a.gwCloseLightbox()
			if a.win != nil {
				a.win.Focus()
			}
		})
	}()
	return true
}
