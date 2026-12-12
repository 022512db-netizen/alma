package turns

// G415: why a Go turn's tool call went to Node. "go turn tool Bash" woke
// Node for 12 users in three days and "go turn tool run_script" for 6,
// and neither the event nor the log said which of the many hand-offs it
// was. A hand-off now notes a fixed phrase of the code for the call, and
// the wake reads "go turn tool Bash (gate: tool model: …)". The phrase
// never holds a command, a path, a model id or an error's text.

import "errors"

// nativeFallbackWhy is errNativeFallback with why.
type nativeFallbackWhy struct{ why string }

func (e *nativeFallbackWhy) Error() string { return errNativeFallback.Error() + ": " + e.why }
func (e *nativeFallbackWhy) Unwrap() error { return errNativeFallback }

func fallbackBecause(why string) error { return &nativeFallbackWhy{why: why} }

// gateNodeWhy is errBashGateNode with why.
type gateNodeWhy struct{ why string }

func (e *gateNodeWhy) Error() string { return errBashGateNode.Error() + ": " + e.why }
func (e *gateNodeWhy) Unwrap() error { return errBashGateNode }

func gateNodeBecause(why string) error { return &gateNodeWhy{why: why} }

// nodeWhyOf is the why an error carries ("" when unsaid).
func nodeWhyOf(err error) string {
	var f *nativeFallbackWhy
	if errors.As(err, &f) {
		return f.why
	}
	var g *gateNodeWhy
	if errors.As(err, &g) {
		return g.why
	}
	var x *toolTextNodeWhy
	if errors.As(err, &x) {
		return "tool model: " + x.why
	}
	if errors.Is(err, ErrToolTextNode) {
		return "tool model"
	}
	return ""
}

// noteNodeWhy keeps why for the call's wake (the first note wins: it is
// the hand-off itself, a later one only repeats it).
func (t *turn) noteNodeWhy(toolCallID, why string) {
	if toolCallID == "" || why == "" {
		return
	}
	t.nodeWhys.LoadOrStore(toolCallID, why)
}

// takeNodeWhy is the noted why of a call, as the wake's suffix.
func (t *turn) takeNodeWhy(toolCallID string) string {
	v, ok := t.nodeWhys.LoadAndDelete(toolCallID)
	if !ok {
		return ""
	}
	return " (" + v.(string) + ")"
}

// runScriptNotReady is why execNative's readiness check left a kind to
// Node ("not ready" for any kind but run_script, whose parts it names).
func (t *turn) runScriptNotReady(kind string) string {
	if kind != "run_script" {
		return "not ready"
	}
	nt := t.p.NativeTools
	switch {
	case nt.RunScript == nil:
		return "no run_script config"
	case t.r == nil || t.r.Approvals == nil:
		return "no approvals"
	case t.r.Bun == nil || t.r.Bun() == nil:
		return "no bun"
	}
	if _, ok := t.r.Bridge.(PTCBridge); !ok {
		return "no ptc bridge"
	}
	return "not ready"
}

// toolTextNodeWhy is ErrToolTextNode with toolgen's why.
type toolTextNodeWhy struct{ why string }

func (e *toolTextNodeWhy) Error() string { return ErrToolTextNode.Error() + ": " + e.why }
func (e *toolTextNodeWhy) Unwrap() error { return ErrToolTextNode }

// ToolTextNodeBecause is ErrToolTextNode saying why (a fixed phrase of
// toolgen's NodeWhy; ErrToolTextNode itself when why is "").
func ToolTextNodeBecause(why string) error {
	if why == "" {
		return ErrToolTextNode
	}
	return &toolTextNodeWhy{why: why}
}
