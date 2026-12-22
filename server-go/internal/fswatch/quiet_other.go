//go:build !darwin

package fswatch

import "errors"

// Quiet is macOS's (quiet_darwin.go). Linux would need an inotify watch per
// folder, and Windows a handle that keeps the folder from being removed.
type Quiet struct{}

func WatchQuiet(root, skip string) (*Quiet, error) {
	return nil, errors.New("fswatch: no cheap tree watch here")
}

func (q *Quiet) Seq() uint64 { return 0 }
func (q *Quiet) Close()      {}
