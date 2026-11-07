package app

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Minesweeper: src/components/win98/Minesweeper.tsx, its dialogs
// (minesweeperDialogs.tsx) and the four frameless windows electron/main.ts
// opens for them (minesweeper-*, help, scores, record), Win98-styled
// whatever the app theme is.

func init() {
	palHooks["open-minesweeper"] = func(a *App) { gwmApp = a; gwmMineOpen() }
}

// ---- colours and bevels (minesweeperLevels.ts W98) ----

var (
	gwmSurface = ui.Hex("#c0c0c0")
	gwmNavy    = ui.Hex("#000080")
	gwmBlack   = ui.Hex("#000000")
	gwmWhite   = ui.Hex("#ffffff")
	gwmFace    = ui.Hex("#dfdfdf")
	gwmShadowC = ui.Hex("#808080")
	gwmFrame   = ui.Hex("#0a0a0a")
	gwmRed     = ui.Hex("#ff0000")
)

var gwmW98 = gwmRetroTokens{surface: gwmSurface, highlight: gwmWhite, face: gwmFace, shadow: gwmShadowC, frame: gwmFrame}

// gwmField is W98.field: a sunken well.
func gwmField(e ui.Element) ui.Element {
	return e.InsetShadow(-1, -1, 0, 0, gwmWhite).InsetShadow(1, 1, 0, 0, gwmShadowC).
		InsetShadow(-2, -2, 0, 0, gwmFace).InsetShadow(2, 2, 0, 0, gwmFrame)
}

const gwmTahoma = "Tahoma"

var gwmNumberColors = [9]ui.Color{{}, ui.Hex("#0000ff"), ui.Hex("#008000"), ui.Hex("#ff0000"), ui.Hex("#000080"), ui.Hex("#800000"), ui.Hex("#008080"), ui.Hex("#000000"), ui.Hex("#808080")}

// ---- game (Minesweeper.tsx) ----

type gwmLevel struct{ cols, rows, mines int }

var gwmLevels = map[string]gwmLevel{
	"beginner":     {9, 9, 10},
	"intermediate": {16, 16, 40},
	"expert":       {30, 16, 99},
}

var gwmLevelOrder = []string{"beginner", "intermediate", "expert"}

const gwmCell = 16

type gwmMineCell struct {
	mine, revealed, flagged, detonated, wrongFlag bool
	adjacent                                      int
}

const (
	gwmReady = iota
	gwmPlaying
	gwmWon
	gwmLost
)

type gwmGame struct {
	level   string
	board   []gwmMineCell
	status  int
	seconds int
	started time.Time
	// rng lays the mines; tests seed it.
	rng *rand.Rand
}

func gwmNewGame(level string) *gwmGame {
	g := &gwmGame{rng: rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x9e3779b9))}
	g.reset(level)
	return g
}

func (g *gwmGame) dims() gwmLevel { return gwmLevels[g.level] }

func (g *gwmGame) reset(level string) {
	if _, ok := gwmLevels[level]; !ok {
		level = "beginner"
	}
	g.level = level
	d := g.dims()
	g.board = make([]gwmMineCell, d.cols*d.rows)
	g.status, g.seconds, g.started = gwmReady, 0, time.Time{}
}

func (g *gwmGame) neighbors(i int) []int {
	d := g.dims()
	x, y := i%d.cols, i/d.cols
	out := make([]int, 0, 8)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			nx, ny := x+dx, y+dy
			if nx >= 0 && ny >= 0 && nx < d.cols && ny < d.rows {
				out = append(out, ny*d.cols+nx)
			}
		}
	}
	return out
}

// layMines is layMines: every square but the first one clicked can hold a
// mine (Fisher-Yates over the rest), then the counts.
func (g *gwmGame) layMines(safe int) {
	d := g.dims()
	pool := make([]int, 0, len(g.board)-1)
	for i := range g.board {
		if i != safe {
			pool = append(pool, i)
		}
	}
	for i := len(pool) - 1; i > 0; i-- {
		j := g.rng.IntN(i + 1)
		pool[i], pool[j] = pool[j], pool[i]
	}
	for _, i := range pool[:min(d.mines, len(pool))] {
		g.board[i].mine = true
	}
	for i := range g.board {
		n := 0
		for _, j := range g.neighbors(i) {
			if g.board[j].mine {
				n++
			}
		}
		g.board[i].adjacent = n
	}
}

// revealFrom opens i and floods out from blank squares, past no flag.
func (g *gwmGame) revealFrom(i int) {
	stack := []int{i}
	for len(stack) > 0 {
		k := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		c := &g.board[k]
		if c.revealed || c.flagged {
			continue
		}
		c.revealed = true
		if c.adjacent == 0 && !c.mine {
			for _, n := range g.neighbors(k) {
				if !g.board[n].revealed && !g.board[n].flagged {
					stack = append(stack, n)
				}
			}
		}
	}
}

func (g *gwmGame) cleared() bool {
	for _, c := range g.board {
		if !c.revealed && !c.mine {
			return false
		}
	}
	return true
}

func (g *gwmGame) flags() int {
	n := 0
	for _, c := range g.board {
		if c.flagged {
			n++
		}
	}
	return n
}

// finish ends the game; a win returns the time to check against the best.
func (g *gwmGame) finish(won bool, now time.Time) (elapsed int, record bool) {
	if won {
		g.status = gwmWon
		if !g.started.IsZero() {
			elapsed = max(1, int(math.Round(now.Sub(g.started).Seconds())))
		}
		g.seconds = min(999, elapsed)
		record = true
	} else {
		g.status = gwmLost
	}
	for i := range g.board {
		c := &g.board[i]
		c.wrongFlag = !won && c.flagged && !c.mine
		if !won {
			c.revealed = c.revealed || c.mine
		}
		if won && c.mine {
			c.flagged = true
		}
	}
	return elapsed, record
}

// reveal is a left click; won reports a finished win and its time.
func (g *gwmGame) reveal(i int, now time.Time) (won bool, elapsed int) {
	if g.status == gwmWon || g.status == gwmLost || g.board[i].flagged || g.board[i].revealed {
		return false, 0
	}
	if g.status == gwmReady {
		g.layMines(i)
		g.started = now
		g.status = gwmPlaying
	}
	if g.board[i].mine {
		g.board[i].detonated = true
		g.finish(false, now)
		return false, 0
	}
	g.revealFrom(i)
	if g.cleared() {
		e, _ := g.finish(true, now)
		return true, e
	}
	return false, 0
}

// chord opens around a satisfied number (double or middle click).
func (g *gwmGame) chord(i int, now time.Time) (won bool, elapsed int) {
	if g.status != gwmPlaying {
		return false, 0
	}
	c := g.board[i]
	if !c.revealed || c.adjacent == 0 {
		return false, 0
	}
	around := g.neighbors(i)
	flagged := 0
	var open []int
	for _, n := range around {
		if g.board[n].flagged {
			flagged++
		} else if !g.board[n].revealed {
			open = append(open, n)
		}
	}
	if flagged != c.adjacent || len(open) == 0 {
		return false, 0
	}
	for _, n := range open {
		if g.board[n].mine {
			g.board[n].detonated = true
			g.finish(false, now)
			return false, 0
		}
	}
	for _, n := range open {
		g.revealFrom(n)
	}
	if g.cleared() {
		e, _ := g.finish(true, now)
		return true, e
	}
	return false, 0
}

func (g *gwmGame) toggleFlag(i int) {
	if g.status == gwmWon || g.status == gwmLost || g.board[i].revealed {
		return
	}
	g.board[i].flagged = !g.board[i].flagged
}

// tick is the 200ms interval: seconds = min(999, floor(elapsed)).
func (g *gwmGame) tick(now time.Time) {
	if g.status == gwmPlaying && !g.started.IsZero() {
		g.seconds = min(999, int(now.Sub(g.started).Seconds()))
	}
}

// ---- best times (minesweeperScores.ts) ----

type gwmBestTime struct {
	Seconds int    `json:"seconds"`
	Name    string `json:"name"`
}

var gwmNoTime = gwmBestTime{Seconds: 999, Name: "Anonymous"}

// gwmScoresFile is where the best times persist (localStorage
// alma-minesweeper-best-times in Electron). Tests point it elsewhere.
var gwmScoresFile = func() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "minesweeper-best-times.json")
}

func gwmEmptyTimes() map[string]gwmBestTime {
	return map[string]gwmBestTime{"beginner": gwmNoTime, "intermediate": gwmNoTime, "expert": gwmNoTime}
}

func gwmLoadTimes() map[string]gwmBestTime {
	t := gwmEmptyTimes()
	path := gwmScoresFile()
	if path == "" {
		return t
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if raw = c3MineImport(path); raw == nil { // c3_mine_import.go: Electron's localStorage, once
			return t
		}
	}
	var got map[string]gwmBestTime
	if json.Unmarshal(raw, &got) != nil {
		return t // a corrupt entry is not worth losing the game over
	}
	for k, v := range got {
		if _, ok := t[k]; ok {
			t[k] = v
		}
	}
	return t
}

func gwmSaveTimes(t map[string]gwmBestTime) {
	path := gwmScoresFile()
	if path == "" {
		return
	}
	if b, err := json.Marshal(t); err == nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, b, 0o644)
	}
}

// ---- shared window state ----

type gwmMineState struct {
	game     *gwmGame
	menuOpen bool
	// menuCloseAt is when the open Game menu closes: the title button's
	// onBlur closes it 120ms after a press elsewhere or the window's blur.
	menuCloseAt time.Time
	blurHooked  map[*mygo.Window]bool
	times       map[string]gwmBestTime

	win, help, scores, record *mygo.Window
	opening                   map[string]bool

	helpTopic  int
	recLevel   string
	recSeconds int
	recName    string

	// fit remembers the content size each window was last given.
	fit map[string][2]int

	// pressing is a square held down last frame (the face gasps).
	pressing bool
}

var gwmMS = &gwmMineState{opening: map[string]bool{}, fit: map[string][2]int{}}

func (s *gwmMineState) ensure() {
	if s.game == nil {
		s.game = gwmNewGame("beginner")
	}
	if s.times == nil {
		s.times = gwmLoadTimes()
	}
}

// invalidate redraws every Minesweeper window: they all read this state.
func (s *gwmMineState) invalidate() {
	for _, w := range []*mygo.Window{s.win, s.help, s.scores, s.record} {
		if w != nil {
			w.Invalidate()
		}
	}
}

func (s *gwmMineState) isRecord(level string, secs int) bool {
	s.ensure()
	return secs < s.times[level].Seconds
}

func (s *gwmMineState) recordTime(level string, secs int, name string) {
	s.ensure()
	s.times[level] = gwmBestTime{Seconds: secs, Name: name}
	gwmSaveTimes(s.times)
	s.invalidate()
}

func (s *gwmMineState) resetTimes() {
	s.times = gwmEmptyTimes()
	gwmSaveTimes(s.times)
	s.invalidate()
}

// ---- windows (electron/main.ts minesweeper-*) ----

// gwmOnMain runs fn outside the current frame, on the UI thread; headless
// (no main window) it does nothing, as openSettingsWindow.
func gwmOnMain(fn func()) {
	if gwmApp == nil || gwmApp.win == nil {
		return
	}
	go gwmApp.win.Update(fn)
}

func gwmMineWindow(title string, w, h int, view func(c *ui.Context)) *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
		Title: title, Width: w, Height: h, UseContentSize: true,
		Frameless: true, DisableResize: true, DisableMaximize: true, DisableFullScreen: true,
		BackgroundColor: "#c0c0c0",
		Content:         ui.View(view),
	})
}

// gwmOpenOne opens the window kind once, focusing it when it is open.
func gwmOpenOne(kind string, slot **mygo.Window, mk func() *mygo.Window) {
	s := gwmMS
	if *slot != nil {
		w := *slot
		gwmOnMain(func() { w.Show(); w.Focus() })
		return
	}
	if s.opening[kind] {
		return
	}
	s.opening[kind] = true
	gwmOnMain(func() {
		s.opening[kind] = false
		if *slot != nil {
			return
		}
		w := mk()
		*slot = w
		delete(s.fit, kind)
		w.OnClosed(func() {
			if *slot == w {
				*slot = nil
			}
		})
	})
}

// gwmMineOpen is minesweeper:open — 200×296 to start, then fit.
func gwmMineOpen() {
	s := gwmMS
	s.ensure()
	gwmOpenOne("main", &s.win, func() *mygo.Window {
		d := s.game.dims()
		return gwmMineWindow("Minesweeper", d.cols*gwmCell+22, d.rows*gwmCell+117, func(c *ui.Context) { gwmMineView(c, s.win) })
	})
}

func gwmMineOpenHelp() {
	gwmOpenOne("help", &gwmMS.help, func() *mygo.Window {
		return gwmMineWindow("Minesweeper Help", 310, 290, func(c *ui.Context) { gwmMineHelpView(c, gwmMS.help) })
	})
}

func gwmMineOpenScores() {
	gwmOpenOne("scores", &gwmMS.scores, func() *mygo.Window {
		return gwmMineWindow(i18n.T("minesweeper.bestTimes", "Best Times"), 230, 120, func(c *ui.Context) { gwmMineScoresView(c, gwmMS.scores) })
	})
}

// gwmMineOpenRecord is minesweeper:open-record: any open record window
// goes first, then a fresh one for this level and time.
func gwmMineOpenRecord(level string, secs int) {
	s := gwmMS
	s.recLevel, s.recSeconds, s.recName = level, secs, "Anonymous"
	gwmOnMain(func() {
		if old := s.record; old != nil {
			s.record = nil
			old.Destroy()
		}
		var w *mygo.Window
		w = gwmMineWindow(i18n.T("minesweeper.congratulations", "Congratulations"), 220, 130, func(c *ui.Context) { gwmMineRecordView(c, w) })
		s.record = w
		delete(s.fit, "record")
		w.OnClosed(func() {
			if s.record == w {
				s.record = nil
			}
		})
	})
}

// gwmFitWindow is minesweeper:resize / the aux windows' fit: give w the
// content size of root (clamped), as the ResizeObserver on scrollWidth.
func gwmFitWindow(kind string, w *mygo.Window, root ui.Element, minW, maxW, minH, maxH int) {
	if w == nil {
		return
	}
	r := root.LayoutBounds()
	if r.W <= 0 || r.H <= 0 {
		return
	}
	cw := min(max(int(math.Ceil(float64(r.W))), minW), maxW)
	ch := min(max(int(math.Ceil(float64(r.H))), minH), maxH)
	if got := gwmMS.fit[kind]; got == [2]int{cw, ch} {
		return
	}
	gwmMS.fit[kind] = [2]int{cw, ch}
	go w.SetContentSize(cw, ch)
}

// ---- shared pieces ----

func gwmText(c *ui.Context, s string, size float32, col ui.Color) ui.Element {
	return ui.Text(c, s).Font(gwmTahoma).FontSize(size).TextColor(col).NoWrap()
}

// gwmWrapText is gwmText at 11px black that wraps (text wraps unless
// NoWrap; Element.Wrap is flex-wrap, for children).
func gwmWrapText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).Font(gwmTahoma).FontSize(11).TextColor(gwmBlack)
}

// gwmBevelButton is a .mine-raised button: raised, sunken while pressed.
func gwmBevelButton(c *ui.Context, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Background(gwmSurface).Label(label).Disabled(disabled).FocusRing(false).
		Justify(ui.Center).AlignItems(ui.Center)
	gwmRaised(b, gwmW98, b.Pressed() && !disabled)
	return b
}

// gwmTitleBar is the navy bar: icon, title, the buttons; it drags w.
func gwmTitleBar(c *ui.Context, title string, size, icon float32, buttons func()) {
	ui.Row(c).Background(gwmNavy).Padding(1, 2, 1, 3).AlignItems(ui.Center).Justify(ui.SpaceBetween).DragWindow().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Image(c, gwmSprMineApp).Size(icon, icon)
			gwmText(c, title, size, gwmWhite).Bold()
		})
		ui.Row(c).Gap(2).AlignItems(ui.Center).Children(buttons)
	})
}

func gwmTitleButton(c *ui.Context, glyph *ui.SVG, label string, disabled bool) bool {
	b := gwmBevelButton(c, label, disabled).Size(16, 14)
	b.Children(func() { ui.Image(c, glyph).Size(8, 8) })
	return b.Clicked() && !disabled
}

// gwmShell is the root of every Minesweeper window: silver, raised,
// padding 2, fit-content, Tahoma.
func gwmShell(c *ui.Context, width float32, body func()) ui.Element {
	root := ui.Column(c).Absolute().Left(0).Top(0).Background(gwmSurface).Padding(2).Font(gwmTahoma).TextColor(gwmBlack)
	if width > 0 {
		root.Width(width)
	}
	gwmRaised(root, gwmW98, false)
	return root.Children(body)
}

// ---- the game window ----

func gwmMood(g *gwmGame, pressing bool) int {
	switch {
	case g.status == gwmLost:
		return gwmMoodDead
	case g.status == gwmWon:
		return gwmMoodCool
	case pressing:
		return gwmMoodGasp
	}
	return gwmMoodSmile
}

// gwmCounter is Counter: three seven-segment digits in a field well.
func gwmCounter(c *ui.Context, v int) {
	v = min(max(v, -99), 999)
	var text string
	if v < 0 {
		text = "-" + gwmPad(-v, 2)
	} else {
		text = gwmPad(v, 3)
	}
	gwmField(ui.Box(c).Padding(1)).Children(func() {
		ui.Row(c).Background(gwmBlack).Padding(1, 2).Gap(1).Children(func() {
			for i := 0; i < len(text); i++ {
				ui.Image(c.Key(i), gwmSprDigits[text[i]]).Size(13, 23)
			}
		})
	})
}

func gwmPad(n, w int) string {
	s := strings.Repeat("0", w) + itoaGwm(n)
	return s[len(s)-max(w, len(itoaGwm(n))):]
}

func itoaGwm(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// gwmMineView is MinesweeperWindow + Minesweeper.
func gwmMineView(c *ui.Context, w *mygo.Window) {
	s := gwmMS
	s.ensure()
	g := s.game
	now := c.Now()
	if g.status == gwmPlaying {
		g.tick(now)
		c.After(200 * time.Millisecond)
	}
	if c.Shortcut(0, ui.KeyEscape) && w != nil {
		w.Close()
	}
	gwmMineMenuTimers(c, s, w, now)
	var gameBtn ui.Element
	root := gwmShell(c, 0, func() {
		gwmTitleBar(c, "Minesweeper", 12, 15, func() {
			if gwmTitleButton(c.Key("min"), gwmGlyphMin, "minimize", false) && w != nil {
				w.Minimize()
			}
			// Maximise is drawn disabled: the board is a fixed size.
			gwmTitleButton(c.Key("max"), gwmGlyphMax, "maximize", true)
			if gwmTitleButton(c.Key("close"), gwmGlyphClose, "close", false) && w != nil {
				w.Close()
			}
		})
		gameBtn = gwmMineBoard(c, s, now)
	})
	if s.menuOpen {
		gwmMineMenu(c, s, gameBtn)
	}
	gwmFitWindow("main", w, root, 160, 1400, 160, 1000)
}

func gwmMineBoard(c *ui.Context, s *gwmMineState, now time.Time) (gameBtn ui.Element) {
	g := s.game
	d := g.dims()
	pressing := false
	ui.Column(c).Background(gwmSurface).Padding(0, 3, 3, 3).Children(func() {
		// The Game menu and Help.
		ui.Row(c).Gap(2).Margin(1, 0, 2, 0).Children(func() {
			gameBtn = ui.ButtonBase(c.Key("game")).Padding(1, 6).FocusRing(false)
			fg := gwmBlack
			if s.menuOpen {
				gameBtn.Background(gwmNavy)
				fg = gwmWhite
			}
			gameBtn.Children(func() {
				gwmText(c, "G", 11, fg).Underline()
				gwmText(c, "ame", 11, fg)
			})
			if gameBtn.Clicked() {
				s.menuOpen = !s.menuOpen
				s.menuCloseAt = time.Time{}
			}
			help := ui.ButtonBase(c.Key("help")).Padding(1, 6).FocusRing(false)
			help.Children(func() {
				gwmText(c, "H", 11, gwmBlack).Underline()
				gwmText(c, "elp", 11, gwmBlack)
			})
			if help.Clicked() {
				gwmMineOpenHelp()
			}
		})
		panel := ui.Column(c).Padding(4)
		gwmRaised(panel, gwmW98, false)
		panel.Children(func() {
			head := ui.Row(c).Padding(5).Margin(0, 0, 6, 0).AlignItems(ui.Center)
			gwmField(head).Children(func() {
				ui.Row(c).Grow(1).Basis(0).Justify(ui.Start).Children(func() { gwmCounter(c.Key("left"), d.mines-g.flags()) })
				face := gwmBevelButton(c.Key("face"), "New game", false).Size(26, 26)
				// The face reads the press of the previous frame's squares.
				mood := gwmMood(g, s.fieldPressed())
				face.Children(func() { ui.Image(c, gwmSprFace[mood]).Size(17, 17) })
				if face.Clicked() {
					g.reset(g.level)
				}
				ui.Row(c).Grow(1).Basis(0).Justify(ui.End).Children(func() { gwmCounter(c.Key("right"), g.seconds) })
			})
			field := ui.Row(c).Padding(2).Justify(ui.Center)
			gwmField(field).Children(func() {
				ui.Column(c).Children(func() {
					for y := 0; y < d.rows; y++ {
						ui.Row(c.Key(y)).Children(func() {
							for x := 0; x < d.cols; x++ {
								i := y*d.cols + x
								if gwmMineSquare(c.Key(i), s, i, now) {
									pressing = true
								}
							}
						})
					}
				})
			})
		})
	})
	s.pressing = pressing
	return gameBtn
}

func (s *gwmMineState) fieldPressed() bool { return s.pressing }

// gwmMineSquare draws square i and handles its clicks; it reports a press.
func gwmMineSquare(c *ui.Context, s *gwmMineState, i int, now time.Time) bool {
	g := s.game
	cell := g.board[i]
	b := ui.ButtonBase(c).Size(gwmCell, gwmCell).FocusRing(false).Justify(ui.Center).AlignItems(ui.Center).Label("square")
	down := b.Pressed()
	bg := gwmSurface
	if cell.detonated {
		bg = gwmRed
	}
	b.Background(bg)
	if cell.revealed {
		b.InsetShadow(1, 1, 0, 0, gwmShadowC)
	} else {
		gwmRaised(b, gwmW98, down)
	}
	b.Children(func() {
		switch {
		case cell.revealed && cell.mine:
			ui.Image(c, gwmSprMine).Size(13, 13)
		case cell.revealed && cell.adjacent > 0:
			ui.Text(c, itoaGwm(cell.adjacent)).Font(gwmTahoma).FontSize(11).FontWeight(700).LineHeight(1).TextColor(gwmNumberColors[cell.adjacent])
		case !cell.revealed && cell.flagged && cell.wrongFlag:
			ui.Image(c, gwmSprWrongFlag).Size(13, 13)
		case !cell.revealed && cell.flagged:
			ui.Image(c, gwmSprFlag).Size(13, 13)
		}
	})
	var won bool
	var elapsed int
	switch {
	case b.RightClicked():
		g.toggleFlag(i)
	case b.MiddleClicked(), b.DoubleClicked():
		// onAuxClick (button 1) and onDoubleClick both chord.
		won, elapsed = g.chord(i, now)
	case b.Clicked():
		won, elapsed = g.reveal(i, now)
	}
	if won && s.isRecord(g.level, elapsed) {
		gwmMineOpenRecord(g.level, elapsed)
	}
	return down
}

// gwmMineMenuBlurDelay is the setTimeout of the Game button's onBlur.
const gwmMineMenuBlurDelay = 120 * time.Millisecond

// gwmMineMenuTimers closes the Game menu once its blur delay ran out, and
// hooks w's blur (the button loses the focus with the window).
func gwmMineMenuTimers(c *ui.Context, s *gwmMineState, w *mygo.Window, now time.Time) {
	if w != nil && !s.blurHooked[w] {
		if s.blurHooked == nil {
			s.blurHooked = map[*mygo.Window]bool{}
		}
		s.blurHooked[w] = true
		w.OnBlur(func() {
			w.Update(func() {
				if s.menuOpen && s.menuCloseAt.IsZero() {
					s.menuCloseAt = time.Now().Add(gwmMineMenuBlurDelay)
				}
			})
		})
		w.OnClosed(func() { delete(s.blurHooked, w) })
	}
	if !s.menuOpen {
		s.menuCloseAt = time.Time{}
		return
	}
	if s.menuCloseAt.IsZero() {
		return
	}
	if !now.Before(s.menuCloseAt) {
		s.menuOpen, s.menuCloseAt = false, time.Time{}
		return
	}
	c.After(s.menuCloseAt.Sub(now))
}

// gwmMineMenu is the Game dropdown, under its title, above the panel.
func gwmMineMenu(c *ui.Context, s *gwmMineState, gameBtn ui.Element) {
	r := gameBtn.LayoutBounds()
	ui.Overlay(c, func() {
		menu := ui.Column(c.Key("gwm-menu")).Absolute().Left(r.X).Top(r.Y + r.H).Background(gwmSurface).Padding(2).MinWidth(108)
		gwmRaised(menu, gwmW98, false)
		menu.Children(func() {
			for _, l := range gwmLevelOrder {
				row := ui.ButtonBase(c.Key(l)).FillWidth().Padding(2, 6).Gap(6).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false)
				fg := gwmBlack
				if row.Hovered() {
					row.Background(gwmNavy)
					fg = gwmWhite
				}
				row.Children(func() {
					bullet := ""
					if s.game.level == l {
						bullet = "•"
					}
					gwmText(c, bullet, 11, fg).Width(8)
					gwmText(c, i18n.T("minesweeper.levels."+l, gwmTitle(l)), 11, fg)
				})
				// onMouseDown: it acts as the press goes down.
				if row.Pressed() {
					s.game.reset(l)
					s.menuOpen = false
				}
			}
			ui.Box(c).FillWidth().Height(1).Background(gwmShadowC).Margin(2, 0)
			best := ui.ButtonBase(c.Key("best")).FillWidth().Padding(2, 6, 2, 20).Justify(ui.Start).FocusRing(false)
			best.Children(func() { gwmText(c, i18n.T("minesweeper.bestTimesMenu", "Best Times..."), 11, gwmBlack) })
			if best.Pressed() {
				s.menuOpen = false
				gwmMineOpenScores()
			}
		})
		// The title button's blur: a press anywhere else closes it
		// 120ms later (the press itself goes on to what it hit).
		if menu.PressedOutside() && !gameBtn.Hovered() && s.menuCloseAt.IsZero() {
			s.menuCloseAt = c.Now().Add(gwmMineMenuBlurDelay)
			c.After(gwmMineMenuBlurDelay)
		}
	})
}

func gwmTitle(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ---- dialogs (minesweeperDialogs.tsx, standalone) ----

func gwmDialog(c *ui.Context, w *mygo.Window, title string, width float32, onClose func(), body func()) ui.Element {
	return gwmShell(c, width, func() {
		gwmTitleBar(c, title, 11, 13, func() {
			if gwmTitleButton(c.Key("close"), gwmGlyphClose, "Close", false) {
				onClose()
			}
		})
		ui.Column(c).FillWidth().Padding(8).Children(body)
	})
}

func gwmDialogButton(c *ui.Context, label string) bool {
	b := gwmBevelButton(c, label, false).Padding(3, 14)
	b.Children(func() { gwmText(c, label, 11, gwmBlack) })
	return b.Clicked()
}

func gwmCloseWin(w *mygo.Window) {
	if w != nil {
		w.Close()
	}
}

func gwmMineScoresView(c *ui.Context, w *mygo.Window) {
	s := gwmMS
	s.ensure()
	root := gwmDialog(c, w, i18n.T("minesweeper.bestTimes", "Best Times"), 230, func() { gwmCloseWin(w) }, func() {
		// The table: label, seconds right-aligned, name.
		var lw, sw float32
		labels := map[string]string{}
		secs := map[string]string{}
		for _, l := range gwmLevelOrder {
			labels[l] = i18n.T("minesweeper.levels."+l, gwmTitle(l)) + ":"
			secs[l] = gwmSecondsLabel(s.times[l].Seconds)
			x, _ := c.MeasureText(0, ui.Span{Text: labels[l], Font: gwmTahoma, Size: 11})
			y, _ := c.MeasureText(0, ui.Span{Text: secs[l], Font: gwmTahoma, Size: 11})
			lw, sw = max(lw, x), max(sw, y)
		}
		ui.Column(c).Margin(0, 0, 10, 0).Children(func() {
			for _, l := range gwmLevelOrder {
				ui.Row(c.Key(l)).AlignItems(ui.Center).Children(func() {
					gwmText(c, labels[l], 11, gwmBlack).Width(lw+0.5).Padding(1, 0)
					ui.Row(c).Width(sw+12.5).Padding(1, 6).Justify(ui.End).Children(func() { gwmText(c, secs[l], 11, gwmBlack) })
					gwmText(c, s.times[l].Name, 11, gwmBlack).Padding(1, 0)
				})
			}
		})
		ui.Row(c).Gap(6).Justify(ui.Center).Children(func() {
			if gwmDialogButton(c.Key("reset"), i18n.T("minesweeper.resetScores", "Reset Scores")) {
				s.resetTimes()
			}
			if gwmDialogButton(c.Key("ok"), i18n.T("common.ok", "OK")) {
				gwmCloseWin(w)
			}
		})
	})
	gwmFitWindow("scores", w, root, 140, 900, 80, 800)
}

func gwmSecondsLabel(n int) string {
	if n == 1 {
		return i18n.T("minesweeper.seconds_one", "{{count}} second", "count", n)
	}
	return i18n.T("minesweeper.seconds_other", "{{count}} seconds", "count", n)
}

func gwmMineRecordView(c *ui.Context, w *mygo.Window) {
	s := gwmMS
	submit := func(name string) {
		s.recordTime(s.recLevel, s.recSeconds, name)
		gwmMineOpenScores()
		gwmCloseWin(w)
	}
	lvl := strings.ToLower(i18n.T("minesweeper.levels."+s.recLevel, gwmTitle(s.recLevel)))
	root := gwmDialog(c, w, i18n.T("minesweeper.congratulations", "Congratulations"), 220, func() { submit(s.recName) }, func() {
		gwmWrapText(c, i18n.T("minesweeper.fastestTime", "You have the fastest time for {{level}} level.", "level", lvl)).FillWidth().Margin(0, 0, 6, 0)
		gwmWrapText(c, i18n.T("minesweeper.enterName", "Please enter your name:")).FillWidth().Margin(0, 0, 4, 0)
		in := ui.TextInputBase(c.Key("name"), &s.recName).FillWidth().Background(gwmWhite).Padding(2, 3).
			Font(gwmTahoma).FontSize(11).TextColor(gwmBlack).Margin(0, 0, 10, 0).AutoFocus()
		gwmField(in)
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 {
				submit(gwmTrimName(s.recName))
				return true
			}
			return false
		})
		ui.Row(c).Justify(ui.Center).Children(func() {
			if gwmDialogButton(c.Key("ok"), i18n.T("common.ok", "OK")) {
				submit(gwmTrimName(s.recName))
			}
		})
	})
	gwmFitWindow("record", w, root, 140, 900, 80, 800)
}

func gwmTrimName(n string) string {
	if t := strings.TrimSpace(n); t != "" {
		return t
	}
	return "Anonymous"
}

type gwmTopic struct {
	title string
	body  []string
}

// gwmTopics are HelpWindow's TOPICS (English only, as in Electron).
var gwmTopics = []gwmTopic{
	{"The object of the game", []string{
		"The object of Minesweeper is to find every mine on the board without uncovering any of them.",
		"Uncover a square that holds a mine and the game is over.",
	}},
	{"Playing the game", []string{
		"Click a square to uncover it. A number tells you how many mines touch that square, counting all eight neighbours.",
		"A square with no number has no mines beside it, so the squares around it open automatically.",
	}},
	{"Marking mines", []string{
		"Right-click a square to plant a flag on a mine you are sure of. The counter on the left goes down by one for each flag.",
		"Right-click a flag again to take it back.",
	}},
	{"Opening several squares", []string{
		"Double-click a number when you have already flagged that many mines around it, and every remaining square beside it opens at once.",
		"If one of your flags is wrong, this ends the game — the flags have to be right.",
	}},
	{"Choosing a difficulty", []string{
		"The Game menu offers Beginner (9 by 9, 10 mines), Intermediate (16 by 16, 40 mines) and Expert (30 by 16, 99 mines).",
		"Your fastest time on each is kept under Game, Best Times.",
	}},
	{"The timer", []string{
		"The counter on the right starts when you uncover your first square and stops when the game ends.",
		"The first square you open is never a mine, so nothing is lost by starting quickly.",
	}},
}

func gwmMineHelpView(c *ui.Context, w *mygo.Window) {
	s := gwmMS
	root := gwmDialog(c, w, "Minesweeper Help", 310, func() { gwmCloseWin(w) }, func() {
		ui.Row(c).Gap(6).Height(232).AlignItems(ui.Stretch).Children(func() {
			list := ui.Scroll(c.Key("list")).Width(116).Background(gwmWhite).Padding(2)
			gwmField(list).Children(func() {
				for i, t := range gwmTopics {
					row := ui.ButtonBase(c.Key(i)).FillWidth().Padding(2, 3).Justify(ui.Start).FocusRing(false)
					fg := gwmBlack
					if s.helpTopic == i {
						row.Background(gwmNavy)
						fg = gwmWhite
					}
					row.Children(func() { ui.Text(c, t.title).Font(gwmTahoma).FontSize(11).TextColor(fg).TextAlign(ui.Start) })
					if row.Clicked() {
						s.helpTopic = i
					}
				}
			})
			pane := ui.Scroll(c.Key("pane")).Grow(1).Basis(0).MinWidth(0).Background(gwmWhite).Padding(6)
			gwmField(pane).Children(func() {
				t := gwmTopics[min(s.helpTopic, len(gwmTopics)-1)]
				gwmWrapText(c, t.title).Bold().Margin(0, 0, 6, 0)
				for i, line := range t.body {
					ui.Text(c.Key(i), line).Font(gwmTahoma).FontSize(11).TextColor(gwmBlack).LineHeight(1.35).Margin(0, 0, 6, 0)
				}
			})
		})
		ui.Row(c).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			if gwmDialogButton(c.Key("ok"), "OK") {
				gwmCloseWin(w)
			}
		})
	})
	gwmFitWindow("help", w, root, 140, 900, 80, 800)
}
