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
//
// Each box keeps its own: Up in a chat brings back what was sent in that
// chat, not in whichever chat was last written to; a herdr pane the same.
type inputHistory struct {
	pref   string
	boxes  []*inputHistoryBox // least recently written to first
	loaded bool
	nav    map[string]*inputHistoryNav // by box: a thread, a pane
}

type inputHistoryBox struct {
	Box   string   `json:"box"`
	Items []string `json:"items"` // oldest first
}

type inputHistoryNav struct {
	pos   int    // index into the box's items being shown
	shown string // the text put in the box
}

const (
	inputHistoryMax   = 100 // messages a box keeps
	inputHistoryBoxes = 60  // boxes kept, the ones written to last
)

var (
	// The one global list they were before is left behind under
	// "composer.history" / "herdr.composer.history".
	cmpHistory = &inputHistory{pref: "composer.history.byChat"}
	hdcHistory = &inputHistory{pref: "herdr.composer.history.byPane"}
)

func (h *inputHistory) load() {
	if h.loaded {
		return
	}
	h.loaded = true
	var boxes []*inputHistoryBox
	if artPrefGet(h.pref, &boxes) {
		h.boxes = boxes
	}
}

func (h *inputHistory) find(box string) int {
	for i, b := range h.boxes {
		if b != nil && b.Box == box {
			return i
		}
	}
	return -1
}

// items is box's history, oldest first.
func (h *inputHistory) items(box string) []string {
	h.load()
	if i := h.find(box); i >= 0 {
		return h.boxes[i].Items
	}
	return nil
}

// put makes box the most recently written one with items, and saves.
func (h *inputHistory) put(box string, items []string) {
	if i := h.find(box); i >= 0 {
		h.boxes = append(h.boxes[:i:i], h.boxes[i+1:]...)
	}
	if n := len(items); n > inputHistoryMax {
		items = append([]string(nil), items[n-inputHistoryMax:]...)
	}
	h.boxes = append(h.boxes, &inputHistoryBox{Box: box, Items: items})
	if n := len(h.boxes); n > inputHistoryBoxes {
		h.boxes = append([]*inputHistoryBox(nil), h.boxes[n-inputHistoryBoxes:]...)
	}
	artPrefSet(h.pref, h.boxes)
}

// Add records a message that was sent from box.
func (h *inputHistory) Add(box, text string) {
	h.load()
	delete(h.nav, box)
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	items := h.items(box)
	if n := len(items); n > 0 && items[n-1] == text {
		return
	}
	h.put(box, append(append([]string(nil), items...), text))
}

// Rename hands what was sent from box from to box to: the new chat's
// composer, once its first message has made the thread.
func (h *inputHistory) Rename(from, to string) {
	h.load()
	i := h.find(from)
	if i < 0 || from == to {
		return
	}
	moved := h.boxes[i].Items
	h.boxes = append(h.boxes[:i:i], h.boxes[i+1:]...)
	delete(h.nav, from)
	delete(h.nav, to)
	items := append([]string(nil), h.items(to)...)
	for _, s := range moved {
		if n := len(items); n == 0 || items[n-1] != s {
			items = append(items, s)
		}
	}
	h.put(to, items)
}

// Step answers a plain Up or Down in the box with the text that replaces
// what it holds; ok is false when the key is left to the editor.
func (h *inputHistory) Step(box string, key ui.Key, mods ui.Modifiers, text string, selStart, selEnd int) (string, bool) {
	if mods != 0 || key != ui.KeyUp && key != ui.KeyDown || selStart != selEnd {
		return "", false
	}
	items := h.items(box)
	n := h.nav[box]
	browsing := n != nil && text == n.shown
	if !browsing {
		n = nil
		delete(h.nav, box)
	}
	runes := []rune(text)
	caret := min(max(selStart, 0), len(runes))
	if key == ui.KeyUp {
		if !browsing && text != "" || len(items) == 0 {
			return "", false
		}
		if strings.ContainsRune(string(runes[:caret]), '\n') {
			return "", false
		}
		pos := len(items) - 1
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
	if n.pos+1 >= len(items) {
		delete(h.nav, box)
		return "", true
	}
	return h.show(box, n.pos+1), true
}

func (h *inputHistory) show(box string, pos int) string {
	if h.nav == nil {
		h.nav = map[string]*inputHistoryNav{}
	}
	items := h.items(box)
	pos = min(pos, len(items)-1)
	s := items[pos]
	h.nav[box] = &inputHistoryNav{pos: pos, shown: s}
	return s
}
