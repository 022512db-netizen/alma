//go:build !darwin && !linux && !windows

package sysinfo

func totalMem() uint64 { return 0 }
func freeMem() uint64  { return 0 }
func load1() float64   { return 0 }
