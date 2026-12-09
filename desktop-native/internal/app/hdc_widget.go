package app

// A page an agent in a herdr pane sends with `alma send widget` (electron/
// herdr/send-skill.ts) shows in the herdr chat as Alma's own chat shows a
// widgetRenderer call: drawn inline, sized to itself, in the app's theme
// (bpWidgetFor). Its send-prompt goes to the pane's agent.

import (
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcWidgetLimit is the most a widget page may be, as `alma send widget` allows.
const hdcWidgetLimit = 1 << 20

// hdcWidgetFile is a widget page as last read, looked at again every
// hdcWidgetRecheck so an edit shows without a stat in every frame.
type hdcWidgetFile struct {
	html    string
	mod     time.Time
	ok      bool
	checked time.Time
}

const hdcWidgetRecheck = 2 * time.Second

var (
	hdcWidgetFilesMu sync.Mutex
	hdcWidgetFiles   = map[string]*hdcWidgetFile{}
)

// hdcWidgetHTML is the page at abs, false when it is gone, not a file or too big.
func hdcWidgetHTML(abs string) (string, bool) {
	hdcWidgetFilesMu.Lock()
	defer hdcWidgetFilesMu.Unlock()
	f := hdcWidgetFiles[abs]
	if f != nil && time.Since(f.checked) < hdcWidgetRecheck {
		return f.html, f.ok
	}
	if f == nil {
		f = &hdcWidgetFile{}
		hdcWidgetFiles[abs] = f
	}
	f.checked = time.Now()
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() || st.Size() > hdcWidgetLimit {
		f.html, f.ok = "", false
		return "", false
	}
	if f.ok && st.ModTime().Equal(f.mod) {
		return f.html, true
	}
	b, err := os.ReadFile(abs)
	if err != nil || len(b) == 0 {
		f.html, f.ok = "", false
		return "", false
	}
	f.html, f.mod, f.ok = string(b), st.ModTime(), true
	return f.html, true
}

// hdcWidgetOwner is the owner of the widgets of the pane on screen, "" for none.
func (a *App) hdcWidgetOwner() string {
	hdcStatesMu.Lock()
	s := hdcStates[a]
	hdcStatesMu.Unlock()
	if s == nil || s.key == "" {
		return ""
	}
	return "hdc:" + s.key
}

// hdcWidget draws the page s sent, reporting false when there is none to
// draw (the file is gone), so a file card stands in.
func (a *App) hdcWidget(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, s hdcSent) bool {
	html, ok := hdcWidgetHTML(s.path)
	if !ok {
		return false
	}
	key := "hdc-widget:" + ps.key + ":" + s.call + ":" + s.path
	st := a.bpg()
	in := st.inputs[key]
	if in == nil || in.html != html || in.title != s.title {
		in = &bpgInput{title: s.title, html: html}
		st.inputs[key] = in
	}
	prompt := func(text string) {
		a.hdcPrompt(ps, text, false, func(err error) {
			if err != nil {
				a.showToast(err.Error())
			}
		})
	}
	ui.Column(c.Key(key)).FillWidth().Children(func() {
		a.bpWidgetFor(c, p, key, in, false, "hdc:"+ps.key, prompt)
	})
	return true
}
