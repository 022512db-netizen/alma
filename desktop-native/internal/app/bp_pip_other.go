//go:build !darwin

package app

import "github.com/egoist/mygo"

func bpPipApplyMacWindow(win, parent *mygo.Window, aboveApps bool) {}
func bpPipSyncMacAttach(win, parent *mygo.Window, aboveApps bool)  {}
func bpPipMacAttached(win, parent *mygo.Window) bool               { return false }
