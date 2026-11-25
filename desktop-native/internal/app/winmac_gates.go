package app

import (
	"runtime"
	"strings"
)

// settingsMacOnlyTabs are Settings sections with nothing behind them off
// macOS: Computer Use and Appshots run on the Swift helper
// (computer-use/), and Permissions lists macOS privacy grants only (off
// macOS it said "No permissions are needed on Windows" under a subtitle
// about this Mac's System Settings). Discord: sukkk.
var settingsMacOnlyTabs = map[string]bool{"computer-use": true, "appshots": true, "permissions": true}

// settingsTabShown reports whether the section exists on this OS.
func settingsTabShown(id string) bool { return settingsTabShownOn(runtime.GOOS, id) }

func settingsTabShownOn(goos, id string) bool {
	return goos == "darwin" || !settingsMacOnlyTabs[id]
}

// pcKeyGlyphs rewrites the macOS key glyphs in a label as Windows and
// Linux spell keys ("⌘⇧A" → "Ctrl+Shift+A"), for labels whose shortcut
// sits in translated text. ctrlAs is what ⌃ becomes: "Ctrl" normally, or
// "Alt" where ⌘ already took Ctrl (⌃⌘↑ → Ctrl+Alt+↑).
func pcKeyGlyphs(s, ctrlAs string) string {
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if !isMacModGlyph(rs[i]) {
			b.WriteRune(rs[i])
			i++
			continue
		}
		var ctrl, alt, shift bool
		for ; i < len(rs) && isMacModGlyph(rs[i]); i++ {
			switch rs[i] {
			case '⌘':
				ctrl = true
			case '⌥':
				alt = true
			case '⇧':
				shift = true
			case '⌃':
				if ctrlAs == "Alt" {
					alt = true
				} else {
					ctrl = true
				}
			}
		}
		var parts []string
		if ctrl {
			parts = append(parts, "Ctrl")
		}
		if alt {
			parts = append(parts, "Alt")
		}
		if shift {
			parts = append(parts, "Shift")
		}
		key := ""
		if i < len(rs) {
			switch r := rs[i]; r {
			case '⌫':
				key = "Backspace"
			case '⇥':
				key = "Tab"
			case '↵', '⏎':
				key = "Enter"
			case ' ':
			default:
				key = string(r)
			}
			if key != "" {
				i++
			}
		}
		if key != "" {
			parts = append(parts, key)
		}
		b.WriteString(strings.Join(parts, "+"))
	}
	return b.String()
}

func isMacModGlyph(r rune) bool { return r == '⌘' || r == '⌥' || r == '⇧' || r == '⌃' }

// offMacKeys is pcKeyGlyphs(s, "Ctrl") off macOS and s on it.
func offMacKeys(s string) string {
	if runtime.GOOS == "darwin" {
		return s
	}
	return pcKeyGlyphs(s, "Ctrl")
}
