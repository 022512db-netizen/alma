package acp

import (
	"errors"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// PromptText sends text as a session/prompt of its own on the live
// connection, outside the prompt guard: its caller guards it. Alma sends
// /compact this way before a prompt (acpsession's compact guard).
func (m *Model) PromptText(sessionID, text string) (*jsjson.Object, error) {
	conn := m.Connection()
	if conn == nil {
		return nil, errors.New("acp: not connected")
	}
	return m.promptUnguarded(conn, sessionID, []any{jsjson.Obj("type", "text", "text", text)})
}
