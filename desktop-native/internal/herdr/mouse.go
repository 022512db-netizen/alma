package herdr

import "fmt"

// TerminalMouse is the mouse reports a terminal program asked for
// (DECSET 9/1000/1002/1003, SGR with 1006), as the server reads them off
// its redraws (core-screen.ts renderRepaintScreen): Tracking is "press"
// (presses and releases), "drag" (and motion with a button held) or "any"
// (all motion).
type TerminalMouse struct {
	Tracking string
	SGR      bool
}

// MouseFrom is the read's mouse, nil for none or one it can't use.
func MouseFrom(v any) *TerminalMouse {
	m, _ := v.(map[string]any)
	if m == nil {
		return nil
	}
	t, _ := m["tracking"].(string)
	switch t {
	case "press", "drag", "any":
	default:
		return nil
	}
	sgr, _ := m["sgr"].(bool)
	return &TerminalMouse{Tracking: t, SGR: sgr}
}

// pushMouse is a screen push's mouse: its read's.
func pushMouse(j map[string]any) any {
	if rd, ok := j["read"].(map[string]any); ok {
		return rd["mouse"]
	}
	return nil
}

// pushAlt is a screen push's alternate-screen flag (its read's).
func pushAlt(j map[string]any) any {
	if rd, ok := j["read"].(map[string]any); ok {
		return rd["alt"]
	}
	return nil
}

// applyMouse takes the mouse a read came with (extra[1]); true when it
// changed. A read with none turns it off.
func applyMouse(st *ScreenState, extra []any) bool {
	var m *TerminalMouse
	if len(extra) > 1 {
		m = MouseFrom(extra[1])
	}
	if (m == nil) == (st.Mouse == nil) && (m == nil || *m == *st.Mouse) {
		return false
	}
	st.Mouse = m
	return true
}

// MouseEvent is what the mouse did.
type MouseEvent int

const (
	MousePress MouseEvent = iota
	MouseRelease
	MouseMove
)

// MouseMods are the modifiers held, which a report carries.
type MouseMods struct{ Shift, Alt, Ctrl bool }

// MouseInput is the report of a mouse event at the 1-based cell col, row
// for a program that asked for m (terminalKeys.ts mouseInput): button 0
// left, 1 middle, 2 right, -1 none (a hover). "" when m doesn't take it,
// or a legacy report can't say the cell.
func MouseInput(m TerminalMouse, ev MouseEvent, button, col, row int, mods MouseMods) string {
	if ev == MouseMove && (m.Tracking == "press" || m.Tracking == "drag" && button < 0) {
		return ""
	}
	x, y := max(1, col), max(1, row)
	var code int
	switch {
	case ev == MouseMove:
		if button < 0 {
			code = 3 + 32
		} else {
			code = button + 32
		}
	case ev == MouseRelease && !m.SGR:
		code = 3
	default:
		code = max(button, 0)
	}
	if mods.Shift {
		code += 4
	}
	if mods.Alt {
		code += 8
	}
	if mods.Ctrl {
		code += 16
	}
	if m.SGR {
		end := 'M'
		if ev == MouseRelease {
			end = 'm'
		}
		return fmt.Sprintf("\x1b[<%d;%d;%d%c", code, x, y, end)
	}
	if x > 223 || y > 223 {
		return ""
	}
	return "\x1b[M" + string([]byte{byte(32 + code), byte(32 + x), byte(32 + y)})
}
