package sidecar

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Packaged builds ship the bundled Node as runtime/alma-server[.exe]
// (cmd/almapack/z1_electron.go), so the server shows as Alma's in
// Activity Monitor, Task Manager and ps. What the server spawns as `node`
// (the alma CLI, skills) finds runtime/node on PATH: a link to it on macOS
// and Linux, packaged; on Windows, whose zips and installers keep no
// links, a hard link the app makes here.

// Z1BundleNode is the Node of a bundle's runtime folder: alma-server when
// the bundle has it (making runtime\node.exe on Windows), else node, the
// path given.
func Z1BundleNode(dir, node string) string {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	server := filepath.Join(dir, "runtime", "alma-server"+ext)
	if !isFile(server) {
		return node
	}
	if runtime.GOOS == "windows" {
		z1LinkNode(server, filepath.Join(dir, "runtime", "node.exe"))
	}
	return server
}

// z1LinkNode makes node a hard link to server, or a copy where links fail
// (another volume, a file system without them). A node that is server
// already, or a copy at least as new, stays; one in use stays too.
func z1LinkNode(server, node string) {
	ss, err := os.Stat(server)
	if err != nil {
		return
	}
	if ns, err := os.Stat(node); err == nil {
		if os.SameFile(ss, ns) || (ns.Size() == ss.Size() && !ns.ModTime().Before(ss.ModTime())) {
			return
		}
		if os.Remove(node) != nil {
			return
		}
	}
	if os.Link(server, node) == nil {
		return
	}
	in, err := os.Open(server)
	if err != nil {
		return
	}
	defer in.Close()
	tmp := node + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil || os.Rename(tmp, node) != nil {
		os.Remove(tmp)
	}
}
