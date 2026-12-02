//go:build !darwin && !windows && !linux

package app

func nm1MeteredNow() bool { return false }
