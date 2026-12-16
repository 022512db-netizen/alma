//go:build darwin

package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// gwcNativeGrab is the macOS native path of captureWindowRaw: the window
// as the WindowServer composites it (rounded corners and its own drop
// shadow in the alpha), by `screencapture -l <windowNumber>`, which is
// what desktopCapturer's window source yields in Electron.
func gwcNativeGrab(w *mygo.Window) ([]byte, error) {
	h := w.NativeHandle()
	if h == 0 {
		return nil, errors.New("no native window")
	}
	var num int
	mygo.RunOnMain(func() { num = objc.Send[int](objc.ID(h), objc.RegisterName("windowNumber")) })
	if num <= 0 {
		return nil, errors.New("no window number")
	}
	dir, err := os.MkdirTemp("", "alma-capture-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "window.png")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/screencapture", "-x", "-t", "png", "-l", strconv.Itoa(num), out)
	cmd.Env = darwinHelperEnv(nil)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(out)
	if err != nil || len(b) == 0 {
		return nil, errors.New("empty-capture")
	}
	return b, nil
}
