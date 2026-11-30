package app

// An emoji-picker-react 4.16.1 clone (EmojiStyle.NATIVE, skin tones off),
// the picker Electron opens from the project card's icon button
// (ProjectIdentity.tsx, 320×360, theme-following, no preview) and from
// the prompt app editor's icon button (PromptAppEditor.tsx, 350×400,
// always the light theme, with the preview). Geometry, colours and the
// sprites (sz_assets, MIT, LICENSE-emoji-picker-react) are the library's:
//
//   - header: padding 15 10; search 40 high, radius 8, padding 0 30, a 1px
//     border in its own background that turns the highlight colour while
//     focused; the magnifier 20×20 at 10 from its left; the clear button a
//     30×30 circle 10 from its right.
//   - category nav: nine 30×30 sprite buttons, space-around; faded to 0.3
//     and inert while searching.
//   - body: sticky 40px category labels (16px bold, padding 0 10), 40×40
//     emoji cells (30px native emoji), hover background radius 8 over 0.2s.
//   - preview: 70 high, a 45px emoji and its capitalised name in 14px.
//
// Only the rows on screen are built, so the 1898 emoji cost nothing while
// the picker scrolls.

import (
	_ "embed"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed sz_assets/epr_nav.svg
var szNavSprite string

//go:embed sz_assets/epr_magnifier.svg
var szMagSprite string

//go:embed sz_assets/epr_times.svg
var szTimesSprite string

type szEmoji struct {
	s     string   // the emoji's text
	names []string // its names, lower case
}

type szEmojiCat struct {
	key, name string
	items     []int // into szEmojiAll
}

var (
	szEmojiOnce sync.Once
	szEmojiAll  []szEmoji
	szEmojiCats []szEmojiCat // smileys … flags

	szRecentMu  sync.Mutex
	szRecents   []szRecent // emoji-picker-react's "suggested": most used first, at most 14
	szRecentGen int

	szSpriteMu sync.Mutex
	szSprites  = map[string]*ui.SVG{}
)

type szRecent struct {
	idx   int
	count int
}

func szEmojiLoad() {
	szEmojiOnce.Do(func() {
		for _, raw := range szEmojiRaw {
			cat := szEmojiCat{key: raw[0], name: raw[1]}
			for _, ent := range strings.Split(raw[2], ";") {
				code, names, ok := strings.Cut(ent, ":")
				if !ok {
					continue
				}
				var b strings.Builder
				for _, h := range strings.Split(code, "-") {
					if r, err := strconv.ParseUint(h, 16, 32); err == nil {
						b.WriteRune(rune(r))
					}
				}
				cat.items = append(cat.items, len(szEmojiAll))
				szEmojiAll = append(szEmojiAll, szEmoji{s: b.String(), names: strings.Split(strings.ToLower(names), "|")})
			}
			szEmojiCats = append(szEmojiCats, cat)
		}
	})
	dnEmojiRecentsLoad() // dn_emoji.go: epr_suggested from prefs
}

// szEmojiRecord counts a pick as the library's setSuggested does.
func szEmojiRecord(idx int) {
	szRecentMu.Lock()
	defer szRecentMu.Unlock()
	pos := -1
	for i, r := range szRecents {
		if r.idx == idx {
			pos = i
		}
	}
	var it szRecent
	if pos >= 0 {
		it = szRecents[pos]
		szRecents = append(szRecents[:pos], szRecents[pos+1:]...)
	} else {
		it = szRecent{idx: idx}
	}
	it.count++
	szRecents = append([]szRecent{it}, szRecents...)
	if len(szRecents) > 14 {
		szRecents = szRecents[:14]
	}
	szRecentGen++
	dnEmojiRecentsSave(szRecents) // dn_emoji.go
}

// szSprite cuts the 20×20 cell at col, row out of a sprite sheet.
func szSprite(name, src string, col, row int) *ui.SVG {
	key := name + strconv.Itoa(col) + "," + strconv.Itoa(row)
	szSpriteMu.Lock()
	defer szSpriteMu.Unlock()
	if s, ok := szSprites[key]; ok {
		return s
	}
	i := strings.Index(src, "<svg")
	j := strings.Index(src[i:], ">")
	head := src[i : i+j]
	for _, attr := range []string{"width", "height", "viewBox", "enable-background"} {
		if k := strings.Index(head, " "+attr+"=\""); k >= 0 {
			e := strings.Index(head[k+len(attr)+3:], "\"")
			head = head[:k] + head[k+len(attr)+4+e:]
		}
	}
	vb := strconv.Itoa(col*20) + " " + strconv.Itoa(row*20) + " 20 20"
	out := src[:i] + head + ` width="20" height="20" viewBox="` + vb + `"` + src[i+j:]
	s, _ := ui.ParseSVG([]byte(out))
	szSprites[key] = s
	return s
}

type szEmojiOpts struct {
	W, H        float32
	Dark        bool
	BG, LabelBG *ui.Color // overrides of the theme's background and label background
	Borderless  bool      // the picker's own 1px border transparent, radius 0
	Preview     bool
	Placeholder string
}

type szEmojiState struct {
	Q       string
	focused bool // focus asked for once
	scroll  ui.ScrollState
	hover   int        // the emoji under the pointer, +1
	dnKbd   dnEmojiKbd // dn_emoji.go: the arrow-key cursor
	fxNav   fxEmojiNav // fx_emoji_nav.go: the category nav's focus

	viewQ   string
	viewGen int
	view    []szEmojiCat // the categories shown, filtered by Q
	built   bool
}

func (st *szEmojiState) reset() {
	st.Q, st.focused, st.hover, st.built = "", false, 0, false
	st.scroll.Y = 0
	st.fxNav = fxEmojiNav{}
}

const (
	szCell    = 40
	szLabelH  = 40
	szHeaderH = 130 // below the 1px border: 15 + 40 + 30 gap + 30 + 15
	szPrevH   = 70
)

var szEpr = struct {
	font string
}{"Helvetica, Arial, sans-serif"}

func (st *szEmojiState) categories() []szEmojiCat {
	szRecentMu.Lock()
	gen := szRecentGen
	recents := append([]szRecent(nil), szRecents...)
	szRecentMu.Unlock()
	q := strings.ToLower(strings.TrimSpace(st.Q))
	if st.built && st.viewQ == q && st.viewGen == gen {
		return st.view
	}
	st.built, st.viewQ, st.viewGen = true, q, gen
	st.view = st.view[:0]
	match := func(i int) bool {
		if szEmojiHidden[i] {
			return false
		}
		if q == "" {
			return true
		}
		for _, n := range szEmojiAll[i].names {
			if strings.Contains(n, q) {
				return true
			}
		}
		return false
	}
	var sug []int
	for _, r := range recents {
		if match(r.idx) {
			sug = append(sug, r.idx)
		}
	}
	// The suggested list is sorted by count, the most used first.
	for i := 1; i < len(sug); i++ {
		for j := i; j > 0 && szRecentCount(recents, sug[j]) > szRecentCount(recents, sug[j-1]); j-- {
			sug[j], sug[j-1] = sug[j-1], sug[j]
		}
	}
	if len(sug) > 0 {
		st.view = append(st.view, szEmojiCat{key: "suggested", name: "Frequently Used", items: sug})
	}
	for _, cat := range szEmojiCats {
		if q == "" && !szEmojiAnyHidden {
			st.view = append(st.view, cat)
			continue
		}
		var items []int
		for _, i := range cat.items {
			if match(i) {
				items = append(items, i)
			}
		}
		if len(items) > 0 {
			st.view = append(st.view, szEmojiCat{key: cat.key, name: cat.name, items: items})
		}
	}
	return st.view
}

func szRecentCount(rs []szRecent, idx int) int {
	for _, r := range rs {
		if r.idx == idx {
			return r.count
		}
	}
	return 0
}

// szNavOrder is the category nav, left to right, with each one's sprite column.
var szNavOrder = [...]struct {
	key string
	col int
}{{"suggested", 8}, {"smileys_people", 0}, {"animals_nature", 1}, {"food_drink", 2}, {"travel_places", 3}, {"activities", 4}, {"objects", 5}, {"symbols", 6}, {"flags", 7}}

var szNavLabels = map[string]string{
	"suggested": "Frequently Used", "smileys_people": "Smileys & People", "animals_nature": "Animals & Nature",
	"food_drink": "Food & Drink", "travel_places": "Travel & Places", "activities": "Activities",
	"objects": "Objects", "symbols": "Symbols", "flags": "Flags",
}

func szCapitalize(s string) string {
	b := []byte(s)
	up := true
	for i, ch := range b {
		if up && ch >= 'a' && ch <= 'z' {
			b[i] = ch - 32
		}
		up = ch == ' ' || ch == '-'
	}
	return string(b)
}

// szEmojiPicker draws the picker, o.W × o.H with its border; pick gets
// the chosen emoji.
func szEmojiPicker(c *ui.Context, st *szEmojiState, o szEmojiOpts, pick func(string)) ui.Element {
	szEmojiLoad()
	szEmojiCheck(c)
	bg, labelBG := ui.Hex("#ffffff"), ui.Hex("#ffffffe6")
	text, searchBG, searchFocusBG, highlight := ui.Hex("#858585"), ui.Hex("#f6f6f6"), ui.Hex("#f6f6f6"), ui.Hex("#6682a6")
	hoverBG, border := ui.Hex("#e5f0fa"), ui.Hex("#e7e7e7")
	inactiveRow, activeRow, timesRow, magRow := 0, 3, 0, 0
	if o.Dark {
		bg, labelBG = ui.Hex("#222222"), ui.Hex("#222222e6")
		text, searchBG, searchFocusBG, highlight = ui.Hex("#c0c0c0"), ui.Hex("#333333"), ui.Hex("#000000"), ui.Hex("#c0c0c0")
		hoverBG, border = ui.Hex("#363636f6"), ui.Hex("#151617")
		inactiveRow, activeRow, timesRow, magRow = 2, 1, 2, 1
	}
	if o.BG != nil {
		bg = *o.BG
	}
	if o.LabelBG != nil {
		labelBG = *o.LabelBG
	}
	radius := float32(8)
	if o.Borderless {
		border, radius = ui.Transparent, 0
	}
	cats := st.categories()
	searching := strings.TrimSpace(st.Q) != ""

	// Category offsets in the body's content.
	cols := int((o.W - 22) / szCell)
	if cols < 1 {
		cols = 1
	}
	var starts [16]float32
	var ends [16]float32
	y := float32(0)
	for i, cat := range cats {
		starts[i] = y
		y += szLabelH + float32((len(cat.items)+cols-1)/cols)*szCell
		ends[i] = y
	}
	total := y
	bodyH := o.H - 2 - szHeaderH
	if o.Preview {
		bodyH -= szPrevH
	}
	sy := st.scroll.Y
	cur := 0
	for i := range cats {
		if sy >= starts[i]-0.5 {
			cur = i
		}
	}
	hov := 0

	root := ui.Column(c).Width(o.W).Height(o.H).Background(bg).Border(1, border).Radius(radius).Clip().Font(szEpr.font)
	root.Children(func() {
		// Header: search.
		ui.Box(c).Shrink(0).Height(szHeaderH).FillWidth().Children(func() {
			in := ui.TextInputBase(c.Key("szq"), &st.Q).PlainSelection().Placeholder(o.Placeholder).PlaceholderColor(text).TextColor(text).
				FontSize(13).Font(szEpr.font).Absolute().Top(15).Left(10).Width(o.W-22).Height(40).Radius(8).Padding(0, 30)
			if !st.focused {
				in.Focus()
				st.focused = true
			}
			dnEmojiKeys(c, in, st, cats, cols, starts[:], bodyH, pick) // dn_emoji.go
			// fx_emoji_nav.go: unfocused while the nav or the grid holds the focus
			if fxEmojiFieldFocused(in, st) {
				in.Background(searchFocusBG).Border(1, highlight)
			} else {
				in.Background(searchBG).Border(1, searchBG)
			}
			ui.Image(c, szSprite("mag", szMagSprite, 0, magRow)).Size(20, 20).Absolute().Top(25).Left(20).PassThrough()
			if st.Q != "" {
				cb := ui.ButtonBase(c.Key("szclear")).Absolute().Top(20).Left(o.W-22+10-10-30).Size(30, 30).Radius(15).
					Justify(ui.Center).AlignItems(ui.Center).Label("Clear")
				cb.Children(func() { ui.Image(c, szSprite("times", szTimesSprite, 0, timesRow)).Size(20, 20) })
				if cb.Clicked() {
					st.Q = ""
				}
			}
			// Category nav: space-around across W-22.
			step := (o.W - 22) / float32(len(szNavOrder))
			for i, n := range szNavOrder {
				ci := -1
				for k, cat := range cats {
					if cat.key == n.key {
						ci = k
					}
				}
				b := ui.ButtonBase(c.Key("sznav"+n.key)).Absolute().Top(85).Left(10+step*float32(i)+(step-30)/2).Size(30, 30).
					Label(szNavLabels[n.key])
				row := inactiveRow
				if !searching && (b.Hovered() || (ci >= 0 && ci == cur)) {
					row = activeRow
				}
				if searching {
					b.Opacity(0.3).PassThrough()
				}
				b.Children(func() {
					ui.Image(c, szSprite("nav", szNavSprite, n.col, row)).Size(30, 30)
					fxEmojiNavRing(c, st, i, o.Dark) // fx_emoji_nav.go
				})
				if !searching && b.Clicked() && ci >= 0 {
					st.scroll.Y = starts[ci]
					fxEmojiNavClicked(st, i)
				}
			}
		})
		// Body.
		ui.Box(c).Height(bodyH).FillWidth().Shrink(0).Clip().Children(func() {
			ui.Scroll(c.Key("szbody")).FillWidth().Height(bodyH).TrackScroll(&st.scroll).Children(func() {
				ui.Box(c).FillWidth().Height(total).Children(func() {
					lo, hi := sy-szCell, sy+bodyH+szCell
					for i, cat := range cats {
						if ends[i] < lo || starts[i] > hi {
							continue
						}
						if !(i == cur && sy > starts[i]+0.5) {
							szEmojiLabel(c, "l"+cat.key, cat.name, starts[i], o.W, text, labelBG)
						}
						r0 := int((lo - starts[i] - szLabelH) / szCell)
						if r0 < 0 {
							r0 = 0
						}
						for k := r0 * cols; k < len(cat.items); k++ {
							ry := starts[i] + szLabelH + float32(k/cols)*szCell
							if ry > hi {
								break
							}
							idx := cat.items[k]
							b := ui.ButtonBase(c.Key("sze"+cat.key+strconv.Itoa(idx))).Absolute().Top(ry).Left(10+float32(k%cols)*szCell).
								Size(szCell, szCell).Radius(8).Justify(ui.Center).AlignItems(ui.Center).Label(szEmojiAll[idx].names[0])
							col := ui.Transparent
							if b.Hovered() {
								col, hov = hoverBG, idx+1
							}
							if st.dnKbd.at(st.Q, i, k) { // dn_emoji.go: :focus wins over :hover
								col = dnEmojiFocusBG(o.Dark)
								if hov == 0 {
									hov = idx + 1
								}
							}
							b.Background(col).Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1), Colors: true})
							b.Children(func() {
								ui.Text(c, szEmojiAll[idx].s).FontSize(30).LineHeight(1).Font("Apple Color Emoji, Segoe UI Emoji, Noto Color Emoji")
							})
							if b.Clicked() {
								szEmojiRecord(idx)
								pick(szEmojiAll[idx].s)
							}
						}
					}
				})
			})
			// The sticky label of the category under the top edge, pushed up by the next one's.
			if len(cats) > 0 && sy > starts[cur]+0.5 {
				off := ends[cur] - sy - szLabelH
				if off > 0 {
					off = 0
				}
				szEmojiLabel(c, "sticky", cats[cur].name, off, o.W, text, labelBG)
			}
		})
		st.hover = hov
		if o.Preview {
			ui.Row(c).Shrink(0).Height(szPrevH).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(border).Padding(0, 10).AlignItems(ui.Center).Children(func() {
				e, name := "😊", "What's your mood?"
				if st.hover > 0 {
					e, name = szEmojiAll[st.hover-1].s, szEmojiAll[st.hover-1].names[0]
				}
				ui.Text(c, e).FontSize(45).LineHeight(1).Font("Apple Color Emoji, Segoe UI Emoji, Noto Color Emoji")
				ui.Text(c, szCapitalize(name)).FontSize(14).TextColor(text).Padding(0, 10).Grow(1).MaxLines(1)
			})
		}
	})
	return root
}

func szEmojiLabel(c *ui.Context, key, name string, top, w float32, fg, bg ui.Color) {
	ui.Row(c.Key(key)).Absolute().Top(top).Left(0).Width(w-2).Height(szLabelH).Padding(0, 10).AlignItems(ui.Center).Background(bg).
		PassThrough().Children(func() {
		ui.Text(c, name).FontSize(16).Bold().TextColor(fg)
	})
}

// szEmojiHidden marks the emoji this machine's emoji font cannot draw as
// one glyph: on Windows, Segoe UI Emoji spells many ZWJ sequences (the
// families, people holding hands) as their parts side by side, and draws
// emoji newer than itself as nothing, so they overflowed their cells and
// left holes in the rows (Been). The browser picker never showed them
// either, so they are left out, as emoji-picker-react leaves out what
// the browser cannot render. Apple Color Emoji draws every one, so macOS
// is not measured.
var (
	szEmojiHidden    []bool
	szEmojiAnyHidden bool
	szEmojiChecked   bool
)

const szEmojiFont = "Apple Color Emoji, Segoe UI Emoji, Noto Color Emoji"

func szEmojiCheck(c *ui.Context) {
	if szEmojiChecked {
		return
	}
	szEmojiHidden = make([]bool, len(szEmojiAll))
	if runtime.GOOS == "darwin" {
		szEmojiChecked = true
		return
	}
	ref, _ := c.MeasureText(0, ui.Span{Text: "\U0001F600", Font: szEmojiFont, Size: 30})
	if ref <= 0 {
		return // no text measuring yet: try again next frame
	}
	szEmojiChecked = true
	for i, e := range szEmojiAll {
		if r := []rune(e.s); len(r) > 0 && r[0] >= 0x1F1E6 && r[0] <= 0x1F1FF {
			continue // a flag: Windows has none and spells every one as its two letters, as the browser did
		}
		w, _ := c.MeasureText(0, ui.Span{Text: e.s, Font: szEmojiFont, Size: 30})
		if !szEmojiFits(w, ref) {
			szEmojiHidden[i], szEmojiAnyHidden = true, true
		}
	}
}

// szEmojiFits reports whether an emoji measured w wide drew as one glyph,
// given ref, the width of one that does.
func szEmojiFits(w, ref float32) bool {
	return w >= ref*0.6 && w <= ref*1.5
}
