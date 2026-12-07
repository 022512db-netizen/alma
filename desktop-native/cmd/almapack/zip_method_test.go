package main

import (
	"archive/zip"
	"testing"
)

// An already-compressed file is stored, not deflated again (Discord:
// tangcuyu: the update zip deflated the gzipped Web UI a second time).
func TestZipMethodStoresCompressed(t *testing.T) {
	for path, want := range map[string]uint16{
		"Alma/alma-server/resources/web/alma.0a1b.wasm.gz": zip.Store,
		"x/archive.ZIP": zip.Store,
		"Alma/alma":     zip.Deflate,
		"x/index.html":  zip.Deflate,
	} {
		if got := zipMethod(path); got != want {
			t.Errorf("zipMethod(%q) = %d, want %d", path, got, want)
		}
	}
}
