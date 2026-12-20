//go:build darwin || linux

package embedrun

import (
	"errors"
	"os"
	"syscall"
)

// mapFile maps path read-only and private. Its pages are the file's own,
// clean and shared with the page cache: the kernel can drop and reread
// them, they are not the process's dirty memory (macOS's footprint), and
// a row of the embedding table no text uses is never read in at all.
// Model files are only replaced by rename (a download's temp file) or
// removed, either of which leaves a live mapping's inode intact.
func mapFile(path string) ([]byte, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	size := st.Size()
	if size <= 0 || size != int64(int(size)) {
		return nil, nil, errors.New("embedrun: model file size")
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		return nil, nil, err
	}
	return b, func() { _ = syscall.Munmap(b) }, nil
}
