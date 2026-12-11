//go:build windows

package herdr

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// pipeServer is a Herdr Core on a real named pipe: one instance, one
// connection, answer for its request line (no answer when answer is "").
func pipeServer(t *testing.T, name, answer string) {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(`\\.\pipe\` + name)
	h, err := windows.CreateNamedPipe(p, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, 1, 65536, 65536, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(h), name)
	t.Cleanup(func() { f.Close() })
	go func() {
		if err := windows.ConnectNamedPipe(h, nil); err != nil && err != windows.ERROR_PIPE_CONNECTED {
			return
		}
		line, err := bufio.NewReader(f).ReadString('\n')
		if err != nil || answer == "" {
			return
		}
		if strings.Contains(line, `"method":"terminal.list"`) {
			f.Write([]byte(answer + "\n"))
		}
	}()
}

func TestRealPipes(t *testing.T) {
	user := username()
	session := "almatest" + strconv.Itoa(os.Getpid())
	name := "herdr-core-" + user + "-" + session + ".sock"
	pipeServer(t, name, `{"jsonrpc":"2.0","id":1,"result":{"terminals":[]}}`)
	found := false
	for _, n := range windowsPipes() {
		found = found || n == name
	}
	if !found {
		t.Fatalf("windowsPipes does not list %s", name)
	}
	// Probe as Node's hub would, from HC_SESSION.
	p := &Probe{Env: func(k string) string {
		if k == "HC_SESSION" {
			return session
		}
		return os.Getenv(k)
	}, Home: os.Getenv("USERPROFILE"), GOOS: "windows"}
	if r := p.Check(); !r.Online || r.Where != `\\.\pipe\`+name {
		t.Fatalf("probe: %+v, candidates %v", r, p.CoreSockets())
	}
	// A pipe that takes the request and never answers: the deadline holds.
	silent := "herdr-core-" + user + "-" + session + "x.sock"
	pipeServer(t, silent, "")
	start := time.Now()
	if _, err := ipcCall(`\\.\pipe\`+silent, `{"jsonrpc":"2.0","id":1,"method":"terminal.list","params":{}}`, 300*time.Millisecond); err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("silent pipe: %v after %v", err, time.Since(start))
	}
	// No such pipe.
	if _, err := ipcCall(`\\.\pipe\herdr-core-none-`+session+`.sock`, "{}", time.Second); err == nil {
		t.Fatal("a missing pipe answered")
	}
}

// TestRealCore probes a real Herdr Core server the caller started under
// its own session (ALMA_HERDR_REAL_CORE_SESSION, e.g. `$env:HC_SESSION=x;
// hc server start`), as Node's hub would. Skipped without one.
func TestRealCore(t *testing.T) {
	session := os.Getenv("ALMA_HERDR_REAL_CORE_SESSION")
	if session == "" {
		t.Skip("no ALMA_HERDR_REAL_CORE_SESSION")
	}
	p := &Probe{Env: func(k string) string {
		if k == "HC_SESSION" {
			return session
		}
		return os.Getenv(k)
	}, Home: os.Getenv("USERPROFILE"), GOOS: "windows"}
	r := p.Check()
	t.Logf("probe: %+v; candidates %v; pipes %v", r, p.CoreSockets(), windowsPipes())
	if !r.Online {
		t.Fatal("a running core is offline to the probe")
	}
}
