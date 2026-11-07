//go:build !darwin

package app

import "github.com/egoist/mygo"

// The permission overlay is macOS-only (System Settings, TCC): elsewhere
// there is no window to find, no bundle to drag and nothing to reveal.

func gwmPermLocateOS() (mygo.Rectangle, bool) { return mygo.Rectangle{}, false }

func gwmOwnBundlePath() string { return "" }

func gwmRevealOwnBundle() bool { return false }
