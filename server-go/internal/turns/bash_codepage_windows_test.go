//go:build windows

package turns

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestBashCodepageDecode(t *testing.T) {
	cp := bashCodepage()
	t.Logf("code page %d (ACP %d)", cp, windows.GetACP())
	if cp != 936 {
		bashCPOnce.Do(func() {})
		bashCP = 936 // read as a Chinese system would
		defer func() { bashCP = cp }()
	}
	gbk := []byte{0xd6, 0xd0, 0xce, 0xc4, ' ', 'o', 'k'} // "中文 ok"
	if got, ok := bashDecodeCodepage(gbk); !ok || got != "中文 ok" {
		t.Fatalf("decode = %q, %v", got, ok)
	}
	// A lead byte at the end of a read waits for its trail byte.
	if cut, ok := bashCodepageCut(gbk[:3]); !ok || cut != 2 {
		t.Fatalf("cut = %d, %v", cut, ok)
	}
	if cut, _ := bashCodepageCut(gbk); cut != len(gbk) {
		t.Fatalf("cut whole = %d", cut)
	}
}
