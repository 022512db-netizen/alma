//go:build !darwin

package herdr

import (
	"encoding/json"
	"io"
)

// The display at the phone's shape is macOS only (sl_vdisplay_darwin.go).

func SlVirtualDisplaysAvailable() bool { return false }

func SlVDOnline(uint32) bool { return false }

func SlVDAnyOnline() bool { return false }

func SlVDWake() {}

const SlVDHelperArg = "--virtual-display-helper"

// SlVDProbeArg is the helper's look at the displays (macOS only).
const SlVDProbeArg = "--virtual-display-probe"

// SlVDProbeMain: no displays to look at here.
func SlVDProbeMain(io.Writer) int { return 1 }

func SlVDHelperMain(_ []string, _ io.Reader, out io.Writer) int {
	_ = json.NewEncoder(out).Encode(map[string]string{"error": "only on macOS"})
	return 1
}

type SlVDWindows []struct{}

func SlVDSnapshot() SlVDWindows { return nil }

func SlVDRestore(SlVDWindows) {}

func SlVDHandOver(_, _ uint32) {}

func SlVDBringFront(SlVirtualDisplayInfo, uint32, func() bool) {}

func SlVDMoveOnto(SlVirtualDisplayInfo, uint32) bool { return false }

var SlVDAskAccessibility func()
