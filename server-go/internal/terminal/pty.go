package terminal

// Spec is what a PTY runs: node-pty's spawn(file, args, {cwd, env}) after
// node-pty's own option handling (Node computes it: see the "spec" op of
// /__alma_go/terminal).
type Spec struct {
	File string
	Args []string
	Cwd  string
	Env  []string // "KEY=value", in order
}

// proc is one running PTY and its process.
type proc interface {
	// Read returns output; an error is the end of output.
	Read(p []byte) (int, error)
	// Write sends input (a whole buffer, blocking until it is taken).
	Write(p []byte) error
	// Resize sets the grid (node-pty passes Int32Value to the OS).
	Resize(cols, rows int32) error
	// Kill is node-pty's kill(): SIGHUP to the process on Unix, the
	// whole console process tree on Windows.
	Kill() error
	// Wait blocks until the process exits and returns node-pty's exitCode.
	Wait() int
	// Close releases the PTY once the session is over.
	Close()
}

// exitDrain says how long output may still arrive after the process
// exited before the exit is reported: node-pty waits for the socket to
// close, at most 200 ms on Unix; on Windows it waits for 1 s without data.
type exitDrain struct {
	quiet bool // the wait restarts on each chunk (Windows)
	after int  // milliseconds
}
