//go:build darwin

package ui

import (
	"errors"
	"log"
	"os"

	"github.com/egoist/mygo/internal/gpu/metal"
	"github.com/egoist/mygo/internal/platform"
)

func newGPURenderer(n platform.SurfaceNative) (gpuRenderer, error) {
	if n.Layer == 0 {
		return nil, errors.New("the surface has no layer")
	}
	return metal.New(n.Layer)
}

// legacyGPU reports why the Mac's GPU should not draw with Metal, or ""
// (see platform.LegacyMetalGPU). It logs the GPU and the decision.
func legacyGPU() string {
	d, err := metal.DefaultDevice()
	if err != nil {
		return ""
	}
	oclp := runsOCLP()
	why := platform.LegacyMetalGPU(d.Name, d.Mac2, oclp)
	if why == "" {
		log.Printf("mygo: drawing with Metal on %s (Mac2 %v, OpenCore Legacy Patcher %v)", d.Name, d.Mac2, oclp)
	}
	return why
}

// runsOCLP reports whether the Mac boots through OpenCore Legacy Patcher,
// whose app and root patches leave these behind.
func runsOCLP() bool {
	for _, p := range []string{
		"/System/Library/CoreServices/OpenCore-Legacy-Patcher.plist",
		"/Library/Application Support/Dortania",
	} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
