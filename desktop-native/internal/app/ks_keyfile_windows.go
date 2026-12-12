//go:build windows

package app

import (
	"bytes"
	"errors"
	"unsafe"
)

var ksCryptProtect = x3Crypt32.NewProc("CryptProtectData")

// ksSealKeyFile is CryptProtectData for the current user: only this user
// on this computer opens the key file, as with the Credential Manager.
func ksSealKeyFile(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty key")
	}
	in := x3DataBlob{n: uint32(len(b)), data: &b[0]}
	var out x3DataBlob
	const uiForbidden = 0x1 // CRYPTPROTECT_UI_FORBIDDEN
	r, _, err := ksCryptProtect.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, uiForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer x3Kernel32LocalFre.Call(uintptr(unsafe.Pointer(out.data)))
	return bytes.Clone(unsafe.Slice(out.data, out.n)), nil
}

// ksOpenKeyFile is CryptUnprotectData.
func ksOpenKeyFile(b []byte) ([]byte, error) { return x3DPAPIOpen(b) }
