package app

// Inline artifacts as ChatMessageCard.tsx parses them: over the message's
// whole text (its text parts joined by "\n"), not one part at a time, so
// an artifact whose fence opens in one text part and closes in a later one
// (a tool call between them) is still one artifact. When the message has
// artifacts, the cleaned text stands at the first text part and the other
// text parts draw nothing, as groupedParts does with cleanedTextParts.

import (
	"regexp"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

type x1ArtCache struct {
	full     string
	stream   bool
	arts     []msgArtifact
	text     string
	streamID string
	first    int
}

var x1ArtCaches = map[*App]map[string]*x1ArtCache{}

var (
	x1ArtHrBefore = regexp.MustCompile(`\n---\n+(<!--artifact:[a-zA-Z0-9-]+-->)`)
	x1ArtHrAfter  = regexp.MustCompile(`(<!--artifact:[a-zA-Z0-9-]+-->)\n+---\n`)
	x1ArtBlank3   = regexp.MustCompile(`\n{3,}`)
)

// x1ArtWhole parses message m's whole text for text part idx. ok false:
// the message has no artifacts, and part idx draws as before. Otherwise
// draw is false for every text part but the first, which draws text with
// arts (stream: the message's text still streams).
func (a *App) x1ArtWhole(m *api.Message, idx int, live bool) (arts []msgArtifact, text string, draw, stream, ok bool) {
	parts := m.Message.Parts
	var b strings.Builder
	first, n, streaming := -1, 0, false
	for i := range parts {
		if parts[i].Type != "text" {
			continue
		}
		if first < 0 {
			first = i
		}
		if n > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(msgStripToolLines(parts[i].Text))
		n++
		if live && parts[i].State != "done" {
			streaming = true
		}
	}
	full := b.String()
	if first < 0 || !(strings.Contains(full, msgFence3) || strings.Contains(full, "<artifact")) {
		return nil, "", false, false, false
	}
	cs := x1ArtCaches[a]
	if cs == nil {
		cs = map[string]*x1ArtCache{}
		x1ArtCaches[a] = cs
	}
	e := cs[m.ID]
	if e == nil || e.full != full || e.stream != streaming {
		if len(cs) > 256 {
			clear(cs)
		}
		e = &x1ArtCache{full: full, stream: streaming, first: first}
		e.arts, e.text = msgParseArtifacts(full, m.ID)
		if streaming {
			t, rest, ok := apStreamTail(e.text, m.ID, len(e.arts))
			e.text = rest
			if ok {
				e.arts = append(e.arts, t)
				e.streamID = t.id
			}
		}
		if len(e.arts) > 0 {
			e.text = x1ArtBlank3.ReplaceAllString(x1ArtHrAfter.ReplaceAllString(x1ArtHrBefore.ReplaceAllString(e.text, "\n$1"), "$1\n"), "\n\n")
			e.text = strings.TrimSpace(e.text)
		}
		cs[m.ID] = e
	}
	if len(e.arts) == 0 {
		return nil, "", false, false, false
	}
	if idx != e.first {
		return nil, "", false, false, true
	}
	a.apAddArtifacts(e.arts, e.streamID, m.ID)
	return e.arts, e.text, true, streaming, true
}
