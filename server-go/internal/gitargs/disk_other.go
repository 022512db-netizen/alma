//go:build !darwin

package gitargs

func oneThread(string) bool { return false }
