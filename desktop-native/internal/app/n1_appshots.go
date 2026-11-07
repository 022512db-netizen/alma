package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// e3ffb025: Appshots' HOTKEY_OPTIONS gain the "both keys held together"
// variants. A quick double tap does nothing for these.
func init() {
	asHotkeys = append(asHotkeys,
		struct{ value, label, hintKey string }{"BothCommand", "⌘ + ⌘", "settings.appshots.hintBothCommand"},
		struct{ value, label, hintKey string }{"BothOption", "⌥ + ⌥", "settings.appshots.hintBothOption"},
		struct{ value, label, hintKey string }{"BothShift", "⇧ + ⇧", "settings.appshots.hintBothShift"},
	)
}

// n1AsHotkeyLabel is hotkeyLabel: the together-only options carry a
// "(together only)" suffix.
func n1AsHotkeyLabel(value, label string) string {
	if strings.HasPrefix(value, "Both") {
		return label + " " + i18n.T("settings.appshots.togetherOnly", "(together only)")
	}
	return label
}
