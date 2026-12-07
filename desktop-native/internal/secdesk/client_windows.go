//go:build windows

package secdesk

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// Client is the app's line to the service. It is safe for concurrent use
// (calls are serialized) and reconnects after a broken pipe.
type Client struct {
	mu sync.Mutex
	f  *os.File
	r  *bufio.Reader
	w  *bufio.Writer
}

// ErrNoService: the service isn't installed or isn't running.
var ErrNoService = errors.New("the Alma Screen service isn't running")

func (c *Client) dialLocked() error {
	if c.f != nil {
		return nil
	}
	want := servicePID()
	if want == 0 {
		return ErrNoService
	}
	const fileReadData, fileWriteData = 0x1, 0x2
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(PipeName), fileReadData|fileWriteData|windows.SYNCHRONIZE,
		0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoService, err)
	}
	// The other end must be the service itself: what we send it can be a
	// password.
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(h, &pid); err != nil || pid != want {
		windows.CloseHandle(h)
		return fmt.Errorf("%w: the pipe isn't the service's", ErrNoService)
	}
	f := os.NewFile(uintptr(h), PipeName)
	c.f, c.r, c.w = f, bufio.NewReaderSize(f, 1<<20), bufio.NewWriterSize(f, 64<<10)
	reply, err := c.callLocked(OpHello, nil)
	if err == nil && (len(reply) < 8 || binary.LittleEndian.Uint32(reply) != Version) {
		err = ErrOldService
	}
	if err != nil {
		c.closeLocked()
		return err
	}
	return nil
}

// ErrOldService: the installed service speaks another version; installing
// again updates it.
var ErrOldService = errors.New("the Alma Screen service needs an update")

func (c *Client) closeLocked() {
	if c.f != nil {
		c.f.Close()
	}
	c.f, c.r, c.w = nil, nil, nil
}

// Close drops the connection.
func (c *Client) Close() {
	c.mu.Lock()
	c.closeLocked()
	c.mu.Unlock()
}

func (c *Client) callLocked(op byte, body []byte) ([]byte, error) {
	if err := WriteRequest(c.w, op, body); err != nil {
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	return ReadReply(c.r)
}

// Call sends one request, reconnecting once if the line was broken.
func (c *Client) Call(op byte, body []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for try := 0; ; try++ {
		if err := c.dialLocked(); err != nil {
			return nil, err
		}
		reply, err := c.callLocked(op, body)
		var remote *ErrRemote
		if err == nil || errors.As(err, &remote) {
			return reply, err
		}
		c.closeLocked()
		if try > 0 {
			return nil, err
		}
	}
}

// State asks what the console's screen is.
func (c *Client) State() (State, error) {
	b, err := c.Call(OpState, nil)
	if err != nil {
		return State{}, err
	}
	return DecodeState(b)
}

// Grab captures req; same is true when nothing changed since the last
// grab of the same request (px is then nil).
func (c *Client) Grab(req GrabRequest) (px []byte, same bool, err error) {
	b, err := c.Call(OpGrab, req.Encode())
	if err != nil {
		return nil, false, err
	}
	if len(b) == 1 && b[0] == 1 {
		return nil, true, nil
	}
	if len(b) != 1+req.W*req.H*4 {
		return nil, false, errors.New("secdesk: short grab")
	}
	return b[1:], false, nil
}

// Input sends n raw INPUT structs.
func (c *Client) Input(raw []byte, n int) error {
	_, err := c.Call(OpInput, EncodeInput(raw, n))
	return err
}

// InputSecure is Input refused (ErrNotSecure) unless the input desktop is
// a secure one.
func (c *Client) InputSecure(raw []byte, n int) error {
	_, err := c.Call(OpInputSecure, EncodeInput(raw, n))
	var remote *ErrRemote
	if errors.As(err, &remote) && remote.Msg == ErrNotSecure.Error() {
		return ErrNotSecure
	}
	return err
}

// SAS sends Ctrl+Alt+Del.
func (c *Client) SAS() error {
	_, err := c.Call(OpSAS, nil)
	return err
}

// PrimaryRect is the primary monitor's rect in physical pixels.
func PrimaryRect() Rect {
	setDPIAware()
	gsm := user32.NewProc("GetSystemMetrics")
	w, _, _ := gsm.Call(0)
	h, _, _ := gsm.Call(1)
	return Rect{0, 0, int32(w), int32(h)}
}

func setDPIAware() {
	if pSetDpiAwarenessContext.Find() == nil {
		pSetDpiAwarenessContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	}
}
