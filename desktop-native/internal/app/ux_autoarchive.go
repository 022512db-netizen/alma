package app

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Auto-archive inactive chats: chat.autoArchiveInactiveDays, Off unless
// chosen. The server sweeps (server-go threadshttp/autoarchive.go, Node's
// thread-auto-archive.ts): a chat with nothing new for that many days gets
// gtdStatus "archived", as Archive does by hand, and arrives here as a
// thread_updated — GTD shows it under Archived, Simple and Projects move it
// to the Archived shelf (ux38_archive.go). Favorites, pinned chats, To Do,
// In Progress and one still replying are left be; a new message brings it
// back.

const autoArchivePath = "chat.autoArchiveInactiveDays"

// autoArchiveChoices are the days Settings offers (0 = Off).
var autoArchiveChoices = []int{0, 1, 3, 7, 30}

// autoArchiveOpts is the select's options.
func autoArchiveOpts() []selOpt {
	T := i18n.T
	opts := make([]selOpt, 0, len(autoArchiveChoices))
	for _, d := range autoArchiveChoices {
		label := T("settings.chat.autoArchive.off", "Off")
		switch {
		case d == 1:
			label = T("settings.chat.autoArchive.day", "1 day")
		case d > 1:
			label = fmt.Sprintf(T("settings.chat.autoArchive.days", "%d days"), d)
		}
		opts = append(opts, selOpt{strconv.Itoa(d), label})
	}
	return opts
}

// autoArchiveCur is the stored value as an option's value; a number set
// from the CLI that Settings doesn't offer shows as itself.
func autoArchiveCur(v any) string {
	n := 0
	switch x := v.(type) {
	case float64:
		n = int(x)
	case int:
		n = x
	case string:
		n, _ = strconv.Atoi(x)
	}
	if n < 0 {
		n = 0
	}
	return strconv.Itoa(n)
}

// autoArchiveRow is the setting, a row of Settings → Chat's Context.
func (a *App) autoArchiveRow(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	cur := autoArchiveCur(s.get(autoArchivePath))
	opts := autoArchiveOpts()
	known := false
	for _, o := range opts {
		known = known || o.value == cur
	}
	if !known {
		n, _ := strconv.Atoi(cur)
		opts = append(opts, selOpt{cur, fmt.Sprintf(i18n.T("settings.chat.autoArchive.days", "%d days"), n)})
	}
	a2Mark(c, p, "settings-chat-auto-archive", sRowOf(c.Key("auto-archive"), p, sRowSpec{ // a2_anchor.go
		title: i18n.T("settings.chat.autoArchive.title", "Auto-archive inactive chats"),
		reset: s.resetFor(autoArchivePath),
		control: func() {
			if v, ok := s.rowSelect(c, p, "auto-archive", cur, opts); ok && v != cur {
				n, _ := strconv.Atoi(v)
				s.set(autoArchivePath, float64(n))
			}
		}}))
}
