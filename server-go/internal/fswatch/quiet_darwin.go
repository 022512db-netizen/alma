//go:build darwin

package fswatch

import (
	"strings"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// Quiet says whether anything under a folder may have changed: a caller
// notes Seq, reads the folder, and while Seq stays the same what it read
// stands. It costs one FSEvents stream of folders (not files), nothing per
// file, and nothing while the folder is still.
type Quiet struct {
	s   *fseStream
	seq atomic.Uint64
}

// quietLatency gathers a burst (a build writing thousands of files) into
// one event a second; the first comes at once.
const quietLatency = 1.0

// WatchQuiet watches root, but for its child folder skip ("" for none).
func WatchQuiet(root, skip string) (*Quiet, error) {
	var fs unix.Statfs_t
	if err := unix.Statfs(root, &fs); err == nil && fs.Flags&unix.MNT_LOCAL == 0 {
		return nil, ErrNotLocal
	}
	q := &Quiet{}
	s, err := openFSEvents(root, quietLatency, fseNoDefer, func(rel string, all bool) {
		if !all && skip != "" && (rel == skip || strings.HasPrefix(rel, skip+"/")) {
			return
		}
		q.seq.Add(1)
	})
	if err != nil {
		return nil, err
	}
	q.s = s
	return q, nil
}

// Seq changes whenever something under the folder may have.
func (q *Quiet) Seq() uint64 { return q.seq.Load() }

// Close ends the watch.
func (q *Quiet) Close() { q.s.stop() }
