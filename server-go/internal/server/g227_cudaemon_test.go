//go:build !windows

package server

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/activity/recorder"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// G227: with Node idle the computer-use routes' daemon is Go's.
func TestG227IdleCUDaemon(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "fakecu")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/yetone/alma/server-go/contract/fakecu").CombinedOutput(); err != nil {
		t.Fatalf("build fakecu: %v\n%s", err, out)
	}
	frames := t.TempDir()
	t.Setenv("ALMA_TEST_FAKECU_FRAMES", frames)
	data, err := os.MkdirTemp("/tmp", "cu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	t.Setenv("ALMA_DATA_DIR", data)
	script := filepath.Join(root, "out", "server.mjs")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), nodeScript: script, nodeEnv: []string{"ALMA_APP_PATH=" + filepath.Join(root, "app")}}
	ctx := context.Background()

	// No helper: Node's helper_missing.
	d, err := s.computerUseDaemon(ctx, true)
	if err != nil || d.HelperPath != nil || jsonx.MarshalString(d.Error) != `{"code":"helper_missing","message":"`+cuHelperMissing+`"}` {
		t.Fatalf("missing: %+v %v", d, err)
	}

	s.nodeEnv = append(s.nodeEnv, "ALMA_TEST_COMPUTER_USE_HELPER="+bin)
	d, err = s.computerUseDaemon(ctx, true)
	if err != nil || d.HelperPath == nil || *d.HelperPath != bin || d.Error != nil || d.SocketPath != recorder.CUSocketPath(data, bin) {
		t.Fatalf("ensure: %+v %v", d, err)
	}
	c, err := net.Dial("unix", d.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if !s.goCU().Started() {
		t.Fatal("not spawned by Go")
	}

	// Shutdown: the daemon Go holds is asked to stop.
	if err := s.computerUseShutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(fakeLines(t, frames), ","), "cmd shutdown") {
		t.Fatalf("log %v", fakeLines(t, frames))
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := net.Dial("unix", d.SocketPath)
		if err != nil {
			break
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("daemon kept")
		}
		time.Sleep(20 * time.Millisecond)
	}

	t.Setenv("ALMA_NODE_IDLE_CUDAEMON", "1")
	if _, ok := s.idleCUEnsure(); ok {
		t.Fatal("kill switch")
	}
	t.Setenv("ALMA_NODE_IDLE_CUDAEMON", "")

	// Quitting: helper_stopped.
	s.pipClose()
	d, ok := s.idleCUEnsure()
	if !ok || jsonx.MarshalString(d.Error) != `{"code":"helper_stopped","message":"Alma is quitting."}` {
		t.Fatalf("quitting: %+v %v", d, ok)
	}
}

func fakeLines(t *testing.T, dir string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
