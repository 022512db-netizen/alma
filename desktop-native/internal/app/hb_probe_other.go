//go:build !darwin

package app

import "github.com/egoist/mygo/ui"

// Hummingbird capture is macOS only (as in Electron): no probe, no chip.

const hbSupported = false

func hbWarm() {}

func hbFrontAppOS(int) *hbFrontApp { return nil }

func hbTraverseOS(int, string, string) *hbTraversal { return nil }

func hbAppIconOS(string) ui.ImageSource { return nil }

func nsIconPNG(string, bool, float64) []byte { return nil }

func hbAXGrantedOS() bool { return true }
