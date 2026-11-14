package agents

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
	"time"
	"unicode/utf8"
)

// maxBuffer is execFile's default maxBuffer (1024 * 1024 bytes per stream).
const maxBuffer = 1024 * 1024

// capBuffer keeps at most maxBuffer bytes and remembers an overflow.
type capBuffer struct {
	bytes.Buffer
	over bool
}

func (b *capBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxBuffer {
		b.over = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

// probe is promisify(execFile)(name, args, { encoding: 'utf-8', timeout }):
// ok is false where execFile rejects (a spawn error, a non-zero exit, a
// signal, the timeout's SIGTERM); sure is false where its answer might
// differ (an overflowing stream, which Node kills the child over, or output
// that is not UTF-8, which Node decodes with U+FFFD).
func probe(ctx context.Context, name string, args []string, timeout time.Duration) (stdout []byte, ok, sure bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	var out, errOut capBuffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	if out.over || errOut.over {
		return nil, false, false
	}
	if err != nil {
		return nil, false, true
	}
	if !utf8.Valid(out.Bytes()) {
		return nil, false, false
	}
	return out.Bytes(), true, true
}
