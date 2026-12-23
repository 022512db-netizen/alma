package fswatch

import "errors"

// ErrNotLocal is WatchQuiet's on a network volume: what other computers
// write there raises no event here.
var ErrNotLocal = errors.New("fswatch: not a local volume")
