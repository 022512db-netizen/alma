//go:build !windows && !js

package nupdate

import "syscall"

// ad1Writable reports whether this user may create and remove entries in
// path (access(2) W_OK, which counts owner, group and ACLs).
func ad1Writable(path string) bool { return syscall.Access(path, 0x2) == nil }
