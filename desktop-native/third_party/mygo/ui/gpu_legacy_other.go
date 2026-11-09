//go:build !darwin

package ui

// legacyGPU reports why the GPU should not draw, or "": only legacy Macs
// have such GPUs.
func legacyGPU() string { return "" }
