//go:build !windows && !linux

package app

// The screen routes are Windows' (sl_winscreen_windows.go) and Linux's
// (sl_x11screen_linux.go): macOS has the helper.
const (
	slwSupported      = false
	slwInputSupported = false
)

func slwShot(slwShotRequest) ([]byte, int, int, error) { return nil, 0, 0, errSlwUnsupported }
func slwInput(slwInputArgs) error                      { return errSlwUnsupported }

func slwWindows(slwWindowsRequest) ([]slwWindowRow, error) { return nil, errSlwUnsupported }
func slwShotWindow(slwShotRequest) ([]byte, int, int, slwWindowInfo, error) {
	return nil, 0, 0, slwWindowInfo{}, errSlwUnsupported
}
func slwFocusWindow(int64) error { return errSlwUnsupported }
func slwCloseWindow(int64) error { return errSlwUnsupported }
