package app

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// What stands in for the renderer's localStorage (artPrefs, cvLocal) is one
// JSON file each, read once and written whole. A set only changes the map in
// memory; the file is made and written a moment later on a goroutine, once
// for all the sets of that moment, holding none of the stores' locks: a
// message typed to an agent saves its draft with every letter, and with a
// big store the letter waited 8 ms for the JSON and up to 5 for the write
// before it (postmortem 434).

// localWriteDelay is how long a changed store waits for more changes. 0
// writes at once, on the caller (tests, which read the file back).
var localWriteDelay = 300 * time.Millisecond

// localSaver writes the stores' files.
type localSaver struct {
	mu    sync.Mutex
	due   map[string]func() []byte // by path; what to write, nil for nothing
	timer *time.Timer

	writing sync.Mutex // one flush at a time, so a file's last write is its newest
}

var localFiles localSaver

// later writes what data gives to path within localWriteDelay. data is
// called then, off the UI thread, and must take its store's lock itself.
func (s *localSaver) later(path string, data func() []byte) {
	if path == "" || webBuild { // a browser tab has no disk
		return
	}
	s.mu.Lock()
	if s.due == nil {
		s.due = map[string]func() []byte{}
	}
	s.due[path] = data
	if localWriteDelay <= 0 {
		s.mu.Unlock()
		s.flush()
		return
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(localWriteDelay, s.flush)
	}
	s.mu.Unlock()
}

// flush writes what is due and returns when it is on disk.
func (s *localSaver) flush() {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	due := s.due
	s.due = nil
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	for path, data := range due {
		if b := data(); b != nil {
			localWriteFile(path, b)
		}
	}
}

// LocalFlush writes the settings and drafts not on disk yet: call it as the
// app quits.
func LocalFlush() { localFiles.flush() }

// localWriteFile replaces path in one step, so a crash or a full disk in the
// middle leaves the old file rather than half of the new one.
func localWriteFile(path string, b []byte) {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p // the file a link names, not the link
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil && os.Rename(tmp, path) == nil {
		return
	}
	_ = os.Remove(tmp)
	_ = os.WriteFile(path, b, 0o644) // held open by another program (Windows)
}
