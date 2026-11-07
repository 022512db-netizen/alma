package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// mxMemOpen reports m's memory popover open (memoryPopoverVisible): its
// hover toolbar then stays shown, as `menuOpen || memoryPopoverVisible`
// keeps it visible in ChatMessageCard.
func (a *App) mxMemOpen(m *api.Message) bool {
	return a.msgChrome().memMsg == m.ID
}

// mxCopyText is what a user message's Copy writes: the bubble's text, or,
// when the bubble drew it itself (system reminders), ChatMessageCard's
// plainText, the message's text parts joined, so Copy stays shown.
func mxCopyText(m *api.Message, txt string) string {
	if strings.TrimSpace(txt) != "" {
		return txt
	}
	return messageText(m)
}
