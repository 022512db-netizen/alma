package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The project card's run-config <select>s (pjSelect) take the keys a
// native <select> takes in Chromium on macOS:
//
//   - closed and focused: Up / Down / Space open the menu on the current
//     option; typing selects the option whose label starts with what was
//     typed (type-ahead) without opening it;
//   - open: Up / Down move the highlight (Home / End to the ends), typing
//     moves it by type-ahead, Enter / Space choose it, Escape closes (the
//     popover's own). The pointer moving over a row highlights that row.
//
// Type-ahead is Chromium's TypeAhead: keys within 1s build one prefix; the
// same character pressed again cycles through the options starting with
// it, from the one after the current.

type dnSel struct {
	buf      string
	at       time.Time
	kbd      bool // the highlight was last moved by a key
	reveal   bool // scroll the highlighted row into view once
	focused  bool // the list took the focus as it opened
	lastOpen bool
}

var dnSels = map[*pjPicker]*dnSel{}

func dnSelOf(pk *pjPicker) *dnSel {
	s := dnSels[pk]
	if s == nil {
		s = &dnSel{}
		dnSels[pk] = s
	}
	return s
}

// dnSelChoices lists the selectable options' indexes in opts.
func dnSelChoices(opts []pjListOpt) []int {
	var out []int
	for i, o := range opts {
		if !o.header {
			out = append(out, i)
		}
	}
	return out
}

// typeAhead returns the choice (an index into choices) that typing text
// selects, starting from cur, or -1.
func (s *dnSel) typeAhead(text string, opts []pjListOpt, choices []int, cur int) int {
	now := time.Now()
	if now.Sub(s.at) > time.Second {
		s.buf = ""
	}
	s.at = now
	s.buf += strings.ToLower(text)
	n := len(choices)
	if n == 0 {
		return -1
	}
	prefix, start := s.buf, cur
	if r := []rune(s.buf); len(r) > 1 && strings.Count(s.buf, string(r[0])) == len(r) {
		prefix = string(r[0]) // "aaa": cycle the a's
	}
	if len([]rune(s.buf)) == 1 || prefix != s.buf {
		start = cur + 1
	}
	for k := 0; k < n; k++ {
		i := ((start+k)%n + n) % n
		if strings.HasPrefix(strings.ToLower(opts[choices[i]].text()), prefix) {
			return i
		}
	}
	return -1
}

func dnSelCurrent(opts []pjListOpt, choices []int, value string) int {
	for i, oi := range choices {
		if opts[oi].value == value {
			return i
		}
	}
	return 0
}

// dnSelTrigKeys gives the closed select's trigger its keys.
func dnSelTrigKeys(trig ui.Element, pk *pjPicker, opts []pjListOpt, value string, onChange func(string)) {
	s := dnSelOf(pk)
	if pk.open && !s.lastOpen { // opened (click or key): on the current option
		pk.hi = dnSelCurrent(opts, dnSelChoices(opts), value)
		s.focused, s.kbd, s.reveal = false, false, true
	}
	s.lastOpen = pk.open
	trig.HandleInput(func(ev ui.InputEvent) bool {
		if pk.open || ev.Mods&(ui.Ctrl|ui.Super|ui.Alt) != 0 {
			return false
		}
		switch ev.Kind {
		case ui.InputKeyDown:
			switch ev.Key {
			case ui.KeyUp, ui.KeyDown, ui.KeySpace:
				pk.toggle()
				return true
			}
		case ui.InputText:
			if strings.TrimSpace(ev.Text) == "" {
				return false
			}
			ch := dnSelChoices(opts)
			if i := s.typeAhead(ev.Text, opts, ch, dnSelCurrent(opts, ch, value)); i >= 0 && opts[ch[i]].value != value {
				onChange(opts[ch[i]].value)
			}
			return true
		}
		return false
	})
}

// dnSelListKeys gives the open list its keys; it takes the focus once.
func dnSelListKeys(list ui.Element, pk *pjPicker, opts []pjListOpt, onChange func(string)) ui.Element {
	s := dnSelOf(pk)
	list.Focusable().FocusRing(false)
	if !s.focused {
		s.focused = true
		list.Focus()
	}
	ch := dnSelChoices(opts)
	return list.HandleInput(func(ev ui.InputEvent) bool {
		n := len(ch)
		if n == 0 || ev.Mods&(ui.Ctrl|ui.Super|ui.Alt) != 0 {
			return false
		}
		move := func(i int) {
			pk.hi, s.kbd, s.reveal = min(max(i, 0), n-1), true, true
		}
		switch ev.Kind {
		case ui.InputPointerMove:
			s.kbd = false
			return false
		case ui.InputKeyDown:
			switch ev.Key {
			case ui.KeyDown:
				move(pk.hi + 1)
			case ui.KeyUp:
				move(pk.hi - 1)
			case ui.KeyHome, ui.KeyPageUp:
				move(0)
			case ui.KeyEnd, ui.KeyPageDown:
				move(n - 1)
			case ui.KeyEnter, ui.KeySpace:
				if pk.hi < n {
					onChange(opts[ch[pk.hi]].value)
				}
				pk.open = false
			default:
				return false
			}
			return true
		case ui.InputText:
			if strings.TrimSpace(ev.Text) == "" {
				return false
			}
			if i := s.typeAhead(ev.Text, opts, ch, pk.hi); i >= 0 {
				move(i)
			}
			return true
		}
		return false
	})
}

// dnSelRow follows the pointer and reveals the keyed row; it reports
// whether row si is highlighted.
func dnSelRow(r ui.Element, pk *pjPicker, si int) {
	s := dnSelOf(pk)
	if r.Hovered() && !s.kbd && pk.hi != si {
		pk.hi = si
	}
	if s.reveal && pk.hi == si {
		s.reveal = false
		r.ScrollIntoView()
	}
}
