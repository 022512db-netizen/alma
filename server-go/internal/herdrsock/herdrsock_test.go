//go:build !windows

package herdrsock

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeHerdr listens like herdr's API server: each connection gets its
// request line read without blocking, and a read that finds nothing yet
// sleeps poll before looking again. It reports how many first reads found
// nothing, the wait the 100ms poll turns into.
func fakeHerdr(t *testing.T, poll time.Duration, answer func(line string) string) (sock string, misses func() int) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock = filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	missed := make(chan int, 1)
	missed <- 0
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rc, err := c.(*net.UnixConn).SyscallConn()
				if err != nil {
					return
				}
				var line []byte
				b := make([]byte, 1)
				first := true
				for {
					// One read that never waits, as herdr's poll_local_stream_read.
					var n int
					var rerr error
					_ = rc.Read(func(fd uintptr) bool {
						n, rerr = syscall.Read(int(fd), b)
						return true
					})
					if n == 1 {
						line = append(line, b[0])
						if b[0] == '\n' {
							break
						}
						first = false
						continue
					}
					if rerr == syscall.EAGAIN {
						if first {
							m := <-missed
							missed <- m + 1
							first = false
						}
						time.Sleep(poll)
						continue
					}
					return
				}
				_ = c.SetWriteDeadline(time.Time{})
				c.Write([]byte(answer(strings.TrimSuffix(string(line), "\n")) + "\n"))
			}(c)
		}
	}()
	return sock, func() int { m := <-missed; missed <- m; return m }
}

func TestCallAnswers(t *testing.T) {
	sock, _ := fakeHerdr(t, 100*time.Millisecond, func(l string) string { return `{"id":"1","result":{"echo":` + l + `}}` })
	got, code, err := Call(sock, `{"id":"1","method":"ping"}`, time.Second)
	if err != nil || code != "" {
		t.Fatal(code, err)
	}
	if got != `{"id":"1","result":{"echo":{"id":"1","method":"ping"}}}` {
		t.Fatalf("answer %q", got)
	}
}

// The request is written before herdr's first read, so herdr's 100ms poll
// never runs: 50 calls stay far below one poll each.
func TestCallBeatsHerdrsPoll(t *testing.T) {
	sock, misses := fakeHerdr(t, 100*time.Millisecond, func(string) string { return `{"id":"x","result":{}}` })
	start := time.Now()
	slow := 0
	for i := 0; i < 50; i++ {
		s := time.Now()
		if _, _, err := Call(sock, `{"id":"x","method":"ping"}`, time.Second); err != nil {
			t.Fatal(err)
		}
		if time.Since(s) > 60*time.Millisecond {
			slow++
		}
	}
	if slow > 3 {
		t.Fatalf("%d of 50 calls waited for herdr's poll (misses %d, %v in all)", slow, misses(), time.Since(start))
	}
}

// The fake is herdr's: a request written a moment after connecting, as
// Node's 'connect' callback writes it, waits out the poll.
func TestLateWriterWaitsForThePoll(t *testing.T) {
	sock, misses := fakeHerdr(t, 100*time.Millisecond, func(string) string { return "{}" })
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(5 * time.Millisecond)
	s := time.Now()
	c.Write([]byte("{}\n"))
	bufio.NewReader(c).ReadString('\n')
	if d := time.Since(s); d < 50*time.Millisecond || misses() != 1 {
		t.Fatalf("answered in %v with %d misses; the fake should have slept its poll", d, misses())
	}
}

func TestCallFailures(t *testing.T) {
	// The messages are Node's own dial's (client.ts), so the relay is
	// invisible in what a caller reads.
	none := filepath.Join(t.TempDir(), "none.sock")
	if _, code, err := Call(none, "x", time.Second); code != "herdr_unavailable" || err.Error() != "connect ENOENT "+none {
		t.Fatalf("missing socket: %q %v", code, err)
	}
	sock, _ := fakeHerdr(t, time.Millisecond, func(string) string { time.Sleep(300 * time.Millisecond); return "{}" })
	if _, code, err := Call(sock, `{"id":"1","method":"pane.read","params":{}}`, 50*time.Millisecond); code != "timeout" || err.Error() != "pane.read timed out" {
		t.Fatalf("slow herdr: %q %v", code, err)
	}
}

func TestServe(t *testing.T) {
	sock, _ := fakeHerdr(t, time.Millisecond, func(string) string { return `{"id":"a","result":{"ok":true}}` })
	post := func(body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		Serve(w, httptest.NewRequest(http.MethodPost, Path, bytes.NewReader(b)))
		return w
	}
	w := post(Request{Socket: sock, Line: `{"id":"a"}`, TimeoutMs: 1000})
	if w.Code != 200 || w.Body.String() != `{"id":"a","result":{"ok":true}}` {
		t.Fatalf("ok: %d %q", w.Code, w.Body.String())
	}
	if w := post(Request{Socket: "rel.sock", Line: "x"}); w.Code != 400 {
		t.Fatalf("relative path: %d", w.Code)
	}
	w = post(Request{Socket: filepath.Join(t.TempDir(), "gone.sock"), Line: "x", TimeoutMs: 100})
	var f Failure
	_ = json.NewDecoder(bufio.NewReader(w.Body)).Decode(&f)
	if w.Code != 502 || f.Code != "herdr_unavailable" {
		t.Fatalf("gone: %d %+v", w.Code, f)
	}
}
