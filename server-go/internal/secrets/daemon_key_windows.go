//go:build windows

package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	daemonAdvapi32    = syscall.NewLazyDLL("advapi32.dll")
	daemonCrypt32     = syscall.NewLazyDLL("crypt32.dll")
	daemonKernel32    = syscall.NewLazyDLL("kernel32.dll")
	procCredReadW     = daemonAdvapi32.NewProc("CredReadW")
	procCredFree      = daemonAdvapi32.NewProc("CredFree")
	procCryptUnprot   = daemonCrypt32.NewProc("CryptUnprotectData")
	procLocalFree     = daemonKernel32.NewProc("LocalFree")
)

const (
	winCredTypeGeneric = 1
	winErrorNotFound   = syscall.Errno(1168)
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        [2]uint32
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type winDataBlob struct {
	cbData uint32
	pbData *byte
}

// platformLookupDaemonKey reads the generic credential stored by mygo.Secrets
// in Windows Credential Manager (target "<service>/<account>").
func platformLookupDaemonKey(_ context.Context, service, account string) (string, error) {
	target, err := syscall.UTF16PtrFromString(service + "/" + account)
	if err != nil {
		return "", err
	}
	var c *winCredential
	r, _, callErr := procCredReadW.Call(uintptr(unsafe.Pointer(target)), winCredTypeGeneric, 0, uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		if errors.Is(callErr, winErrorNotFound) {
			return "", ErrDaemonKeyNotFound
		}
		return "", fmt.Errorf("credential manager read %q/%q: %w", service, account, callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(c)))
	if c.CredentialBlobSize == 0 || c.CredentialBlob == nil {
		return "", ErrDaemonKeyNotFound
	}
	blob := unsafe.Slice(c.CredentialBlob, c.CredentialBlobSize)
	return strings.TrimSpace(string(blob)), nil
}

// platformFallbackDaemonKey opens the DPAPI-sealed mirrored key file written
// by desktop-native's ks_keyfile_windows.go.
func platformFallbackDaemonKey(dataDir string) (string, error) {
	for _, p := range mirroredKeyFilePaths(dataDir) {
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		plain, err := winDPAPIUnprotect(b)
		if err != nil {
			continue
		}
		if s := strings.TrimSpace(string(plain)); s != "" {
			return s, nil
		}
	}
	return "", ErrDaemonKeyNotFound
}

func winDPAPIUnprotect(b []byte) ([]byte, error) {
	in := winDataBlob{cbData: uint32(len(b)), pbData: &b[0]}
	var out winDataBlob
	const uiForbidden = 0x1
	r, _, err := procCryptUnprot.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, uiForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}
