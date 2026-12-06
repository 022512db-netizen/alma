package app

// Search through what the chats said (iOS AgentsModel.searchChats): once
// typing pauses, the list's search also asks the computer which chats'
// own words hold every word typed. Chats found only that way come after
// the ones found by name, and a found chat shows the words around the
// match in place of its subtitle, the query's words picked out. An older
// computer answers 404: no hits, only the names.

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsHitsDelay is how long typing pauses before the computer is asked.
const hdsHitsDelay = 300 * time.Millisecond

type hdsHits struct {
	want   string // host and query asked for last
	seq    int
	byPane map[string]string // pane → snippet, for got
	got    string
}

// hdsSnip is the snippet hdsRow shows in place of its subtitle, and the
// query it marks.
type hdsSnip struct {
	text, q string
}

// hdsContentHits is pane → snippet for q on the selected computer, asked
// once typing pauses; the last answer stands until the next comes.
func (a *App) hdsContentHits(sel hdsSel, q string) map[string]string {
	h := &a.hds.hits
	if sel.Store == nil || sel.Host == nil || len([]rune(q)) < 2 {
		h.want, h.got, h.byPane = "", "", nil
		h.seq++
		return nil
	}
	key := sel.Host.ID + "\x00" + q
	if h.want != key {
		h.want = key
		h.seq++
		seq, be := h.seq, sel.Store.Backend
		time.AfterFunc(hdsHitsDelay, func() {
			a.update(func() {
				if h.seq != seq {
					return
				}
				go func() {
					out := hdsAskHits(a.ctx, be, q)
					a.update(func() {
						if h.seq == seq {
							h.byPane, h.got = out, key
						}
					})
				}()
			})
		})
	}
	if h.got != "" && !strings.HasPrefix(h.got, sel.Host.ID+"\x00") {
		return nil
	}
	return h.byPane
}

// hdsContentSearching reports whether a content search for q on sel's host is
// still debouncing or in flight — preventing a vacuous "No matching chats"
// empty state before the computer has answered.
func (a *App) hdsContentSearching(sel hdsSel, q string) bool {
	if sel.Store == nil || sel.Host == nil || len([]rune(q)) < 2 {
		return false
	}
	key := sel.Host.ID + "\x00" + q
	h := &a.hds.hits
	return h.want == key && h.got != key
}

// hdsAskHits is GET /api/herdr/search: empty when the computer is too old
// to search the chats, or doesn't answer.
func hdsAskHits(ctx context.Context, be *herdr.Backend, q string) map[string]string {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out := map[string]string{}
	r, err := be.Get(ctx, "/api/herdr/search?"+url.Values{"q": {q}}.Encode())
	if err != nil || !r.OK {
		return out
	}
	m, _ := r.JSON.(map[string]any)
	hits, _ := m["hits"].([]any)
	for _, x := range hits {
		hm, _ := x.(map[string]any)
		pane, _ := hm["pane"].(string)
		snip, _ := hm["snippet"].(string)
		if pane != "" && snip != "" {
			if _, ok := out[pane]; !ok {
				out[pane] = snip
			}
		}
	}
	return out
}

// hdsWithHits is the search's rows: those found by name, each with its
// snippet when its chat said the words too, then the chats found only by
// what they said, in the list's order. snips is by row id.
func hdsWithHits(snap herdr.Snapshot, scope, byName []herdr.Conversation, hits map[string]string) ([]herdr.Conversation, map[string]string) {
	if len(hits) == 0 {
		return byName, nil
	}
	// A hit on a pane the list has as a row is that row's; one on another
	// pane (a shell beside the agent) is its tab's first row's.
	snips := map[string]string{}
	rowOfPane := map[string]bool{}
	for _, cv := range scope {
		rowOfPane[cv.Pane.ID] = true
		if s, ok := hits[cv.Pane.ID]; ok {
			snips[cv.RowID()] = s
		}
	}
	tabSnip := map[string]string{}
	for _, p := range snap.Panes { // the snapshot's order, not the map's
		if s, ok := hits[p.ID]; ok && !rowOfPane[p.ID] {
			if _, had := tabSnip[p.TabID]; !had {
				tabSnip[p.TabID] = s
			}
		}
	}
	tabDone := map[string]bool{}
	for _, cv := range scope {
		if _, ok := snips[cv.RowID()]; ok {
			tabDone[cv.Tab.ID] = true
		}
	}
	for _, cv := range scope {
		if s, ok := tabSnip[cv.Tab.ID]; ok && !tabDone[cv.Tab.ID] {
			snips[cv.RowID()] = s
			tabDone[cv.Tab.ID] = true
		}
	}
	out := append([]herdr.Conversation(nil), byName...)
	seen := map[string]bool{}
	for _, cv := range byName {
		seen[cv.RowID()] = true
	}
	for _, cv := range scope {
		if _, ok := snips[cv.RowID()]; ok && !seen[cv.RowID()] {
			seen[cv.RowID()] = true
			out = append(out, cv)
		}
	}
	return out, snips
}

// hdsSnippetText is a search hit's words, two lines at most, the query's
// words in bold and the primary colour.
func hdsSnippetText(c *ui.Context, p *theme.Palette, sn hdsSnip) ui.Element {
	marks := hdsSnippetSpans(sn.text, sn.q)
	spans := make([]ui.Span, 0, len(marks))
	for _, m := range marks {
		sp := ui.Span{Text: m.Text, Size: 11.5, Color: p.Foreground.Alpha(0.45)}
		if m.On {
			sp.Weight, sp.Color = 700, p.Primary
		}
		spans = append(spans, sp)
	}
	return ui.RichText(c, spans...).FontSize(11.5).LineHeight(15.0 / 11.5).TextAlign(ui.Start).MaxLines(2).Ellipsis("…")
}
