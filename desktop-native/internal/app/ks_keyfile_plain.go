//go:build !windows

package app

// On Linux a key file holds the key as it is (ks_keyfile.go).
func ksSealKeyFile(b []byte) ([]byte, error) { return b, nil }
func ksOpenKeyFile(b []byte) ([]byte, error) { return b, nil }
