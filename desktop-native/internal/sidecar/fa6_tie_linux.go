package sidecar

import (
	"os/exec"
	"runtime"
	"syscall"
)

// fa6StartTied starts cmd so that it ends with the app: the kernel sends it
// SIGTERM when the app dies, by any route. A Wayland compositor that drops
// the window makes GDK _exit(1), and the server used to keep running headless
// until the next launch stopped it (Discord: Swann). The signal is tied to
// the thread that forked, not the process, so the start runs on a thread kept
// locked until the server exits: the Go runtime retires a locked thread
// whose goroutine ends, and with it would go the server.
func fa6StartTied(cmd *exec.Cmd, done <-chan struct{}) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		err := cmd.Start()
		errc <- err
		if err == nil {
			<-done
		}
		runtime.UnlockOSThread()
	}()
	return <-errc
}
