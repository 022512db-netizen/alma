package platform

import "testing"

func TestParseGPUMode(t *testing.T) {
	for v, want := range map[string]GPUMode{
		"": GPUAuto, "auto": GPUAuto, "2": GPUAuto, "maybe": GPUAuto,
		"0": GPUOff, "false": GPUOff, "FALSE": GPUOff, "Off": GPUOff, "no": GPUOff, " No ": GPUOff,
		"1": GPUOn, "true": GPUOn, "True": GPUOn, "ON": GPUOn, "yes": GPUOn,
	} {
		if got := ParseGPUMode(v); got != want {
			t.Errorf("ParseGPUMode(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestLegacyMetalGPU(t *testing.T) {
	for _, c := range []struct {
		name       string
		mac2, oclp bool
		legacy     bool
	}{
		// Haswell and older Intel GPUs fall back, with or without OCLP.
		{"Intel Iris Graphics", false, true, true},
		{"Intel(R) Iris(TM) Graphics 5100", false, true, true},
		{"Intel Iris Graphics 5100", true, false, true},
		{"Intel Iris Pro Graphics", false, false, true},
		{"Intel Iris Pro Graphics 5200", false, false, true},
		{"Intel HD Graphics 4000", false, true, true},
		{"Intel HD Graphics 5000", false, false, true},
		{"Intel(R) HD Graphics 4600", false, false, true},
		{"Intel HD Graphics 3000", false, true, true},
		// Broadwell and later Intel GPUs draw with Metal.
		{"Intel(R) Iris(TM) Graphics 6100", false, false, false},
		{"Intel HD Graphics 6000", false, false, false},
		{"Intel HD Graphics 530", true, false, false},
		{"Intel Iris Pro Graphics 580", true, false, false},
		{"Intel(R) Iris(TM) Plus Graphics 655", true, false, false},
		{"Intel(R) UHD Graphics 630", true, false, false},
		// Other GPUs fall back only on OCLP without Mac2.
		{"NVIDIA GeForce GT 750M", false, true, true},
		{"NVIDIA GeForce GT 750M", false, false, false},
		{"AMD Radeon Pro 560X", true, true, false},
		{"Apple M1", true, false, false},
		{"Apple M3 Pro", true, true, false},
		{"", false, true, false},
	} {
		got := LegacyMetalGPU(c.name, c.mac2, c.oclp)
		if (got != "") != c.legacy {
			t.Errorf("LegacyMetalGPU(%q, mac2=%v, oclp=%v) = %q, want legacy=%v", c.name, c.mac2, c.oclp, got, c.legacy)
		}
	}
}
