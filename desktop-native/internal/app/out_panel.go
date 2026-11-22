package app

// The Outputs and Subtasks panel, beside a chat (Alma's and a herdr
// agent's alike): the files the conversation wrote or edited, newest first
// and grouped by day, with a preview of the one picked and a way to attach
// it to the composer; and the subagents it started, each with its state.

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const outPanelW = 300

var outIPanel = lucide(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>`)

// outFile is one file the conversation wrote or edited.
type outFile struct {
	path     string // as the agent named it
	abs      string // the file on this computer, "" when it is not here
	rel      string // as shown: relative to the chat's folder when inside it
	at       time.Time
	add, del int
	line     int    // the first line changed
	content  string // what the last Write wrote, for the preview
	msgID    string // Alma: the message that last touched it
	written  bool
}

// outTask is one subagent the conversation started.
type outTask struct {
	id, title, kind string
	running, failed bool
	at              time.Time
	open            func()
}

// outCallRes is what one tool call changed.
type outCallRes struct {
	files   []hdcChangedFile
	content string // a Write's content
}

func outEval(call *herdr.ToolCall) outCallRes {
	var h hdcChanges
	h.add(call)
	r := outCallRes{files: h.files}
	if strings.EqualFold(call.Name, "write") && len(h.files) > 0 {
		r.content, _ = hdcStr(call.Input["content"])
	}
	return r
}

// outMemo keeps each call's result, so a long chat's line diffs are not
// worked out again in every frame; sig changes when the call does.
type outMemo struct {
	m    map[string]outMemoE
	seen map[string]bool
}

type outMemoE struct {
	sig int
	res outCallRes
}

func (o *outMemo) eval(key string, sig int, call func() *herdr.ToolCall) outCallRes {
	if o.m == nil {
		o.m = map[string]outMemoE{}
	}
	if o.seen == nil {
		o.seen = map[string]bool{}
	}
	o.seen[key] = true
	if e, ok := o.m[key]; ok && e.sig == sig {
		return e.res
	}
	r := outEval(call())
	o.m[key] = outMemoE{sig: sig, res: r}
	return r
}

// sweep forgets the calls not asked for since the last sweep.
func (o *outMemo) sweep() {
	for k := range o.m {
		if !o.seen[k] {
			delete(o.m, k)
		}
	}
	clear(o.seen)
}

// outCollector gathers files from tool calls and replies in conversation
// order; a file is one file however it was named (cwd, home).
type outCollector struct {
	cwd, home string
	files     []outFile
	at        map[string]int
}

// slot is path's entry, made when it is new.
func (o *outCollector) slot(path string) (i int, isNew bool) {
	if o.at == nil {
		o.at = map[string]int{}
	}
	key := hdcResolvePath(path, o.cwd, o.home)
	if key == "" {
		key = path
	}
	i, ok := o.at[key]
	if !ok {
		i = len(o.files)
		o.at[key] = i
		o.files = append(o.files, outFile{path: path})
	}
	return i, !ok
}

// link records a file a reply linked, at t, unless a call or an earlier
// reply already did.
func (o *outCollector) link(abs string, t time.Time, msgID string) {
	if i, isNew := o.slot(abs); isNew {
		o.files[i].at, o.files[i].msgID = t, msgID
	}
}

// add records what a call changed, at t; a later call moves the file up.
func (o *outCollector) add(r outCallRes, t time.Time, msgID string) {
	for _, f := range r.files {
		i, _ := o.slot(f.path)
		x := &o.files[i]
		x.add += f.add
		x.del += f.del
		if f.line > 0 {
			x.line = f.line
		}
		if !t.IsZero() {
			x.at = t
		}
		if r.content != "" {
			x.content, x.written = r.content, true
		}
		if msgID != "" {
			x.msgID = msgID
		}
	}
}

// list is the files newest first, each resolved against cwd when local.
func (o *outCollector) list(cwd string, local bool) []outFile {
	home := hdcHome()
	out := make([]outFile, len(o.files))
	for i, f := range o.files {
		f.rel = hdcRelPath(f.path, cwd)
		if local {
			if x := hdcResolvePath(f.path, cwd, home); x != "" && hdcIsFile(x) {
				f.abs = x
			}
		}
		out[len(o.files)-1-i] = f
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	return out
}

// outPanelSt is one panel's own state.
type outPanelSt struct {
	tab    int    // 0 outputs, 1 subtasks
	sel    string // the picked file's path; "" is the newest
	scroll ui.ScrollState

	// What was read last, and the signature of the calls it came from.
	memo  outMemo
	links outLinkMemo
	built bool
	sig   uint64
	files []outFile
	tasks []outTask
}

// outOps is what the panel can do with a file.
type outOps struct {
	attach func(f outFile) // nil when there is no composer to attach to
	reveal func(f outFile) // nil when files are not on this computer
}

// outPanel draws the panel's contents, filling the box it is given.
func (a *App) outPanel(c *ui.Context, p *theme.Palette, st *outPanelSt, files []outFile, tasks []outTask, ops outOps) {
	ui.Column(c.Key("out-panel")).Grow(1).FillWidth().FillHeight().MinHeight(0).Padding(9.75, 9.75, 0, 9.75).Gap(9.75).Children(func() {
		labels := []string{
			outCount(i18n.T("outputs.files", "Outputs"), len(files)),
			outCount(i18n.T("outputs.subtasks", "Subtasks"), len(tasks)),
		}
		ui.Row(c.Key("seg")).FillWidth().Shrink(0).Children(func() {
			if i := hdcSegments(c, p, "out-seg", i18n.T("outputs.title", "Outputs"), labels, nil, st.tab, true); i >= 0 {
				st.tab = i
			}
		})
		if st.tab == 1 {
			a.outTasks(c, p, st, tasks)
			return
		}
		a.outFiles(c, p, st, files, ops)
	})
}

func outCount(label string, n int) string {
	if n == 0 {
		return label
	}
	return label + " " + strconv.Itoa(n)
}

func outEmpty(c *ui.Context, p *theme.Palette, text string) {
	ui.Column(c.Key("empty")).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 0, 40, 0).Children(func() {
		ui.Text(c, text).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
	})
}

func (a *App) outFiles(c *ui.Context, p *theme.Palette, st *outPanelSt, files []outFile, ops outOps) {
	if len(files) == 0 {
		outEmpty(c, p, i18n.T("outputs.noFiles", "No files yet"))
		return
	}
	sel := 0
	for i, f := range files {
		if f.path == st.sel {
			sel = i
		}
	}
	a.outPreview(c, p, files[sel], ops)
	now := time.Now()
	ui.Scroll(c.Key("out-files")).Grow(1).FillWidth().MinHeight(0).TrackScroll(&st.scroll).Children(func() {
		ui.Column(c).FillWidth().Padding(0, 0, 9.75, 0).Children(func() {
			day := ""
			for i, f := range files {
				if d := outDay(f.at, now); d != day {
					day = d
					ui.Text(c.Key("day:"+d), d).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground).
						Padding(9.75, 6.5, 4.875, 6.5)
				}
				a.outFileRow(c.Key("f:"+f.path), p, st, f, i == sel)
			}
		})
	})
}

// outDay is the heading a file's day is listed under.
func outDay(t time.Time, now time.Time) string {
	if t.IsZero() {
		return i18n.T("outputs.earlier", "Earlier")
	}
	t = t.Local()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return i18n.T("herdr.sidebar.today", "Today")
	case !t.Before(today.AddDate(0, 0, -1)):
		return i18n.T("herdr.sidebar.yesterday", "Yesterday")
	case t.Year() == now.Year():
		return t.Format("1/2")
	}
	return t.Format("2006/1/2")
}

func (a *App) outFileRow(c *ui.Context, p *theme.Palette, st *outPanelSt, f outFile, on bool) {
	name := filepath.Base(f.rel)
	dir := strings.TrimSuffix(filepath.Dir(f.rel), "/")
	if dir == "." {
		dir = ""
	}
	b := ui.ButtonBase(c).FillWidth().Height(42).Padding(0, 6.5).Gap(9.75).Radius(8).AlignItems(ui.Center).Label(name)
	switch {
	case on:
		b.Background(p.Foreground.Alpha(.06))
	case b.Hovered():
		b.Background(p.Foreground.Alpha(.035))
	}
	b.Transition(colorFade(hoverDuration))
	if b.Clicked() {
		st.sel = f.path
	}
	b.Children(func() {
		a.outIcon(c, p, f, 29.25)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, name).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			if dir != "" {
				ui.Text(c, dir).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			}
		})
		if !f.at.IsZero() {
			ui.Text(c, f.at.Local().Format("15:04")).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground).Shrink(0)
		}
	})
}

// outKind sorts a file into the families its badge is tinted by.
func outKind(name string) (label string, kind int) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	label = strings.ToUpper(ext)
	if len(label) > 4 {
		label = label[:4]
	}
	if label == "" {
		label = "TXT"
	}
	switch ext {
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "heic":
		return label, 1
	case "html", "htm", "css", "scss", "vue", "svelte":
		return label, 2
	case "go", "ts", "tsx", "js", "jsx", "mjs", "py", "rs", "swift", "kt", "java", "c", "cc", "cpp", "h", "rb", "sh", "php", "lua", "zig":
		return label, 3
	case "json", "yaml", "yml", "toml", "xml", "csv", "sql", "lock":
		return label, 4
	}
	return label, 0
}

func outTint(p *theme.Palette, kind int) ui.Color {
	switch kind {
	case 1:
		return ui.Hex("#14b8a6")
	case 2:
		return ui.Hex("#f97316")
	case 3:
		return ui.Hex("#3b82f6")
	case 4:
		return ui.Hex("#eab308")
	}
	return p.MutedForeground
}

// outBadge is the file's type, as a tinted square with its extension.
func outBadge(c *ui.Context, p *theme.Palette, name string, size float32) {
	label, kind := outKind(name)
	tint := outTint(p, kind)
	fg := tint
	if kind == 4 && !p.Dark {
		fg = ui.Hex("#a16207")
	}
	fs := float32(8.5)
	if len(label) > 3 {
		fs = 7.5
	}
	ui.Box(c.Key("badge")).Size(size, size).Shrink(0).Radius(7).Background(tint.Alpha(.13)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Font(theme.FontMono).FontSize(fs).FontWeight(600).TextColor(fg)
	})
}

// ---- the preview card ----

type outImg struct {
	img  ui.ImageSource
	done bool
}

var (
	outImgsMu sync.Mutex
	outImgs   = map[string]*outImg{}
)

// outImage is a local picture, read in the background; nil until it is.
func (a *App) outImage(abs string) ui.ImageSource {
	fi, err := os.Stat(abs)
	if err != nil || fi.Size() > 16<<20 {
		return nil
	}
	key := abs + "\x00" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
	outImgsMu.Lock()
	e := outImgs[key]
	if e == nil {
		e = &outImg{}
		outImgs[key] = e
		go func() {
			b, err := os.ReadFile(abs)
			var img ui.ImageSource
			if err == nil {
				img, _ = ui.DecodeImage(b)
			}
			outImgsMu.Lock()
			e.img, e.done = img, true
			outImgsMu.Unlock()
			a.update(func() {})
		}()
	}
	img := e.img
	outImgsMu.Unlock()
	return img
}

func (a *App) outPreview(c *ui.Context, p *theme.Palette, f outFile, ops outOps) {
	name := filepath.Base(f.rel)
	_, kind := outKind(name)
	card := ui.Column(c.Key("out-card")).FillWidth().Shrink(0).Radius(12).Border(1, p.Border.Alpha(.8)).Clip()
	card.Background(p.Background)
	card.Children(func() {
		// The picture, or the start of what was written.
		var img ui.ImageSource
		if kind == 1 && f.abs != "" && !strings.HasSuffix(strings.ToLower(name), ".svg") {
			img = a.outImage(f.abs)
		}
		switch {
		case img != nil:
			ui.Box(c.Key("pic")).FillWidth().Height(150).Background(p.Muted.Alpha(.5)).Clip().Children(func() {
				ui.Image(c.Key(f.abs), img).FillWidth().FillHeight().Fit(ui.Cover)
			})
		case f.content != "":
			ui.Box(c.Key("txt")).FillWidth().Height(112).Background(p.Muted.Alpha(.45)).Padding(8.125, 9.75).Clip().Children(func() {
				ui.Text(c, outHead(f.content, 9)).Font(theme.FontMono).FontSize(9.75).LineHeight(1.45).TextColor(p.MutedForeground).TextAlign(ui.Start)
			})
		default:
			// Nothing written to show (a file a reply linked): its icon.
			ui.Box(c.Key("ico")).FillWidth().Height(112).Background(p.Muted.Alpha(.45)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				a.outIcon(c.Key(f.path), p, f, 64)
			})
		}
		ui.Column(c.Key("meta")).FillWidth().Padding(9.75, 11.375, 11.375, 11.375).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13).LineHeight(1.35).FontWeight(600).TextColor(p.Foreground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if f.add > 0 {
					ui.Text(c, "+"+strconv.Itoa(f.add)).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(msgGreen(p))
				}
				if f.del > 0 {
					ui.Text(c, "−"+strconv.Itoa(f.del)).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(msgRed(p))
				}
				if !f.at.IsZero() {
					ui.Text(c, f.at.Local().Format("1/2 15:04")).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground)
				}
			})
			if ops.attach == nil && (ops.reveal == nil || f.abs == "") && f.abs == "" {
				return
			}
			ui.Row(c.Key("acts")).FillWidth().Gap(6.5).Margin(8.125, 0, 0, 0).Children(func() {
				if ops.attach != nil {
					if outButton(c.Key("attach"), p, i18n.T("outputs.attach", "Attach"), true).Clicked() {
						ops.attach(f)
					}
				}
				if f.abs != "" {
					if outButton(c.Key("open"), p, i18n.T("herdr.chat.openInEditor", "Open in editor"), false).Clicked() {
						edID, _ := a.edFavorite()
						if err := edOpenAt(edID, f.abs, f.line, 0); err != nil {
							a.showError(err.Error())
						}
					}
				}
				if ops.reveal != nil && f.abs != "" {
					b := ghostIcon{w: 28, radius: 8, icon: 13, fg: p.MutedForeground, hoverFg: p.Foreground}.build(c.Key("reveal"), p, artFIFolderOpen, artRevealLabel())
					if b.Clicked() {
						ops.reveal(f)
					}
				}
			})
		})
	})
}

// outHead is the first n lines of s.
func outHead(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	for i, l := range lines {
		if len(l) > 160 {
			lines[i] = l[:160]
		}
	}
	return strings.Join(lines, "\n")
}

// outButton is the card's action: filled for the main one.
func outButton(c *ui.Context, p *theme.Palette, label string, primary bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).Padding(0, 11.375).Radius(8).Justify(ui.Center).AlignItems(ui.Center).Label(label)
	fg := p.Foreground
	if primary {
		b.Grow(1)
		bg := p.Foreground
		if b.Hovered() {
			bg = p.Foreground.Alpha(.86)
		}
		b.Background(bg)
		fg = p.Background
	} else {
		bg := p.Foreground.Alpha(.06)
		if b.Hovered() {
			bg = p.Foreground.Alpha(.1)
		}
		b.Background(bg)
	}
	b.Transition(colorFade(hoverDuration))
	if b.Pressed() {
		b.Scale(.97, .97)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(fg).SingleLine()
	})
	return b
}

// ---- subtasks ----

func (a *App) outTasks(c *ui.Context, p *theme.Palette, st *outPanelSt, tasks []outTask) {
	if len(tasks) == 0 {
		outEmpty(c, p, i18n.T("outputs.noSubtasks", "No subtasks yet"))
		return
	}
	running := false
	for _, t := range tasks {
		running = running || t.running
	}
	if running {
		c.After(time.Second) // the stopwatches
	}
	ui.Scroll(c.Key("out-tasks")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(0, 0, 9.75, 0).Children(func() {
			for i := range tasks {
				a.outTaskRow(c.Key("t:"+tasks[i].id), p, &tasks[i])
			}
		})
	})
}

func (a *App) outTaskRow(c *ui.Context, p *theme.Palette, t *outTask) {
	b := ui.ButtonBase(c).FillWidth().MinHeight(46).Padding(6.5, 6.5).Gap(9.75).Radius(8).AlignItems(ui.Center).Label(t.title)
	if t.open == nil {
		b.Disabled(true)
	} else if b.Hovered() {
		b.Background(p.Foreground.Alpha(.035))
	}
	b.Transition(colorFade(hoverDuration))
	if b.Clicked() && t.open != nil {
		t.open()
	}
	b.Children(func() {
		ui.Box(c.Key("st")).Size(29.25, 29.25).Shrink(0).Radius(8).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			switch {
			case t.running:
				msgSpin(c, 14, p.MutedForeground)
			case t.failed:
				ui.Icon(c, luCircleX).Size(15, 15).TextColor(msgRed(p))
			default:
				ui.Icon(c, hdciCircleCheck).Size(15, 15).TextColor(msgGreen(p))
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, t.title).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			if t.kind != "" {
				ui.Text(c, t.kind).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
			}
		})
		switch {
		case t.running && !t.at.IsZero():
			ui.Text(c, hdcStopwatch(time.Since(t.at))).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground).Shrink(0)
		case !t.at.IsZero():
			ui.Text(c, t.at.Local().Format("15:04")).FontSize(textXs).LineHeight(lhXs).FontFeatures("tnum").TextColor(p.MutedForeground).Shrink(0)
		}
	})
}

// ---- herdr ----

// outSig folds a value into a running FNV-1a signature.
func outSig(h uint64, s string, n int) uint64 {
	if h == 0 {
		h = 14695981039346656037
	}
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return (h ^ uint64(n)) * 1099511628211
}

// hdcOutputs reads a herdr chat's files and subagents, worked out again
// only when its tool calls change.
func (a *App) hdcOutputs(ps *hdcPaneSt, items []herdr.ChatItem) ([]outFile, []outTask) {
	cwd, local := "", false
	if ps.sel != nil {
		cwd, local = ps.sel.Pane.Cwd, !ps.sel.Remote
	}
	st := &ps.out
	sig := outSig(0, cwd, len(items))
	for i := range items {
		if it := &items[i]; it.Kind == herdr.KindAssistant && local {
			sig = outSig(sig, it.ID, len(it.Text))
		} else if it.Kind == herdr.KindTool && it.Tool != nil {
			n := len(it.Tool.Input) * 4
			if it.Tool.Done {
				n += 2
			}
			if it.Tool.IsError {
				n++
			}
			sig = outSig(sig, it.ID, n)
		}
	}
	if st.built && st.sig == sig {
		return st.files, st.tasks
	}
	home := hdcHome()
	col := outCollector{cwd: cwd, home: home}
	var tasks []outTask
	for i := range items {
		it := &items[i]
		if it.Kind == herdr.KindAssistant && local && cwd != "" {
			// The files the reply links are its outputs too.
			for _, abs := range st.links.links(it.ID, it.Text, cwd, home) {
				col.link(abs, it.Time, "")
			}
			continue
		}
		if it.Kind != herdr.KindTool || it.Tool == nil {
			continue
		}
		t := it.Tool
		if local {
			for _, abs := range hdcSentFiles(t) { // hdc_filecards.go: `alma send file`
				col.link(abs, it.Time, "")
			}
		}
		if hdcIsSubagent(t) {
			title, ok := hdcStr(t.Input["description"])
			if !ok {
				title = t.Summary
			}
			if title == "" {
				title = i18n.T("herdr.subagent.title", "Subagent")
			}
			kind, _ := hdcStr(t.Input["subagent_type"])
			tasks = append(tasks, outTask{id: it.ID, title: title, kind: kind, running: hdcIsRunningSubagent(it), failed: t.IsError,
				at: it.Time, open: func() { a.hdcOpenSubagent(ps, t) }})
			continue
		}
		n := len(t.Input) * 2
		if t.IsError {
			n++
		}
		col.add(st.memo.eval(it.ID, n, func() *herdr.ToolCall { return t }), it.Time, "")
	}
	st.memo.sweep()
	st.links.sweep()
	for i, j := 0, len(tasks)-1; i < j; i, j = i+1, j-1 {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	}
	st.built, st.sig, st.files, st.tasks = true, sig, col.list(cwd, local), tasks
	return st.files, st.tasks
}

const hdcOutPref = "herdr.outputsPanel"

// hdcOutOpen is whether herdr chats show the panel, kept across launches.
func hdcOutOpen() bool { return artPrefBool(hdcOutPref, false) }

// The panel's slide: in on a strong ease-out, out a little faster.
const (
	hdcOutInDur  = 240 * time.Millisecond
	hdcOutOutDur = 180 * time.Millisecond
)

type hdcOutVKey struct{}

// hdcOutSlide is how far the panel is in, 0 to 1, kept on the pane's row.
func hdcOutSlide(root ui.Element, open bool) float32 {
	if open {
		return root.AnimateWith(hdcOutVKey{}, 1, hdcOutInDur, hdcEaseOut)
	}
	return root.AnimateWith(hdcOutVKey{}, 0, hdcOutOutDur, hdcEaseOut)
}

// hdcOutputsPanel is the panel at the right of a herdr chat, v of the way
// in. The chat takes its new width once, as the panel is opened or
// closed, and the panel only moves: laying a long chat out again at each
// width of a slide took longer than a frame (TestE2EOutPanelSlideCost).
// Opening, the panel's slot is there at once and the panel slides into
// it; closing (over), the slot is gone and the panel slides off over the
// chat's right edge, clipped there.
func (a *App) hdcOutputsPanel(c *ui.Context, p *theme.Palette, s *hdcState, ps *hdcPaneSt, v float32, over bool) {
	st := s.store.State()
	items := herdr.WithCommandEchoes(st.Items, st.Queued, ps.echoes)
	files, tasks := a.hdcOutputs(ps, items)
	panel := func() {
		e := ui.Column(c.Key("hdc-out-content")).Width(outPanelW).Shrink(0).FillHeight().MinHeight(0).
			Background(p.Background).BorderWidth(0, 0, 0, 1).BorderColor(p.Border)
		if over {
			e.Absolute().Top(0).Bottom(0).Right(0)
		}
		if v < 1 {
			e.Translate(outPanelW*(1-v), 0).Opacity(v)
		}
		e.Children(func() {
			a.outPanel(c, p, &ps.out, files, tasks, outOps{
				attach: func(f outFile) {
					d := s.draft(ps.key)
					d.text = outMention(d.text, f.rel)
					d.caret, d.focus = len([]rune(d.text)), true
				},
				reveal: func(f outFile) { a.rcReveal(f.abs) },
			})
		})
	}
	if over {
		ui.Box(c.Key("hdc-out-over")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().IgnoreInput(true).Children(panel)
		return
	}
	ui.Column(c.Key("hdc-out")).Width(outPanelW).Shrink(0).FillHeight().MinHeight(0).Clip().Children(panel)
}

// outMention puts @path at the end of text, a space apart.
func outMention(text, path string) string {
	if strings.ContainsAny(path, " \t") {
		path = `"` + path + `"`
	}
	m := "@" + path + " "
	if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
		m = " " + m
	}
	return text + m
}

// ---- Alma ----

// artOutputs reads an Alma chat's files and subagents from its tool parts,
// worked out again only when they change.
func (a *App) artOutputs(s *artState, msgs []api.Message) ([]outFile, []outTask) {
	st := &s.outputs
	sig := outSig(0, s.wsPath, len(msgs))
	for i := range msgs {
		m := &msgs[i]
		sig = outSig(sig, m.ID, len(m.Message.Parts))
		for j := range m.Message.Parts {
			if pt := &m.Message.Parts[j]; pt.IsTool() {
				sig = outSig(sig, pt.State, len(pt.Input))
			} else if pt.Type == "text" && m.Role() == "assistant" {
				sig = outSig(sig, "t", len(pt.Text))
			}
		}
	}
	if st.built && st.sig == sig {
		return st.files, st.tasks
	}
	home := hdcHome()
	col := outCollector{cwd: s.wsPath, home: home}
	var tasks []outTask
	threadID := s.threadID
	for i := range msgs {
		m := &msgs[i]
		at := outParseTime(m.CreatedAt)
		for j := range m.Message.Parts {
			pt := &m.Message.Parts[j]
			if pt.Type == "text" && m.Role() == "assistant" && s.wsPath != "" {
				// The files the reply links are its outputs too.
				for _, abs := range st.links.links(m.ID+"#"+strconv.Itoa(j), pt.Text, s.wsPath, home) {
					col.link(abs, at, m.ID)
				}
				continue
			}
			if !pt.IsTool() {
				continue
			}
			name := msgToolName(pt)
			key := pt.ToolCallID
			if key == "" {
				key = m.ID + "#" + strconv.Itoa(j)
			}
			switch name {
			case "Task":
				in := msgInput(pt)
				title, _ := hdcStr(in["description"])
				if title == "" {
					title = i18n.T("herdr.subagent.title", "Subagent")
				}
				kind, _ := hdcStr(in["subagent_type"])
				if kind == "" {
					kind, _ = hdcStr(in["agent_id"])
				}
				msgID := m.ID
				tasks = append(tasks, outTask{id: key, title: title, kind: kind, running: artToolActive(pt.State),
					failed: pt.State == "output-error", at: at, open: func() { a.srcJumpTo(threadID, msgID) }})
			case "Write", "Edit", "MultiEdit", "apply_patch":
				failed := pt.State == "output-error" || pt.ErrorText != ""
				if artToolActive(pt.State) {
					continue // still streaming in
				}
				n := len(pt.Input) * 2
				if failed {
					n++
				}
				col.add(st.memo.eval(key, n, func() *herdr.ToolCall {
					return &herdr.ToolCall{Name: name, Input: msgInput(pt), IsError: failed}
				}), at, m.ID)
			}
		}
	}
	st.memo.sweep()
	st.links.sweep()
	for i, j := 0, len(tasks)-1; i < j; i, j = i+1, j-1 {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	}
	st.built, st.sig, st.files, st.tasks = true, sig, col.list(s.wsPath, true), tasks
	return st.files, st.tasks
}

func outParseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// artOutputsTab is the dock's Outputs tab.
func (a *App) artOutputsTab(c *ui.Context, p *theme.Palette, s *artState) {
	var files []outFile
	var tasks []outTask
	if ts := a.states[s.threadID]; ts != nil && ts.data != nil {
		files, tasks = a.artOutputs(s, ts.data.Messages)
	}
	ui.Column(c.Key("art-outputs")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		a.outPanel(c, p, &s.outputs, files, tasks, outOps{
			attach: func(f outFile) { a.artMentionPath(s, f.rel) },
			reveal: func(f outFile) { a.rcReveal(f.abs) },
		})
	})
}
