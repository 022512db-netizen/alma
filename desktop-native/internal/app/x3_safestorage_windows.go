//go:build windows

package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	x3Crypt32          = syscall.NewLazyDLL("crypt32.dll")
	x3CryptUnprotect   = x3Crypt32.NewProc("CryptUnprotectData")
	x3Kernel32LocalFre = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type x3DataBlob struct {
	n    uint32
	data *byte
}

// x3DPAPIOpen is CryptUnprotectData for the current user.
func x3DPAPIOpen(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty DPAPI blob")
	}
	in := x3DataBlob{n: uint32(len(b)), data: &b[0]}
	var out x3DataBlob
	r, _, err := x3CryptUnprotect.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer x3Kernel32LocalFre.Call(uintptr(unsafe.Pointer(out.data)))
	return bytes.Clone(unsafe.Slice(out.data, out.n)), nil
}

// x3SafeStorageUnsealer opens Electron's safeStorage with the key in
// <userData>/Local State, unsealed by DPAPI.
func x3SafeStorageUnsealer(dir string) (func(string) (string, error), error) {
	key, err := x3SafeStorageGCMKey(dir)
	if err != nil {
		return nil, err
	}
	return x3SSBase64(func(b []byte) (string, error) { return x3SSOpenGCM(b, key) }), nil
}

// x3SafeStorageGCMKey is Electron's safeStorage key: <userData>/Local
// State's os_crypt.encrypted_key, unsealed by DPAPI (no prompt).
func x3SafeStorageGCMKey(dir string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, "Local State"))
	if err != nil {
		return nil, err
	}
	var ls struct {
		OSCrypt struct {
			EncryptedKey string `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if err := json.Unmarshal(b, &ls); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(ls.OSCrypt.EncryptedKey)
	if err != nil || !bytes.HasPrefix(raw, []byte("DPAPI")) {
		return nil, errors.New("Electron's Local State has no safeStorage key")
	}
	key, err := x3DPAPIOpen(raw[len("DPAPI"):])
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("Electron's safeStorage key is not 32 bytes")
	}
	return key, nil
}

// x3SafeStorageCBCKey is macOS's (x3_safestorage_darwin.go).
func x3SafeStorageCBCKey() ([]byte, error) { return nil, errors.ErrUnsupported }
