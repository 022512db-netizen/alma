//go:build windows

package herdr

import (
	"bufio"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// ipcCall is one JSON-lines call on a named pipe (net.createConnection of
// a \\.\pipe\ path in Node). A pipe whose instances are all busy is waited
// for until the deadline. The handle is opened for overlapped I/O, so
// os.NewFile puts it on the runtime's poller and the deadline holds.
func ipcCall(pipe, line string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	name, err := windows.UTF16PtrFromString(pipe)
	if err != nil {
		return "", err
	}
	var h windows.Handle
	for {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) || time.Now().After(deadline) {
			return "", err
		}
		time.Sleep(20 * time.Millisecond)
	}
	f := os.NewFile(uintptr(h), pipe)
	defer f.Close()
	_ = f.SetDeadline(deadline)
	if len(line) == 0 || line[len(line)-1] != '\n' {
		line += "\n"
	}
	if _, err := io.WriteString(f, line); err != nil {
		return "", err
	}
	s, err := bufio.NewReaderSize(f, 64*1024).ReadString('\n')
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return "", errors.New("timed out")
		}
		return "", errors.New("herdr closed the connection")
	}
	return s[:len(s)-1], nil
}

// windowsPipes is core-client.ts windowsPipes: the pipes open here.
func windowsPipes() []string {
	name, err := windows.UTF16PtrFromString(`\\.\pipe\*`)
	if err != nil {
		return nil
	}
	var fd windows.Win32finddata
	h, err := windows.FindFirstFile(name, &fd)
	if err != nil {
		return nil
	}
	defer windows.FindClose(h)
	var out []string
	for {
		out = append(out, windows.UTF16ToString(fd.FileName[:]))
		if windows.FindNextFile(h, &fd) != nil {
			return out
		}
	}
}
