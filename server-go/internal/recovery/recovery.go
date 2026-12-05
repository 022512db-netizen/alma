// Package recovery recognises startup recovery's injected user turn
// (shared/lib/recoveryMessage.ts). A leaf: msgindex and threadshttp both
// use it, and msgindex reaches threadshttp through refs.
package recovery

import (
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// recoveryPrefixes are the envelopes of startup recovery's injected user
// turn (shared/lib/recoveryMessage.ts RECOVERY_TEXT_PREFIXES).
var recoveryPrefixes = []string{
	"[System: The app was restarted while you were in the middle of a task",
	"[System: The app was restarted mid-task",
}

// Injected is isRecoveryInjected over a parsed message and its
// row metadata (nil when unknown).
func Injected(msg, meta any) bool {
	m, isObj := jsonx.AsObject(msg)
	if !isObj || m.Val("role") != "user" {
		return false
	}
	if md, ok := jsonx.AsObject(meta); ok && (md.Val("isRecoveryInjected") == true || md.Val("source") == "recovery") {
		return true
	}
	segs, isArr := m.Val("parts").([]any)
	if !isArr {
		segs, _ = m.Val("content").([]any)
	}
	for _, p := range segs {
		if po, ok := jsonx.AsObject(p); ok && po.Val("type") == "text" {
			t, _ := po.Val("text").(string)
			return Text(t)
		}
	}
	if t, ok := m.Val("content").(string); ok {
		return Text(t)
	}
	return false
}

// Text is isRecoveryText.
func Text(s string) bool {
	for _, p := range recoveryPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
