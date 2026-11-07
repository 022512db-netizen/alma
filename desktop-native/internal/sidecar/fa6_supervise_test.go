package sidecar

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The fake server also tells its pid and exits on request.
func init() {
	if os.Getenv("SIDECAR_FAKE_SERVER") != "1" {
		return
	}
	http.HandleFunc("/fa6/pid", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strconv.Itoa(os.Getpid()))
	})
	http.HandleFunc("/fa6/exit", func(w http.ResponseWriter, r *http.Request) {
		go func() { time.Sleep(50 * time.Millisecond); os.Exit(3) }()
	})
}

func fa6Get(base, path string) string {
	c := http.Client{Timeout: time.Second}
	resp, err := c.Get(base + path)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func fa6Fake(t *testing.T) (exe string) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_SERVER_CMD", exe)
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_FA6_NO_FIXPATH", "1")
	return exe
}

// A server that dies is started again; Stop ends it at once, on Windows too.
func TestFa6Respawn(t *testing.T) {
	fa6Fake(t)
	old := fa6Restarts
	fa6Restarts = []time.Duration{100 * time.Millisecond}
	defer func() { fa6Restarts = old }()
	port := freePort(t)
	s, err := StartWith(context.Background(), Options{Port: port, Attach: true, Env: []string{"SIDECAR_FAKE_SERVER=1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	pid1 := fa6Get(s.BaseURL, "/fa6/pid")
	if pid1 == "" {
		t.Fatal("no pid")
	}
	if runtime.GOOS == "windows" {
		n, _ := strconv.Atoi(pid1)
		if !fa6InJob(n) {
			t.Error("the server is not in a job object")
		}
	} else if _, err := os.Stat(fa6PidFile(port)); err != nil {
		t.Errorf("no pid file: %v", err)
	}
	fa6Get(s.BaseURL, "/fa6/exit")
	deadline := time.Now().Add(15 * time.Second)
	var pid2 string
	for time.Now().Before(deadline) {
		if pid2 = fa6Get(s.BaseURL, "/fa6/pid"); pid2 != "" && pid2 != pid1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pid2 == "" || pid2 == pid1 {
		t.Fatalf("not started again (pid %s, then %q)", pid1, pid2)
	}
	start := time.Now()
	s.Stop()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Stop took %v", d)
	}
	time.Sleep(500 * time.Millisecond) // the supervisor must not start it again
	if Healthy(context.Background(), s.BaseURL) {
		t.Error("a server answers after Stop")
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(fa6PidFile(port)); err == nil {
			t.Error("the pid file is left")
		}
	}
}

// A server left by a crashed run (its pid file names it) is stopped and a
// new one owned, instead of being attached to.
func TestFa6ReapOrphan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the job object ends it with the app")
	}
	exe := fa6Fake(t)
	port := freePort(t)
	orphan := exec.Command(exe)
	orphan.Env = append(os.Environ(), "SIDECAR_FAKE_SERVER=1", "ALMA_PORT="+strconv.Itoa(port))
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { orphan.Wait(); close(done) }()
	defer orphan.Process.Kill()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	for i := 0; i < 100 && !Healthy(context.Background(), base); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	fa6WritePid(port, orphan.Process.Pid, exe, 0)
	s, err := StartWith(context.Background(), Options{Port: port, Attach: true, Env: []string{"SIDECAR_FAKE_SERVER=1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the orphan still runs")
	}
	if !s.Owned || strings.TrimSpace(fa6Get(base, "/fa6/pid")) == strconv.Itoa(orphan.Process.Pid) {
		t.Fatalf("attached to the orphan: %+v", s)
	}
	// A pid file naming another program is not acted on.
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Skip(err)
	}
	defer other.Process.Kill()
	otherDone := make(chan struct{})
	go func() { other.Wait(); close(otherDone) }()
	fa6WritePid(port+1, other.Process.Pid, exe, 0)
	fa6ReapOrphan(context.Background(), "http://127.0.0.1:1", port+1)
	select {
	case <-otherDone:
		t.Error("killed a process that is not ours")
	case <-time.After(500 * time.Millisecond):
	}
	// Nor one whose app still runs (attaching from a second StartWith).
	fa6WritePid(port+2, other.Process.Pid, "sleep", os.Getpid())
	fa6ReapOrphan(context.Background(), "http://127.0.0.1:1", port+2)
	select {
	case <-otherDone:
		t.Error("killed the server of a running app")
	case <-time.After(500 * time.Millisecond):
	}
	fa6RemovePid(port + 2)
}
