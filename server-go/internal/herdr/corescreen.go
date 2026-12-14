package herdr

// G71 (PLAN.md): core-screen.ts in Go. herdr-core reads a terminal as
// plain text only. Its colors come with an attach: the first thing a
// viewer gets is the screen redrawn (modes, then each row with its SGR
// colors, then the cursor), with `history` lines of scrollback above it.
// This plays those bytes onto a grid and writes the grid out the way the
// old herdr's `pane.read` does with `format: "ansi"`: rows joined by `\n`,
// colors as SGR, every other sequence gone. The phone's and the desktop's
// screen views read that and nothing else (a charset switch passed through
// raw shows up as a stray letter). testdata/corescreen-golden.jsonl,
// written by electron/herdr/corescreen.golden.test.ts from the TypeScript
// code, holds it to Node's answers.

import (
	"errors"
	"math"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type screenWidthRange struct {
	lo, hi rune
	w      int
}

// ScreenCellWidth is core-screen.ts cellWidth: the cells a character
// takes, 0 for marks that join the one before, 2 for wide ones
// (corescreen_width.go, generated from the TS function).
func ScreenCellWidth(cp rune) int {
	if cp < 0x300 {
		return 1
	}
	i := sort.Search(len(screenWidths), func(i int) bool { return screenWidths[i].hi >= cp })
	if i < len(screenWidths) && screenWidths[i].lo <= cp {
		return screenWidths[i].w
	}
	return 1
}

// RepaintMouse is the mouse reports the program asked for (DECSET
// 9/1000/1002/1003, encoded per 1006): `press` reports clicks, `drag`
// motion with a button held too, `any` all motion.
type RepaintMouse struct {
	Tracking string
	SGR      bool
}

// RepaintCursor is where the cursor is left, rows from the top of what
// is returned.
type RepaintCursor struct {
	Row, Col int
	Visible  bool
}

// RepaintScreen is renderRepaintScreen's answer. Cursor is nil when its
// row was cut off, Mouse nil when no reports are on; Alt: a full-screen
// app has the alternate screen, which keeps no history above it.
type RepaintScreen struct {
	Text   string
	Cursor *RepaintCursor
	Mouse  *RepaintMouse
	Alt    bool
}

// JSON is the object renderRepaintScreen returns.
func (s RepaintScreen) JSON() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("text", s.Text)
	if s.Cursor != nil {
		c := jsonx.NewObject()
		c.Set("row", float64(s.Cursor.Row))
		c.Set("col", float64(s.Cursor.Col))
		c.Set("visible", s.Cursor.Visible)
		o.Set("cursor", c)
	} else {
		o.Set("cursor", nil)
	}
	if s.Mouse != nil {
		m := jsonx.NewObject()
		m.Set("tracking", s.Mouse.Tracking)
		m.Set("sgr", s.Mouse.SGR)
		o.Set("mouse", m)
	} else {
		o.Set("mouse", nil)
	}
	o.Set("alt", s.Alt)
	return o
}

// ErrRepaint is what renderRepaintScreen throws in Node: a full-screen
// app entered with the cursor restored above the screen leaves it on no
// row, and drawing there is a TypeError.
var ErrRepaint = errors.New("repaint: a row above the grid")

type screenCell struct {
	ch  string
	sgr string
}

var blankCell = screenCell{ch: " "}

// nextSgr is the SGR parameters after `params` is applied to `current`:
// a reset (0 or empty) starts over.
func nextSgr(current, params string) string {
	out := current
	// Everything after the last reset is what is in effect.
	codes := strings.Split(params, ";")
	last := -1
	for i, c := range codes {
		// 38/48;5;0 and 38/48;2;0;… carry 0 as a value, not a reset.
		if (c == "" || c == "0") && !isColorValue(codes, i) {
			last = i
		}
	}
	if last >= 0 {
		out = ""
	}
	var rest []string
	for _, c := range codes[last+1:] {
		if c != "" {
			rest = append(rest, c)
		}
	}
	if len(rest) > 0 {
		if out != "" {
			out = out + ";" + strings.Join(rest, ";")
		} else {
			out = strings.Join(rest, ";")
		}
	}
	return out
}

// isColorValue: whether codes[i] is part of an extended color (38;5;n or
// 38;2;r;g;b).
func isColorValue(codes []string, i int) bool {
	for k := i - 1; k >= 0 && k >= i-4; k-- {
		if codes[k] != "38" && codes[k] != "48" && codes[k] != "58" {
			continue
		}
		mode := ""
		if k+1 < len(codes) {
			mode = codes[k+1]
		}
		if mode == "5" {
			return i == k+2
		}
		if mode == "2" {
			return i >= k+2 && i <= k+4
		}
	}
	return false
}

// parseInt10 is Number.parseInt(s, 10); ok false for NaN.
func parseInt10(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, jsonx.IsJSSpace)
	neg := false
	if s != "" && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == 0 {
		return 0, false
	}
	v := jsonx.StringToNumber(s[:n])
	if neg {
		v = -v
	}
	return v, true
}

// screenInt is a parsed number as a grid index. Past a billion Node runs
// out of memory growing the grid; here it stops there.
func screenInt(f float64) int {
	if f > 1e9 {
		return 1e9
	}
	if f < -1e9 {
		return -1e9
	}
	return int(f)
}

var mouseModes = map[string]string{"9": "press", "1000": "press", "1002": "drag", "1003": "any"}

// RenderRepaint is renderRepaint: the grid `data` leaves on a screen
// `cols` wide, as SGR text. Rows grow as the bytes need them, so history
// above the screen stays; `rows`, when not 0, keeps only the last that
// many.
func RenderRepaint(data string, cols, rows, height int) (string, error) {
	s, err := RenderRepaintScreen(data, cols, rows, height)
	return s.Text, err
}

type repaintThrow struct{}

// RenderRepaintScreen is renderRepaintScreen: RenderRepaint, and where the
// bytes leave the cursor.
//
// `height`: the terminal's rows, for a redraw with history (0 for none).
// herdr-core writes the history, scrolls it off with newlines, then homes
// the cursor and clears the screen (`CSI H`, `CSI 2J`) and draws it:
// positions count from the screen's top and the clear spares what
// scrolled above it, as in a terminal.
func RenderRepaintScreen(data string, cols, rows, height int) (res RepaintScreen, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(repaintThrow); !ok {
				panic(r)
			}
			res, err = RepaintScreen{}, ErrRepaint
		}
	}()
	u := utf16.Encode([]rune(data))
	width := max(1, cols)
	tall := 0
	if height > 0 {
		tall = height
	}
	// The grid row the screen's first row is (rows above it: history).
	screenTop := 0
	tracking := ""
	sgrMouse := false
	// A repaint opens with a soft reset (`CSI ! p`), which shows the cursor; `CSI ? 25 l` hides it.
	visible := true
	type pos struct{ r, c int }
	var saved *pos
	grid := [][]screenCell{{}}
	// The main screen while a full-screen app has the alternate one. A
	// redraw paints the main screen first (a shell's old prompts, say),
	// then `CSI ? 1049 h` and the app's screen: drawn onto one grid, the
	// app's rows came out with the prompts showing through past their ends.
	type mainScreen struct {
		grid         [][]screenCell
		r, c, screen int
	}
	var main *mainScreen
	r, c := 0, 0
	sgr := ""
	// A character in the last column leaves the cursor there until the next one wraps.
	pendingWrap := false
	lastCh, lastW := "", 0
	// row is the grid row n, made as needed. A row above the grid is
	// Node's undefined, which throws where a cell of it is used (line).
	row := func(n int) int {
		for len(grid) <= n {
			grid = append(grid, []screenCell{})
		}
		return n
	}
	// Down n rows; past the screen's bottom the top row scrolls into history.
	down := func(n int) {
		r += n
		if tall > 0 && r-screenTop >= tall {
			screenTop = r - tall + 1
		}
	}
	line := func(ln int) []screenCell {
		if ln < 0 {
			panic(repaintThrow{})
		}
		return grid[ln]
	}
	setCell := func(ln, k int, cell screenCell) {
		if k == len(grid[ln]) {
			grid[ln] = append(grid[ln], cell)
		} else {
			grid[ln][k] = cell
		}
	}
	put := func(ch string, w int) {
		if w == 0 {
			// Joins the character before it.
			line := line(row(r))
			k := max(0, c-1)
			for k > 0 && k < len(line) && line[k].ch == "" {
				k--
			}
			if k < len(line) {
				line[k].ch += ch
			}
			return
		}
		if pendingWrap || c+w > width {
			down(1)
			c = 0
			pendingWrap = false
		}
		ln := row(r)
		line(ln)
		for len(grid[ln]) < c {
			grid[ln] = append(grid[ln], blankCell)
		}
		setCell(ln, c, screenCell{ch, sgr})
		if w == 2 {
			setCell(ln, c+1, screenCell{"", sgr})
		}
		c += w
		if c >= width {
			c = width - 1
			pendingWrap = true
		}
		lastCh, lastW = ch, w
	}
	const inf = math.MaxInt
	erase := func(ln, from, to int) {
		line := line(ln)
		for k := max(from, 0); k < min(to, len(line)); k++ {
			if sgr != "" {
				line[k] = screenCell{" ", sgr}
			} else {
				line[k] = blankCell
			}
		}
		if to >= len(line) && sgr == "" {
			grid[ln] = line[:max(0, min(len(line), from))]
		}
	}
	unit := func(j int) int {
		if j < len(u) {
			return int(u[j])
		}
		return -1
	}

	i := 0
	for i < len(u) {
		code := int(u[i])
		if code == 0x1b {
			next := unit(i + 1)
			if next == '[' {
				j := i + 2
				for j < len(u) && (u[j] < 0x40 || u[j] > 0x7e) {
					j++
				}
				body := string(utf16.Decode(u[i+2 : j]))
				final := unit(j)
				i = j + 1
				if body == "!" && final == 'p' {
					visible = true
					continue
				}
				if strings.HasPrefix(body, "?") && (final == 'h' || final == 'l') {
					on := final == 'h'
					for _, mode := range strings.Split(body[1:], ";") {
						switch mode {
						case "25":
							visible = on
						case "1006":
							sgrMouse = on
						case "1049", "1047", "47":
							if on && main == nil {
								// A blank screen of its own, with no history above it.
								main = &mainScreen{grid, r, c, screenTop}
								grid = [][]screenCell{{}}
								// The cursor keeps its place on the screen.
								r -= screenTop
								screenTop = 0
							} else if !on && main != nil {
								grid = main.grid
								screenTop = main.screen
								if mode == "1049" {
									r, c = main.r, main.c
								} else {
									r += screenTop
								}
								main = nil
							}
							pendingWrap = false
						default:
							if kind := mouseModes[mode]; kind != "" {
								if on {
									tracking = kind
								} else if tracking == kind {
									tracking = ""
								}
							}
						}
					}
					continue
				}
				if body == "" && (final == 's' || final == 'u') {
					if final == 's' {
						saved = &pos{r, c}
					} else if saved != nil {
						r, c = saved.r, saved.c
						pendingWrap = false
					}
					continue
				}
				if body != "" && strings.ContainsRune("<=>?!", rune(body[0])) || strings.IndexFunc(body, func(x rune) bool { return x >= ' ' && x <= '/' }) >= 0 {
					continue
				}
				parts := strings.Split(body, ";")
				num := func(k int) (int, bool) {
					if k >= len(parts) {
						return 0, false
					}
					f, ok := parseInt10(parts[k])
					return screenInt(f), ok && !math.IsInf(f, 0)
				}
				n0, ok0 := num(0)
				n1 := 1
				if ok0 && n0 > 0 {
					n1 = n0
				}
				switch final {
				case 'm':
					sgr = nextSgr(sgr, body)
				case 'H', 'f':
					r = screenTop + n1 - 1
					col := 1
					if v, ok := num(1); ok && v > 0 {
						col = v
					}
					c = min(width-1, col-1)
					pendingWrap = false
				case 'G', '`':
					c = min(width-1, n1-1)
					pendingWrap = false
				case 'd':
					r = screenTop + n1 - 1
					pendingWrap = false
				case 'A':
					r = max(screenTop, r-n1)
					pendingWrap = false
				case 'B', 'e':
					if tall > 0 {
						r = min(screenTop+tall-1, r+n1)
					} else {
						r += n1
					}
					pendingWrap = false
				case 'C', 'a':
					c = min(width-1, c+n1)
					pendingWrap = false
				case 'D':
					c = max(0, c-n1)
					pendingWrap = false
				case 'E':
					if tall > 0 {
						r = min(screenTop+tall-1, r+n1)
					} else {
						r += n1
					}
					c = 0
					pendingWrap = false
				case 'F':
					r = max(screenTop, r-n1)
					c = 0
					pendingWrap = false
				case 'K':
					ln := row(r)
					mode := 0
					if ok0 {
						mode = n0
					}
					switch mode {
					case 0:
						erase(ln, c, inf)
					case 1:
						erase(ln, 0, c+1)
					default:
						erase(ln, 0, inf)
					}
				case 'X':
					erase(row(r), c, c+n1)
				case 'J':
					mode := 0
					if ok0 {
						mode = n0
					}
					switch mode {
					case 2, 3:
						// The screen, not the history above it: the redraw clears first.
						grid = grid[:min(len(grid), screenTop)]
						row(screenTop)
					case 0:
						erase(row(r), c, inf)
						grid = grid[:min(len(grid), r+1)]
					default:
						for k := screenTop; k < r; k++ {
							row(k)
							grid[k] = []screenCell{}
						}
						erase(row(r), 0, c+1)
					}
				case 'b':
					if lastCh != "" && lastW > 0 {
						rep := min(n1, width*2)
						for k := 0; k < rep; k++ {
							put(lastCh, lastW)
						}
					}
				}
				continue
			}
			if next == ']' || next == 'P' || next == '_' || next == '^' || next == 'X' {
				// A string sequence, to BEL or ST.
				j := i + 2
				for j < len(u) && u[j] != 0x07 && !(u[j] == 0x1b && unit(j+1) == '\\') {
					j++
				}
				if unit(j) == 0x07 {
					i = j + 1
				} else {
					i = j + 2
				}
				continue
			}
			if next == '7' {
				saved = &pos{r, c}
			} else if next == '8' && saved != nil {
				r, c = saved.r, saved.c
				pendingWrap = false
			}
			// A charset choice takes one more character; anything else is two.
			switch next {
			case '(', ')', '*', '+', '#', '%':
				i += 3
			default:
				i += 2
			}
			continue
		}
		if code < 0x20 || code == 0x7f {
			switch code {
			case '\r':
				c = 0
				pendingWrap = false
			case '\n':
				down(1)
				pendingWrap = false
				row(r)
			case '\t':
				c = min(width-1, (c/8+1)*8)
			case '\b':
				c = max(0, c-1)
				pendingWrap = false
			}
			i++
			continue
		}
		cp := rune(code)
		n := 1
		if utf16.IsSurrogate(cp) && cp < 0xdc00 && i+1 < len(u) && u[i+1] >= 0xdc00 && u[i+1] <= 0xdfff {
			cp = utf16.DecodeRune(cp, rune(u[i+1]))
			n = 2
		}
		put(string(cp), ScreenCellWidth(cp))
		i += n
	}

	lines := make([]string, len(grid))
	for k, line := range grid {
		var b strings.Builder
		cur := ""
		// Plain blanks at the end of a row are not part of it.
		end := len(line)
		for end > 0 && line[end-1].ch == " " && line[end-1].sgr == "" {
			end--
		}
		for _, cell := range line[:end] {
			if cell.ch == "" {
				continue
			}
			if cell.sgr != cur {
				if cell.sgr != "" {
					b.WriteString("\x1b[0;" + cell.sgr + "m")
				} else {
					b.WriteString("\x1b[0m")
				}
				cur = cell.sgr
			}
			b.WriteString(cell.ch)
		}
		if cur != "" {
			b.WriteString("\x1b[0m")
		}
		lines[k] = b.String()
	}
	top := 0
	if rows != 0 && len(lines) > rows {
		top = len(lines) - rows
		lines = lines[min(top, len(lines)):]
	}
	res.Text = strings.Join(lines, "\n")
	if cursorRow := r - top; cursorRow >= 0 && (rows == 0 || cursorRow < rows) {
		res.Cursor = &RepaintCursor{Row: cursorRow, Col: min(c, width-1), Visible: visible}
	}
	if tracking != "" {
		res.Mouse = &RepaintMouse{Tracking: tracking, SGR: sgrMouse}
	}
	res.Alt = main != nil
	return res, nil
}
