package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// hdcLiveTool finds the tool call id in the pane's live transcript, so a
// dialog opened on it follows its result (nil when it is gone).
func hdcLiveTool(s *hdcState, id string) *herdr.ToolCall {
	if s == nil || s.store == nil || id == "" {
		return nil
	}
	items := s.store.State().Items
	for i := len(items) - 1; i >= 0; i-- {
		if t := items[i].Tool; t != nil && t.ID == id {
			return t
		}
	}
	return nil
}
