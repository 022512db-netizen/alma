//go:build e2e

package app

import "github.com/egoist/mygo/ui"

// The references are Playwright screenshots of pages whose device scale
// factor is emulated (scripts/reference.mjs: deviceScaleFactor 2), which
// Chromium lays out in CSS pixels and snaps text and boxes to them before
// rastering at 2x; a real 2x window snaps to device pixels instead, as the
// app does. Paint as the references do.
func init() { ui.SetCSSPixelSnap(true) }
