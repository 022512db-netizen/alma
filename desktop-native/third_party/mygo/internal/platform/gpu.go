package platform

import (
	"os"
	"strings"
)

// GPUMode is what MYGO_GPU asks of the native UI's drawing.
type GPUMode int

const (
	// GPUAuto draws on the GPU where MyGo trusts it (the default).
	GPUAuto GPUMode = iota
	// GPUOn draws on the GPU wherever one can be made, also where MyGo
	// would not (MYGO_GPU=1, true, on or yes).
	GPUOn
	// GPUOff draws in memory, on the CPU (MYGO_GPU=0, false, off or no).
	GPUOff
)

// ParseGPUMode reads a value of MYGO_GPU, in any case. Anything else,
// the empty string included, is GPUAuto.
func ParseGPUMode(v string) GPUMode {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes":
		return GPUOn
	case "0", "false", "off", "no":
		return GPUOff
	}
	return GPUAuto
}

// GPU returns the mode MYGO_GPU asks for.
func GPU() GPUMode { return ParseGPUMode(os.Getenv("MYGO_GPU")) }

// LegacyMetalGPU reports why a Mac's GPU should not draw the native UI
// with Metal, or "" where it may. Some legacy GPUs hang the whole machine
// (WindowServer freezes until a hard reboot) minutes into drawing it, as
// an Intel Iris 5100 (Haswell) on macOS 14 through OpenCore Legacy Patcher
// did: Intel GPUs of Haswell or older, by their Metal names, and, on a Mac
// running OpenCore Legacy Patcher (oclp), any GPU without the Metal Mac2
// family, whose drivers there are patched in from older releases.
func LegacyMetalGPU(name string, mac2, oclp bool) string {
	if legacyIntelGPU(name) {
		return "legacy Intel GPU " + name
	}
	if oclp && !mac2 && name != "" {
		return "GPU " + name + " without the Metal Mac2 family on OpenCore Legacy Patcher"
	}
	return ""
}

// legacyIntelGPU reports whether a Metal device name is an Intel GPU of
// Haswell or older (Ironlake, Sandy Bridge, Ivy Bridge, Haswell): "Intel
// HD Graphics 4000", "Intel Iris Graphics", "Intel(R) Iris(TM) Graphics
// 5100", "Intel Iris Pro Graphics" and the like. Broadwell (5300, 6000,
// 6100, 6200) and later are not.
func legacyIntelGPU(name string) bool {
	n := strings.ToLower(name)
	if !strings.Contains(n, "intel") {
		return false
	}
	for _, s := range []string{"intel", "(r)", "(tm)", "®", "™"} {
		n = strings.ReplaceAll(n, s, " ")
	}
	n = strings.Join(strings.Fields(n), " ")
	switch n {
	case "hd graphics", // Ironlake
		"hd graphics 2000", "hd graphics 3000", // Sandy Bridge
		"hd graphics 2500", "hd graphics 4000", // Ivy Bridge
		"hd graphics 4200", "hd graphics 4400", "hd graphics 4600", "hd graphics 5000", // Haswell
		"iris graphics", "iris graphics 5100",
		"iris pro graphics", "iris pro graphics 5200":
		return true
	}
	return false
}
