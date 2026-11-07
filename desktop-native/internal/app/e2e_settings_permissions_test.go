//go:build e2e

package app

import "time"

// The reference mocks window.permissions with both permissions missing,
// then flips them granted (g6ref.mjs); the probe here does the same.
var permE2EGranted bool

func init() {
	permProbe = func() permPlatform {
		return permPlatform{platform: "darwin", supported: true, items: []permItem{
			{key: "accessibility", granted: permE2EGranted, required: true},
			{key: "screen_recording", granted: permE2EGranted, required: true},
		}}
	}
	permRequest = func(string) {}
	g6Extras["permissions"] = func(x *g6Ctx) {
		if r, ok := x.tt.Find("Grant"); ok {
			x.tt.Move(r.X+r.W/2, r.Y+r.H/2)
			x.settle(400 * time.Millisecond)
			x.shot("perm-hover")
		}
		x.tt.Move(1, 1)
		permE2EGranted = true
		x.settle(2000 * time.Millisecond)
		x.shot("perm-granted")
		permE2EGranted = false
		x.settle(2000 * time.Millisecond)
	}
}
