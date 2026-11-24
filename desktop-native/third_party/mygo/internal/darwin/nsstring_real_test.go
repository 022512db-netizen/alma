//go:build darwin

package darwin

import "testing"

// NSString answers nil for bytes that are not UTF-8; nsString must not,
// or initWithString: throws inside an input method's request.
func TestNSStringInvalidUTF8(t *testing.T) {
	load()
	withPool(func() {
		for _, s := range []string{"ok", "", "日本"[:4], "a\xffb\xfe", "\xe4\xbd"} {
			str := nsString(s)
			if str == 0 {
				t.Fatalf("nsString(%q) = nil", s)
			}
			u := 0
			for _, r := range []rune(s) {
				if r >= 0x10000 {
					u += 2
				} else {
					u++
				}
			}
			if n := int(send(str, "length")); n != u {
				t.Fatalf("nsString(%q).length = %d, want %d", s, n, u)
			}
			as := send(send(class("NSAttributedString"), "alloc"), "initWithString:", uintptr(str))
			if as == 0 {
				t.Fatalf("initWithString: of %q failed", s)
			}
			send(as, "release")
		}
	})
}
