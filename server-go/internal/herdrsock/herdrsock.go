// Package herdrsock makes one herdr socket call for Node's herdr client.
//
// herdr's API server reads a new connection's request line without
// blocking and, when nothing has come yet, sleeps 100ms before it looks
// again (CONNECTION_POLL_INTERVAL in herdr's src/api/server.rs). Node can
// only write once its 'connect' callback runs, a turn of the event loop
// after the kernel connected, and herdr's first read beats it on about a
// third to half of the calls: every keystroke, screen read and nudge then
// waits 100ms more (Discord: tangcuyu, "interacting through Alma lags
// behind the herdr app"). Go's Dial returns connected and the Write goes
// out at once, before herdr looks, so Node hands the exchange to Go.
package herdrsock

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"syscall"
	"time"
)

// Path is where Node POSTs a call (behind the bridge secret).
const Path = "/__alma_go/herdr-socket-call"

// MaxLine is the longest answer read (MAX_LINE in electron/herdr/client.ts).
const MaxLine = 64 * 1024 * 1024

// Request is one call: the socket's path, the request line (with or
// without its newline) and how long the whole exchange may take.
type Request struct {
	Socket    string `json:"socket"`
	Line      string `json:"line"`
	TimeoutMs int    `json:"timeoutMs"`
}

// Failure is the answer when the call did not get a line back; Code is
// what Node's HerdrRpcError carries.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Call dials socket, writes line and returns herdr's answer line, newline
// cut. code is "" on success.
func Call(socket, line string, timeout time.Duration) (answer string, code string, err error) {
	if timeout <= 0 || timeout > 10*time.Minute {
		timeout = 10 * time.Second
	}
	deadline := time.Now().Add(timeout)
	c, err := net.DialTimeout("unix", socket, timeout)
	if err != nil {
		return "", "herdr_unavailable", dialError(socket, err)
	}
	defer c.Close()
	_ = c.SetDeadline(deadline)
	if len(line) == 0 || line[len(line)-1] != '\n' {
		line += "\n"
	}
	if _, err := io.WriteString(c, line); err != nil {
		return "", "herdr_unavailable", err
	}
	r := bufio.NewReaderSize(c, 64*1024)
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > MaxLine {
			return "", "too_large", errors.New("herdr answer too large")
		}
		if err == nil {
			return string(buf[:len(buf)-1]), "", nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return "", "timeout", errors.New(lineMethod(line) + " timed out")
		}
		return "", "herdr_unavailable", errors.New("herdr closed the connection")
	}
}

// Serve answers Path: 200 with the answer line as the body, or 502 with a
// Failure. Only an absolute socket path is dialed.
func Serve(w http.ResponseWriter, r *http.Request) {
	var req Request
	if err := json.NewDecoder(io.LimitReader(r.Body, MaxLine)).Decode(&req); err != nil || !filepath.IsAbs(req.Socket) {
		fail(w, http.StatusBadRequest, "bad_request", "need an absolute socket path and a line")
		return
	}
	answer, code, err := Call(req.Socket, req.Line, time.Duration(req.TimeoutMs)*time.Millisecond)
	if err != nil {
		fail(w, http.StatusBadGateway, code, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	_, _ = io.WriteString(w, answer)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Failure{Code: code, Message: message})
}

// dialError is Node's net error message for a failed unix connect
// ("connect ENOENT <path>"): the relay answers what Node's own dial would.
func dialError(socket string, err error) error {
	for _, e := range []syscall.Errno{syscall.ENOENT, syscall.ECONNREFUSED, syscall.EACCES, syscall.ENOTDIR, syscall.ENOTSOCK} {
		if errors.Is(err, e) {
			return errors.New("connect " + errnoName(e) + " " + socket)
		}
	}
	return err
}

func errnoName(e syscall.Errno) string {
	switch e {
	case syscall.ENOENT:
		return "ENOENT"
	case syscall.ECONNREFUSED:
		return "ECONNREFUSED"
	case syscall.EACCES:
		return "EACCES"
	case syscall.ENOTDIR:
		return "ENOTDIR"
	}
	return "ENOTSOCK"
}

// lineMethod is the request's method, for Node's "<method> timed out".
func lineMethod(line string) string {
	var req struct {
		Method any `json:"method"`
	}
	_ = json.Unmarshal([]byte(line), &req)
	if m, ok := req.Method.(string); ok {
		return m
	}
	return "undefined"
}
