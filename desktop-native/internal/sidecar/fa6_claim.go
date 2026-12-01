package sidecar

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// What already holds the port when the app starts (X: DgdOahd58462: after
// an update the window came up with a spinner for a sidebar and no models,
// relaunching did not help, a reboot did):
//
//   - Alma's own server that no running Alma started (an earlier run's,
//     left by a crash or an update, maybe an older version whose Node half
//     never comes back while Go's /api/health still says ok) is stopped and
//     replaced, healthy or not. It is Alma's when it is the pid file's
//     server, or its program lies in this app's own bundle.
//   - Anything else that answers /api/health is attached to (the Electron
//     app, an alma-server the user runs).
//   - Anything else that holds the port without answering is left alone,
//     and the app's server starts on the next free port. The server used to
//     be started on the held port anyway: it moved itself up a port
//     (server-go listen, server.ts findAvailablePort) while the app waited
//     on the held one for as long as the stray process lived.
//
// Should the server move up a port all the same, the app follows it there
// (fa6Follow).

// fa6Claim clears port of an earlier run's server and reports whether the
// app should attach to what answers there.
func fa6Claim(ctx context.Context, base string, port int) (attach bool) {
	healthy := Healthy(ctx, base)
	if healthy && fa6ForeignUser(ctx, base) {
		// Another user signed in on this computer runs Alma: its server
		// holds the port, and its chats, settings and keys are its own. Ours
		// starts on the next free port (Discord: Alex).
		log.Printf("backend: port %d is another user's alma-server; starting ours on a free port", port)
		return false
	}
	pid := fa6ListenerPid(port)
	if pid <= 0 || pid == os.Getpid() {
		return healthy
	}
	cmd := fa6Command(pid)
	if fa6Ours(pid, cmd, port) && !fa6OwnerRuns(port, pid) {
		state := "does not answer"
		if healthy {
			state = "answers"
		}
		log.Printf("backend: alma-server %d on port %d was left by an earlier run (%s): stopping it — %s", pid, port, state, cmd)
		fa6Terminate(pid)
		fa6RemovePidOf(port, pid)
		fa6WaitFree(port, 3*time.Second)
		return false
	}
	if !healthy {
		log.Printf("backend: port %d is held by pid %d, which does not answer (%s)", port, pid, cmd)
	}
	return healthy
}

// fa6BundlePrefix is this app's bundled server directory with a trailing
// separator, or "" when the app runs without one (dev, ALMA_SERVER_CMD).
var fa6BundlePrefix = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := BundleDir(exe)
	if resolveBundle(dir) == nil {
		return ""
	}
	return dir + string(filepath.Separator)
}

// fa6Ours reports whether the process pid, running cmd, is an Alma server
// this app's install started: the pid file's (still running the program it
// names), or a program in its bundle.
func fa6Ours(pid int, cmd string, port int) bool {
	if p, name, _, ok := fa6PidEntry(port); ok && p == pid && name != "" && strings.Contains(cmd, name) {
		return true
	}
	prefix := fa6BundlePrefix()
	return prefix != "" && strings.HasPrefix(cmd, prefix)
}

// fa6OwnerRuns reports whether an Alma that still runs started the server
// pid, as its pid file says. A pid of an app long gone that another
// program now has is not one (fa6ReapOrphan took it for a running Alma's).
func fa6OwnerRuns(port, pid int) bool {
	p, _, owner, ok := fa6PidEntry(port)
	if !ok || p != pid || owner <= 1 {
		return false
	}
	if owner == os.Getpid() {
		return true
	}
	if !fa6Alive(owner) {
		return false
	}
	exe, err := os.Executable()
	cmd := fa6Command(owner)
	return err != nil || cmd == "" || strings.Contains(cmd, filepath.Base(exe))
}

func fa6RemovePidOf(port, pid int) {
	if p, _, _, ok := fa6PidEntry(port); ok && p == pid {
		fa6RemovePid(port)
	}
}

// fa6PidEntry reads the pid file of port: the server's pid, its program
// and its app's pid.
func fa6PidEntry(port int) (pid int, name string, owner int, ok bool) {
	f := fa6PidFile(port)
	if f == "" {
		return 0, "", 0, false
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return 0, "", 0, false
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	pid, err = strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || pid <= 1 {
		return 0, "", 0, false
	}
	if len(lines) >= 2 {
		name = strings.TrimSpace(lines[1])
	}
	if len(lines) >= 3 {
		owner, _ = strconv.Atoi(strings.TrimSpace(lines[2]))
	}
	return pid, name, owner, true
}

// fa6Held reports whether something accepts connections on port.
func fa6Held(port int) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// fa6WaitFree waits up to d for port to be let go of.
func fa6WaitFree(port int, d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) && fa6Held(port) {
		time.Sleep(100 * time.Millisecond)
	}
}

// fa6FreePort is port when nothing holds it, else the first free one of the
// next hundred (the range the servers move up in), else port.
func fa6FreePort(port int) int {
	for p := port; p < port+100 && p <= 65535; p++ {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		l.Close()
		if !fa6Held(p) { // a listener on another address of p
			return p
		}
	}
	return port
}

// fa6Follow, while the server starts and does not answer where it was
// told to listen, looks for where it does listen (a port taken after the
// app's check: it moves up by itself) and takes that address when it
// answers there. Only until StartWith returns: the app has not used the
// address yet.
func (s *Server) fa6Follow(ctx context.Context) bool {
	s.mu.Lock()
	pid, port := 0, s.Port
	if s.cmd != nil && s.cmd.Process != nil && !s.settled {
		pid = s.cmd.Process.Pid
	}
	s.mu.Unlock()
	if pid <= 0 {
		return false
	}
	for _, p := range fa6ListenPorts(pid) {
		base := fmt.Sprintf("http://127.0.0.1:%d", p)
		if p == port || !Healthy(ctx, base) {
			continue
		}
		log.Printf("backend: alma-server listens on port %d, not %d", p, port)
		s.mu.Lock()
		s.Port, s.BaseURL = p, base
		s.mu.Unlock()
		return true
	}
	return false
}

func (s *Server) base() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.BaseURL
}

// fa6ForeignUser reports whether the server at base says it runs as another
// user than this app (GET /api/health's uid). A server that does not say
// (an older one, or Windows) is not taken for another user's.
func fa6ForeignUser(ctx context.Context, base string) bool {
	me := os.Getuid()
	if me < 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var h struct {
		UID *int `json:"uid"`
	}
	if json.NewDecoder(resp.Body).Decode(&h) != nil || h.UID == nil {
		return false
	}
	return *h.UID != me
}
