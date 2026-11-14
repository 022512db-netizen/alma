package terminal

import (
	"errors"
	"io"
	"sync"
)

// deadProc is a session whose process never ran (see failedProc): it
// shows out, then exits with 1.
type deadProc struct {
	mu   sync.Mutex
	out  []byte
	done bool
}

func (p *deadProc) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.out) == 0 {
		return 0, io.EOF
	}
	n := copy(b, p.out)
	p.out = p.out[n:]
	return n, nil
}

func (p *deadProc) Write([]byte) error { return nil }

func (p *deadProc) Resize(int32, int32) error { return nil }

func (p *deadProc) Kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return errors.New("kill ESRCH")
	}
	return nil
}

func (p *deadProc) Wait() int {
	p.mu.Lock()
	p.done = true
	p.mu.Unlock()
	return 1
}

func (p *deadProc) Close() {}
