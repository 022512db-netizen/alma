package app

// The files a herdr agent's turn changed, after T3Code's "Changed files":
// under a finished turn's last reply, each file the turn edited or wrote,
// with the lines it added and removed. A file that is on this computer
// opens in the editor, at the first line the turn changed.

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcChangedFile is one file a turn changed.
type hdcChangedFile struct {
	path     string // as the agent named it
	add, del int
	line     int // the first line changed, 0 when not known
}

// hdcChanges gathers what a turn's tool calls changed, in the order they
// first touched each file.
type hdcChanges struct {
	files []hdcChangedFile
	at    map[string]int
}

func (h *hdcChanges) file(path string) *hdcChangedFile {
	if h.at == nil {
		h.at = map[string]int{}
	}
	i, ok := h.at[path]
	if !ok {
		i = len(h.files)
		h.at[path] = i
		h.files = append(h.files, hdcChangedFile{path: path})
	}
	return &h.files[i]
}

func (h *hdcChanges) diff(path, oldS, newS string) {
	f := h.file(path)
	for _, l := range msgLineDiff(oldS, newS) {
		switch l.op {
		case '+':
			f.add++
		case '-':
			f.del++
		default:
			continue
		}
		if f.line == 0 && l.new > 0 {
			f.line = l.new
		}
	}
}

// add records a tool call; calls that change nothing, or failed, are not.
func (h *hdcChanges) add(t *herdr.ToolCall) {
	if t == nil || t.IsError {
		return
	}
	in := t.Input
	path := herdr.ChatFirstString("file_path", in)
	if path == "" {
		path = herdr.ChatFirstString("path", in)
	}
	switch strings.ToLower(t.Name) {
	case "edit":
		if path == "" {
			return
		}
		o, _ := hdcStr(in["old_string"])
		n, _ := hdcStr(in["new_string"])
		h.diff(path, o, n)
	case "multiedit":
		if path == "" {
			return
		}
		edits, _ := in["edits"].([]any)
		for _, e := range edits {
			m, _ := e.(map[string]any)
			o, _ := hdcStr(m["old_string"])
			n, _ := hdcStr(m["new_string"])
			h.diff(path, o, n)
		}
	case "write":
		if path == "" {
			return
		}
		s, _ := hdcStr(in["content"])
		f := h.file(path)
		if s != "" {
			f.add += strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
		}
	case "apply_patch":
		for _, v := range in {
			if s, ok := v.(string); ok && strings.Contains(s, "*** Begin Patch") {
				h.patch(s)
			}
		}
	}
}

// patch reads a Codex patch: *** Add/Update/Delete File: headers, then
// +/- lines.
func (h *hdcChanges) patch(s string) {
	var f *hdcChangedFile
	for _, l := range strings.Split(s, "\n") {
		switch {
		case strings.HasPrefix(l, "*** Add File: "), strings.HasPrefix(l, "*** Update File: "), strings.HasPrefix(l, "*** Delete File: "):
			f = h.file(strings.TrimSpace(l[strings.Index(l, ": ")+2:]))
		case strings.HasPrefix(l, "*** Move to: ") && f != nil:
			// the file's new name keeps its counts
			to := strings.TrimSpace(strings.TrimPrefix(l, "*** Move to: "))
			i := h.at[f.path]
			delete(h.at, f.path)
			f.path = to
			h.at[to] = i
		case strings.HasPrefix(l, "***"):
		case f == nil:
		case strings.HasPrefix(l, "+"):
			f.add++
		case strings.HasPrefix(l, "-"):
			f.del++
		}
	}
}

// hdcRelPath is path as shown: relative to the chat's folder when inside it.
func hdcRelPath(path, cwd string) string {
	if cwd != "" && filepath.IsAbs(path) {
		if r, err := filepath.Rel(cwd, path); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
	}
	return path
}

const hdcChangedFold = 6

// hdcChangedCard is the card of the files a finished turn changed.
func (a *App) hdcChangedCard(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, id string, files []hdcChangedFile) {
	if len(files) == 0 {
		return
	}
	cwd, local := "", false
	if ps.sel != nil {
		cwd, local = ps.sel.Pane.Cwd, !ps.sel.Remote
	}
	home := hdcHome()
	var add, del int
	for _, f := range files {
		add, del = add+f.add, del+f.del
	}
	key := "chg:" + ps.key + ":" + id
	open := !a.hdcChangedShut[key]
	all := a.hdcChangedAll[key]
	stats := func(add, del int) {
		if add > 0 {
			ui.Text(c, "+"+strconv.Itoa(add)).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(msgGreen(p))
		}
		if del > 0 {
			ui.Text(c, "−"+strconv.Itoa(del)).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(msgRed(p))
		}
	}
	ui.Column(c.Key("hdc-changed")).FillWidth().MaxWidth(560).Radius(10).Border(1, p.Border.Alpha(.7)).Clip().Children(func() {
		head := ui.Row(c.Key("head")).Height(32.5).Padding(0, 9.75).Gap(6.5).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		if head.Hovered() {
			head.Background(p.Muted.Alpha(.5))
		}
		if head.Clicked() {
			if a.hdcChangedShut == nil {
				a.hdcChangedShut = map[string]bool{}
			}
			a.hdcChangedShut[key] = open
		}
		head.Children(func() {
			ui.Icon(c, luFileDiff).Size(12.2, 12.2).TextColor(p.MutedForeground).Shrink(0)
			ui.Text(c, i18n.T("herdr.chat.changedFiles", "Changed files")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground)
			ui.Text(c, strconv.Itoa(len(files))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			totals := ui.Row(c.Key("totals")).Gap(4.875).Children(func() { stats(add, del) })
			// the breakdown by kind, when more than one kind changed (ux62_change_kinds.go)
			if b := chgSummarize(files); b.mixed() {
				a.mrTooltip(c, p, totals, key, mrTop, 0, true, func() { chgBreakdownGrid(c, p, b, add, del) })
			}
			ui.Box(c).Grow(1)
			ic := luChevronDown
			if !open {
				ic = luChevronRight
			}
			ui.Icon(c, ic).Size(11.375, 11.375).TextColor(p.MutedForeground).Shrink(0)
		})
		if !open {
			return
		}
		shown := files
		if !all && len(files) > hdcChangedFold+1 {
			shown = files[:hdcChangedFold]
		}
		ui.Column(c.Key("rows")).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(p.Border.Alpha(.7)).Padding(3.25, 0).Children(func() {
			for i, f := range shown {
				f := f
				rel := hdcRelPath(f.path, cwd)
				dir, base := filepath.Split(rel)
				abs := ""
				if local {
					if x := hdcResolvePath(f.path, cwd, home); x != "" && hdcIsFile(x) {
						abs = x
					}
				}
				row := ui.Row(c.Key(i)).Height(26).Padding(0, 9.75).Gap(6.5).AlignItems(ui.Center)
				if abs != "" {
					row.Cursor(ui.CursorPointer).Tooltip(i18n.T("herdr.chat.openInEditor", "Open in editor"))
					if row.Hovered() {
						row.Background(p.Muted.Alpha(.5))
					}
					if row.Clicked() {
						edID, _ := a.edFavorite()
						if err := edOpenAt(edID, abs, f.line, 0); err != nil {
							a.showError(err.Error())
						}
					}
				}
				row.Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Gap(6.5).AlignItems(ui.Baseline).Children(func() {
						ui.Text(c, base).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).SingleLine().Shrink(0).TextAlign(ui.Start)
						if dir != "" {
							ui.Text(c, strings.TrimSuffix(dir, "/")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").MinWidth(0).TextAlign(ui.Start)
						}
					})
					ui.Row(c).Gap(4.875).Shrink(0).Children(func() { stats(f.add, f.del) })
				})
			}
			if len(shown) < len(files) {
				more := ui.Row(c.Key("more")).Height(26).Padding(0, 9.75).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if more.Hovered() {
					more.Background(p.Muted.Alpha(.5))
				}
				if more.Clicked() {
					if a.hdcChangedAll == nil {
						a.hdcChangedAll = map[string]bool{}
					}
					a.hdcChangedAll[key] = true
				}
				more.Children(func() {
					ui.Text(c, i18n.T("herdr.chat.moreFiles", "{{count}} more", "count", strconv.Itoa(len(files)-len(shown)))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				})
			}
		})
	})
}
