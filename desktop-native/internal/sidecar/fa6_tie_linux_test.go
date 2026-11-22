package sidecar

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestFA6TiedServerDiesWithApp: an app killed outright (as GDK's _exit on a
// dropped Wayland connection) takes its server with it.
func TestFA6TiedServerDiesWithApp(t *testing.T) {
	if os.Getenv("FA6_TIE_HELPER") == "1" {
		// The "app": start the "server" tied to us from a goroutine that
		// then ends, print its pid, and wait to be killed.
		cmd := exec.Command("sleep", "60")
		done := make(chan struct{})
		if err := fa6StartTied(cmd, done); err != nil {
			fmt.Println("err", err)
			os.Exit(1)
		}
		go func() { _ = cmd.Wait(); close(done) }()
		fmt.Println(cmd.Process.Pid)
		select {}
	}
	app := exec.Command(os.Args[0], "-test.run=^TestFA6TiedServerDiesWithApp$")
	app.Env = append(os.Environ(), "FA6_TIE_HELPER=1")
	out, err := app.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("helper said %q", line)
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(300 * time.Millisecond) // let the runtime retire idle threads, if it would
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("server died while the app still ran")
	}
	_ = app.Process.Kill()
	_ = app.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		// The server is the helper's child, reparented to init (or a
		// subreaper) once the helper dies: gone or a zombie both count.
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil || strings.Contains(string(b), ") Z ") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server outlived the app")
}
