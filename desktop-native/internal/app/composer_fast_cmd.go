package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// "/fast" switches the composer's Fast the way Codex's own /fast does;
// "/fast on" and "/fast off" set it. Codex run as an ACP agent has no
// such command of its own, so the text went to it as a prompt (Discord:
// Sloan). An agent that does advertise a "fast" command keeps it.

// cmpFastCommand parses the text: whether it is /fast, and the state it
// asks for (nil: flip).
func cmpFastCommand(text string) (on *bool, ok bool) {
	f := strings.Fields(strings.ToLower(text))
	if len(f) == 0 || len(f) > 2 || f[0] != "/fast" {
		return nil, false
	}
	if len(f) == 1 {
		return nil, true
	}
	switch f[1] {
	case "on":
		v := true
		return &v, true
	case "off":
		v := false
		return &v, true
	}
	return nil, false
}

// cmpFastOwned: the thread's agent advertises its own "fast" command.
func (a *App) cmpFastOwned(key string) bool {
	if l := a.tkACPList(key); l != nil {
		for _, cmd := range l.cmds {
			if strings.EqualFold(cmd.Name, "fast") {
				return true
			}
		}
	}
	return false
}

// cmpFastOffered: /fast goes in the slash menu.
func (a *App) cmpFastOffered(key string) bool {
	return !a.cmpFastOwned(key) && a.cmpSupportsFast(a.cmpModel(a.pickModelFor(key)))
}

// cmpRunFastCommand sets Fast for the composer's model, or says it has none.
func (a *App) cmpRunFastCommand(key string, on *bool) {
	mk := a.pickModelFor(key)
	m := a.cmpModel(mk)
	if !a.cmpSupportsFast(m) {
		name := mk
		if m != nil && m.Name != "" {
			name = m.Name
		}
		a.showToast(i18n.T("chat.fastCommand.unsupported", "{{model}} has no Fast mode", "model", name))
		return
	}
	v := !a.cmpFast(key, m)
	if on != nil {
		v = *on
	}
	a.cmpSetFast(key, v)
	if v {
		a.showToast(i18n.T("chat.fastCommand.on", "Fast is on"))
	} else {
		a.showToast(i18n.T("chat.fastCommand.off", "Fast is off"))
	}
}
