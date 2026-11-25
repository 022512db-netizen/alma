//go:build !linux

package nupdate

// KeepInheritedFDs is Linux only (sl1_inherited_fds_linux.go): an
// AppImage's runtime is what hands Alma a descriptor its children must not
// keep.
func KeepInheritedFDs() {}
