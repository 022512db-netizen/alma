package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// inputHistory is a shell's history for a message box: Up on an empty box
// brings back the last message sent, Up again the one before, Down walks
// back towards the newest and then to the empty box. It only takes the
// keys while the box is empty or still shows the message it brought back,
// so Up and Down move the caret in anything being written, and only from
// the first line (Up) or the last line (Down), so a multi-line message
// brought back can still be walked through line by line.
type inputHistory struct {
	pref   string
	items  []string // oldest first
	loaded bool
	nav    map[string]*inputHistoryNav // by box: a thread, a pane
}

type inputHistoryNav struct {
	pos   int    // index into items being shown
	shown string // the text put in the box
}

const inputHistoryMax = 200

var (
	cmpHistory = &inputHistory{pref: "composer.history"}
	hdcHistory = &inputHistory{pref: "herdr.composer.history"}
)

func (h *inputHistory) load() {
	if h.loaded {
		return
	}
	h.loaded = true
	var items []string
	if artPrefGet(h.pref, &items) {
		h.items = items
	}
}

// Add records a message that was sent.
func (h *inputHistory) Add(box, text string) {
	h.load()
	delete(h.nav, box)
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if n := len(h.items); n > 0 && h.items[n-1] == text {
		return
	}
	h.items = append(h.items, text)
	if n := len(h.items); n > inputHistoryMax {
		h.items = append([]string(nil), h.items[n-inputHistoryMax:]...)
	}
	artPrefSet(h.pref, h.items)
}

// Step answers a plain Up or Down in the box with the text that replaces
// what it holds; ok is false when the key is left to the editor.
func (h *inputHistory) Step(box string, key ui.Key, mods ui.Modifiers, text string, selStart, selEnd int) (string, bool) {
	if mods != 0 || key != ui.KeyUp && key != ui.KeyDown || selStart != selEnd {
		return "", false
	}
	h.load()
	n := h.nav[box]
	browsing := n != nil && text == n.shown
	if !browsing {
		n = nil
		delete(h.nav, box)
	}
	runes := []rune(text)
	caret := min(max(selStart, 0), len(runes))
	if key == ui.KeyUp {
		if !browsing && text != "" || len(h.items) == 0 {
			return "", false
		}
		if strings.ContainsRune(string(runes[:caret]), '\n') {
			return "", false
		}
		pos := len(h.items) - 1
		if browsing {
			if n.pos == 0 {
				return text, true // the oldest: stay
			}
			pos = n.pos - 1
		}
		return h.show(box, pos), true
	}
	if !browsing || strings.ContainsRune(string(runes[caret:]), '\n') {
		return "", false
	}
	if n.pos+1 >= len(h.items) {
		delete(h.nav, box)
		return "", true
	}
	return h.show(box, n.pos+1), true
}

func (h *inputHistory) show(box string, pos int) string {
	if h.nav == nil {
		h.nav = map[string]*inputHistoryNav{}
	}
	s := h.items[pos]
	h.nav[box] = &inputHistoryNav{pos: pos, shown: s}
	return s
}
