//go:build !linux && !darwin && !windows

package fswatch

import (
	"errors"
	"io"
)

// WatchTree has no watcher on this platform; the workspace is not watched
// (Node's startWatching logs the failure and goes on the same way).
func WatchTree(root string, l Listener, onErr func(error)) (io.Closer, error) {
	return nil, errors.New("fswatch: no file watcher on this platform")
}
