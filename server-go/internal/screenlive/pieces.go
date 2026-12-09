package screenlive

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// BinFrameMarker opens a binary JPEG frame:
// [0x01][seq u32 BE][width u16 BE][height u16 BE][jpeg bytes] (`?bin=1`).
const BinFrameMarker = 0x01

// EncodeBinaryFrame is encodeBinaryScreenFrame.
func EncodeBinaryFrame(seq int64, width, height float64, jpeg []byte) []byte {
	out := make([]byte, 9+len(jpeg))
	out[0] = BinFrameMarker
	binary.BigEndian.PutUint32(out[1:], uint32(seq))
	binary.BigEndian.PutUint16(out[5:], u16(width))
	binary.BigEndian.PutUint16(out[7:], u16(height))
	copy(out[9:], jpeg)
	return out
}

func u16(v float64) uint16 {
	if math.IsNaN(v) {
		return 0
	}
	return uint16(math.Min(0xffff, math.Max(0, jsRound(v))))
}

// CursorState is screen-cursor.ts' ScreenCursorState: who draws the pointer.
type CursorState struct {
	PhonePointer     bool // the phone draws its own pointer (mouse_mode on)
	VideoNative      bool // the phone sees the bridge's own display capture
	VideoHidesCursor bool // that capture leaves the cursor out when asked
	ShotsHideCursor  bool // the helper's last screenshot honoured shows_cursor
}

// CursorPlan is screenCursorPlan's answer.
type CursorPlan struct {
	VideoCursor bool // the display capture's cursor
	ShotCursor  bool // the helper screenshots' shows_cursor
	PhoneDraws  bool // the phone draws the pointer
}

// PlanCursor is screenCursorPlan: exactly one pointer on the phone's view.
func PlanCursor(s CursorState) CursorPlan {
	if !s.PhonePointer {
		return CursorPlan{VideoCursor: true, ShotCursor: true}
	}
	leaves := s.ShotsHideCursor
	if s.VideoNative {
		leaves = s.VideoHidesCursor
	}
	return CursorPlan{PhoneDraws: leaves}
}

// HelperError is a ComputerUseError: the helper's code, and whether the
// next try may go better.
type HelperError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *HelperError) Error() string { return e.Message }

// CodedError is an error with a code of its own (Windows' NativeScreenError
// 'locked', Linux's 'black').
type CodedError struct {
	Code, Message string
}

func (e *CodedError) Error() string { return e.Message }

// ErrDisplayAsleep is a DisplayAsleepError.
type ErrDisplayAsleep struct{ Message string }

func (e *ErrDisplayAsleep) Error() string { return e.Message }

// CaptureError is what the phone is told when a capture fails.
type CaptureError struct {
	Message      string
	Code         string // "" for none
	Retryable    bool
	HasRetryable bool
}

// CaptureErrorFor is captureErrorFor: a code lets the phone tell a slow
// capture from a helper that went away; the message never carries the
// helper's internals.
func CaptureErrorFor(err error) CaptureError {
	raw := err.Error()
	var asleep *ErrDisplayAsleep
	if errors.As(err, &asleep) {
		return CaptureError{Message: raw, Code: "display_asleep"}
	}
	var coded *CodedError
	if errors.As(err, &coded) && (coded.Code == "locked" || coded.Code == "black") {
		return CaptureError{Message: raw, Code: coded.Code}
	}
	var he *HelperError
	if errors.As(err, &he) {
		ce := CaptureError{Code: he.Code, Retryable: he.Retryable, HasRetryable: true}
		switch he.Code {
		case "timeout":
			ce.Message = "Screen capture timed out"
		case "connection_reset":
			ce.Message = "Screen capture was interrupted"
		case "helper_disconnected":
			ce.Message = "The screen helper on the computer stopped"
		default:
			ce.Message = "Screen capture failed: " + raw
		}
		return ce
	}
	return CaptureError{Message: "Screen capture failed: " + raw}
}

// IsWindowClosed: the window shown alone is gone.
func IsWindowClosed(err error) bool {
	if err == nil {
		return false
	}
	var he *HelperError
	if errors.As(err, &he) && he.Code == "window_closed" {
		return true
	}
	var coded *CodedError
	if errors.As(err, &coded) && coded.Code == "window_closed" {
		return true
	}
	return strings.Contains(err.Error(), "window_closed")
}

// ---- scrolling (screen-scroll.ts) ----

// PendingScroll is a scroll step waiting to be posted; the next adds to it.
type PendingScroll struct{ X, Y, DX, DY float64 }

// FoldScroll: next folded into pending, the deltas add up, the latest
// position wins.
func FoldScroll(pending, next PendingScroll) PendingScroll {
	return PendingScroll{X: next.X, Y: next.Y, DX: pending.DX + next.DX, DY: pending.DY + next.DY}
}

// ScrollInfo is where the scrollbar under the pointer is.
type ScrollInfo struct {
	Value      float64
	Visible    float64
	HasVisible bool
}

const (
	scrollValueEps   = 0.0005
	scrollVisibleEps = 0.002
)

// SameScrollInfo: the phone already shows b when it shows a.
func SameScrollInfo(a, b *ScrollInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if math.Abs(a.Value-b.Value) > scrollValueEps {
		return false
	}
	if a.HasVisible != b.HasVisible {
		return false
	}
	return !a.HasVisible || math.Abs(a.Visible-b.Visible) <= scrollVisibleEps
}

// ParseScrollInfo is parseScrollInfo: nil for none, or anything malformed.
func ParseScrollInfo(raw any) *ScrollInfo {
	o, ok := jsonx.AsObject(raw)
	if !ok {
		return nil
	}
	v, ok := o.Val("value").(float64)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	out := &ScrollInfo{Value: math.Min(1, math.Max(0, v))}
	if vis, ok := finitePos(o.Val("visible")); ok {
		if vis >= 0.999 {
			return nil
		}
		out.Visible, out.HasVisible = vis, true
	}
	return out
}

// ScrollInfoMessage is scrollInfoMessage.
func ScrollInfoMessage(info *ScrollInfo) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("type", "scroll_info")
	if info == nil {
		return o
	}
	o.Set("value", info.Value)
	if info.HasVisible {
		o.Set("visible", info.Visible)
	}
	return o
}
