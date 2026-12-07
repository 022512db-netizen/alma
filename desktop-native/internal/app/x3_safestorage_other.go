//go:build !darwin && !linux && !windows

package app

import "errors"

func x3SafeStorageUnsealer(string) (func(string) (string, error), error) {
	return nil, errors.ErrUnsupported
}

// x3SafeStorageGCMKey is Windows' (x3_safestorage_windows.go): here
// Electron's key is not handed to the server.
func x3SafeStorageGCMKey(string) ([]byte, error) { return nil, errors.ErrUnsupported }

// x3SafeStorageCBCKey is macOS's (x3_safestorage_darwin.go).
func x3SafeStorageCBCKey() ([]byte, error) { return nil, errors.ErrUnsupported }
