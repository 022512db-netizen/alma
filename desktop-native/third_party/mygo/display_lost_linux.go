//go:build linux && (amd64 || arm64)

package mygo

import (
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// When GNOME drops the app's Wayland connection (libwayland before 1.23:
// the compositor's 4 KiB buffer for the app fills while the main thread is
// blocked), GDK logs one g_message and calls _exit(1): no quit sequence,
// no crash report, the window just goes (Discord: Swann, Nondirectional).
// The compositor is still there, so the app is started again a few
// seconds later, once this process has gone and its single-instance
// socket is stale. Not in the first minute after a launch, so a
// connection that cannot be kept never loops, and not when the
// compositor's socket is gone too (logout, a crashed shell).

var displayLostStart = time.Now()

func init() { platform.SetDisplayLost(relaunchAfterDisplayLost) }

var displayLostDelay = 3 // seconds

func relaunchAfterDisplayLost() {
	if launchedByDev() || time.Since(displayLostStart) < time.Minute {
		return
	}
	sock := waylandSocket()
	if sock == "" {
		return
	}
	c, err := net.DialTimeout("unix", sock, 300*time.Millisecond)
	if err != nil {
		return
	}
	c.Close()
	cmd := exec.Command("/bin/sh", displayLostArgs(sock, startExe, os.Args[1:])...)
	cmd.Dir = startDir
	// Its own session: nothing of this process's ending reaches it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		log.Printf("mygo: the Wayland connection was lost; could not start the app again: %v", err)
		return
	}
	_ = cmd.Process.Release()
	log.Printf("mygo: the Wayland connection was lost; the app starts again in %ds", displayLostDelay)
}

// displayLostArgs is /bin/sh's command line: wait, check the compositor's
// socket is still there, then run the app with its arguments.
func displayLostArgs(sock, exe string, args []string) []string {
	script := "sleep " + strconv.Itoa(displayLostDelay) + `; [ -S "$1" ] || exit 0; shift; exec "$@"`
	return append([]string{"-c", script, "sh", sock, exe}, args...)
}

// waylandSocket is the compositor's socket path, "" off Wayland.
func waylandSocket() string {
	d := os.Getenv("WAYLAND_DISPLAY")
	if d == "" {
		return ""
	}
	if filepath.IsAbs(d) {
		return d
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, d)
}
