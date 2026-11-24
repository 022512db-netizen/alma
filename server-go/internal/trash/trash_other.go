//go:build !darwin && !linux

package trash

func item(string) error { return ErrUnsupported }
