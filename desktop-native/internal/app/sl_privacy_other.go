//go:build !windows && !darwin

package app

// No privacy screen here yet (Linux: X11 and Wayland captures can't be
// told to leave a window out), so the phone doesn't offer it.
var slpShow slpShowFunc
