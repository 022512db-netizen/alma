//go:build windows

package turns

import (
	"sync"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Windows programs that write to a pipe use the system code page, not UTF-8
// (ipconfig, ping, cmd's dir, Python, a GBK build's own output), so on a
// Chinese system (code page 936) their Chinese came through as U+FFFD
// (Discord: WuSix). Output that is not UTF-8 is read in that code page.

var (
	bashCPOnce sync.Once
	bashCP     uint32
	kernel32CP = windows.NewLazySystemDLL("kernel32.dll")
	procOEMCP  = kernel32CP.NewProc("GetOEMCP")
	procLead   = kernel32CP.NewProc("IsDBCSLeadByteEx")
)

// bashCodepage is the code page console programs write in; 0 when it is UTF-8.
func bashCodepage() uint32 {
	bashCPOnce.Do(func() {
		cp := uint32(0)
		if procOEMCP.Find() == nil {
			r, _, _ := procOEMCP.Call()
			cp = uint32(r)
		}
		if cp == 0 {
			cp = windows.GetACP()
		}
		if cp != 65001 && cp != 0 {
			bashCP = cp
		}
	})
	return bashCP
}

func bashLeadByte(cp uint32, b byte) bool {
	if procLead.Find() != nil {
		return false
	}
	r, _, _ := procLead.Call(uintptr(cp), uintptr(b))
	return r != 0
}

// bashCodepageCut is the length of b's prefix that ends on a whole character
// of the code page (a lead byte at the end waits for its trail byte).
func bashCodepageCut(b []byte) (int, bool) {
	cp := bashCodepage()
	if cp == 0 {
		return 0, false
	}
	i := 0
	for i < len(b) {
		if b[i] >= 0x80 && bashLeadByte(cp, b[i]) {
			if i+1 >= len(b) {
				return i, true
			}
			i += 2
			continue
		}
		i++
	}
	return len(b), true
}

// bashDecodeCodepage reads b in the system code page.
func bashDecodeCodepage(b []byte) (string, bool) {
	cp := bashCodepage()
	if cp == 0 || len(b) == 0 {
		return "", false
	}
	// MB_ERR_INVALID_CHARS: bytes that are not text in the code page either
	// stay U+FFFD, as before.
	const mbErrInvalidChars = 0x8
	n, err := windows.MultiByteToWideChar(cp, mbErrInvalidChars, &b[0], int32(len(b)), nil, 0)
	if err != nil || n <= 0 {
		return "", false
	}
	w := make([]uint16, n)
	n, err = windows.MultiByteToWideChar(cp, mbErrInvalidChars, &b[0], int32(len(b)), &w[0], n)
	if err != nil || n <= 0 {
		return "", false
	}
	return string(utf16.Decode(w[:n])), true
}
