//go:build !windows

package app

// The screen routes are Windows' (sl_winscreen_windows.go): macOS has the
// helper, Linux its own grabs.
const slwSupported = false

func slwShot(slwShotRequest) ([]byte, int, int, error) { return nil, 0, 0, errSlwUnsupported }
func slwInput(slwInputArgs) error                      { return errSlwUnsupported }

func slwWindows(slwWindowsRequest) ([]slwWindowRow, error) { return nil, errSlwUnsupported }
func slwShotWindow(slwShotRequest) ([]byte, int, int, slwWindowInfo, error) {
	return nil, 0, 0, slwWindowInfo{}, errSlwUnsupported
}
func slwFocusWindow(int64) error { return errSlwUnsupported }
