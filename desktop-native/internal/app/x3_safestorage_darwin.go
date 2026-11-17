//go:build darwin

package app

import (
	"errors"
	"os/exec"
	"strings"
)

// x3SafeStorageUnsealer opens Electron's safeStorage with the login
// keychain's "alma Safe Storage" password (account "alma Key"). The
// keychain asks the user first, as the item is Electron Alma's.
func x3SafeStorageUnsealer(string) (func(string) (string, error), error) {
	pw := ""
	for _, args := range [][]string{
		{"find-generic-password", "-w", "-s", "alma Safe Storage", "-a", "alma Key"},
		{"find-generic-password", "-w", "-s", "alma Safe Storage"},
	} {
		out, err := exec.Command("/usr/bin/security", args...).Output()
		if err == nil && strings.TrimSpace(string(out)) != "" {
			pw = strings.TrimSpace(string(out))
			break
		}
	}
	if pw == "" {
		return nil, errors.New(`could not read "alma Safe Storage" from the login Keychain`)
	}
	key := x3SSKey(pw, 1003)
	return x3SSBase64(func(b []byte) (string, error) { return x3SSOpenCBC(b, key, "v10") }), nil
}

// x3SafeStorageGCMKey is Windows' (x3_safestorage_windows.go): here
// Electron's key is not handed to the server.
func x3SafeStorageGCMKey(string) ([]byte, error) { return nil, errors.ErrUnsupported }
