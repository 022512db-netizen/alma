package app

// w4_edit.go: Edit restores the message's attachments (Chat.tsx
// handleEditRequest → filePartsToAttachments). The composer shows them as
// chips; the resend sends what the composer then holds, so a removed
// chip is dropped and a new one added.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

var w4DataMediaRe = regexp.MustCompile(`^data:([^;,]+)`)

// w4EditAtts is filePartsToAttachments.
func (a *App) w4EditAtts(m *api.Message) []*cmpAtt {
	var out []*cmpAtt
	for i, pt := range m.Message.Parts {
		if pt.Type != "file" || pt.URL == "" {
			continue
		}
		mt := pt.MediaType
		if mt == "" {
			if s := w4DataMediaRe.FindStringSubmatch(pt.URL); s != nil {
				mt = s[1]
			}
		}
		if mt == "" {
			mt = "application/octet-stream"
		}
		name := pt.Filename
		if name == "" && !strings.HasPrefix(pt.URL, "data:") {
			u := pt.URL
			if j := strings.IndexAny(u, "?#"); j >= 0 {
				u = u[:j]
			}
			segs := strings.FieldsFunc(u, func(r rune) bool { return r == '/' })
			if len(segs) > 0 {
				name = segs[len(segs)-1]
			}
		}
		if name == "" {
			name = "attachment"
		}
		at := &cmpAtt{id: "w4-edit-" + m.ID + "-" + strconv.Itoa(i), name: name, mediaType: mt, dataURL: pt.URL}
		if strings.HasPrefix(mt, "image/") {
			at.thumb = a.msgPic(pt.URL).src // the bubble already loaded it
			// x1_editthumb.go: or fetched now
			a.x1EditThumb(at, pt.URL)
		}
		out = append(out, at)
	}
	return out
}

// w4EditStart puts m's attachments in the composer (none clears it).
func (a *App) w4EditStart(threadID string, m *api.Message) {
	a.cmpInit()
	if atts := a.w4EditAtts(m); len(atts) > 0 {
		a.cmp.atts[threadID] = atts
	} else {
		delete(a.cmp.atts, threadID)
	}
}

// w4EditParts is buildMessageContentParts for the resend: the composer's
// text and attachments, which are then cleared (clearComposerAfterSubmit).
func (a *App) w4EditParts(threadID, text string) []api.Part {
	a.cmpInit()
	parts := cmpParts(text, a.cmp.atts[threadID])
	delete(a.cmp.atts, threadID)
	return parts
}

// w4EditCancel is the banner's cancel: setAttachedFiles([]).
func (a *App) w4EditCancel(threadID string) {
	a.cmpInit()
	delete(a.cmp.atts, threadID)
}
