//go:build windows && (amd64 || arm64)

package windows

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/transfer"
)

func TestResolveProcessKeyVK(t *testing.T) {
	// Scancode 0x2F is 'V' on a US keyboard (bits 16..23 of lParam).
	const lpV = uintptr(0x2F) << 16
	// Extended scancode 0x52 with bit 24 set is Insert.
	const lpInsert = (uintptr(0x52) << 16) | (1 << 24)

	t.Run("ctrl shortcut resolves via ImmGetVirtualKey when idle", func(t *testing.T) {
		mapCalled := false
		got := resolveProcessKeyVK(vkProcessKey, lpV, platform.ModCtrl, false,
			func() uintptr { return 'V' },
			func(uintptr) uintptr { mapCalled = true; return 0 },
		)
		if got != 'V' {
			t.Fatalf("resolveProcessKeyVK = %#x, want 'V'", got)
		}
		if mapCalled {
			t.Fatal("mapVSC should not run when ImmGetVirtualKey succeeded")
		}
		k, phys, ok := keyAndPosition(got, lpV, false, platform.ModCtrl)
		if !ok || k != platform.KeyV || phys != platform.KeyV {
			t.Fatalf("keyAndPosition = (%v, %v, %v), want (KeyV, KeyV, true)", k, phys, ok)
		}
	})

	t.Run("falls back to MapVirtualKeyW when ImmGetVirtualKey returns VK_PROCESSKEY", func(t *testing.T) {
		var gotSC uintptr
		got := resolveProcessKeyVK(vkProcessKey, lpV, platform.ModCtrl|platform.ModShift, false,
			func() uintptr { return vkProcessKey },
			func(sc uintptr) uintptr { gotSC = sc; return 'V' },
		)
		if got != 'V' || gotSC != 0x2F {
			t.Fatalf("got=%#x sc=%#x, want 'V' and 0x2F", got, gotSC)
		}
		k, phys, ok := keyAndPosition(got, lpV, false, platform.ModCtrl|platform.ModShift)
		if !ok || k != platform.KeyV || phys != platform.KeyV {
			t.Fatalf("keyAndPosition = (%v, %v, %v), want (KeyV, KeyV, true)", k, phys, ok)
		}
	})

	t.Run("extended scancode sets 0xE000 prefix for MAPVK_VSC_TO_VK_EX", func(t *testing.T) {
		var gotSC uintptr
		got := resolveProcessKeyVK(vkProcessKey, lpInsert, platform.ModCtrl, false,
			func() uintptr { return 0 },
			func(sc uintptr) uintptr { gotSC = sc; return 0x2D }, // VK_INSERT
		)
		if got != 0x2D || gotSC != 0xE052 {
			t.Fatalf("got=%#x sc=%#x, want 0x2D and 0xE052", got, gotSC)
		}
	})

	t.Run("non-shortcut or shift-only IME keys stay VK_PROCESSKEY", func(t *testing.T) {
		for _, mods := range []platform.Modifiers{0, platform.ModShift} {
			got := resolveProcessKeyVK(vkProcessKey, lpV, mods, false,
				func() uintptr { return 'V' },
				func(uintptr) uintptr { return 'V' },
			)
			if got != vkProcessKey {
				t.Fatalf("mods=%v resolved to %#x, want VK_PROCESSKEY", mods, got)
			}
			if _, _, ok := keyAndPosition(got, lpV, false, mods); ok {
				t.Fatalf("mods=%v: keyAndPosition should ignore VK_PROCESSKEY", mods)
			}
		}
	})

	t.Run("active IME composition keeps VK_PROCESSKEY", func(t *testing.T) {
		got := resolveProcessKeyVK(vkProcessKey, lpV, platform.ModCtrl, true,
			func() uintptr { return 'V' },
			func(uintptr) uintptr { return 'V' },
		)
		if got != vkProcessKey {
			t.Fatalf("composing resolved to %#x, want VK_PROCESSKEY", got)
		}
	})

	t.Run("non-process key passes through unchanged", func(t *testing.T) {
		called := false
		got := resolveProcessKeyVK('V', lpV, platform.ModCtrl, false,
			func() uintptr { called = true; return 0 },
			func(uintptr) uintptr { called = true; return 0 },
		)
		if got != 'V' || called {
			t.Fatalf("got=%#x called=%v, want 'V' and false", got, called)
		}
	})

	t.Run("unresolvable process key stays VK_PROCESSKEY", func(t *testing.T) {
		got := resolveProcessKeyVK(vkProcessKey, lpV, platform.ModCtrl, false,
			func() uintptr { return 0xFF },
			func(uintptr) uintptr { return 0 },
		)
		if got != vkProcessKey {
			t.Fatalf("got=%#x, want VK_PROCESSKEY", got)
		}
	})
}

func TestReadOwnClipboard(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G'}
	src := &winClipboardSource{
		data: transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, []byte("hello paste")),
			transfer.Bytes(transfer.HTML, []byte("<b>hello</b>")),
			transfer.Bytes(transfer.PNG, pngBytes),
		)),
	}
	still := func(s *winClipboardSource) bool { return s == src }

	if b, ok := readOwnClipboard(src, transfer.Text, still); !ok || string(b) != "hello paste" {
		t.Fatalf("Text = (%q, %v), want (%q, true)", string(b), ok, "hello paste")
	}
	if b, ok := readOwnClipboard(src, transfer.HTML, still); !ok || string(b) != "<b>hello</b>" {
		t.Fatalf("HTML = (%q, %v), want (%q, true)", string(b), ok, "<b>hello</b>")
	}
	if b, ok := readOwnClipboard(src, transfer.PNG, still); !ok || !bytes.Equal(b, pngBytes) {
		t.Fatalf("PNG = (%x, %v), want (%x, true)", b, ok, pngBytes)
	}

	// Missing format while still owner returns (nil, true) without falling through.
	if b, ok := readOwnClipboard(src, transfer.Markdown, still); !ok || b != nil {
		t.Fatalf("missing format = (%v, %v), want (nil, true)", b, ok)
	}

	// Ownership changed during read falls back to system clipboard (ok=false).
	if b, ok := readOwnClipboard(src, transfer.Text, func(*winClipboardSource) bool { return false }); ok || b != nil {
		t.Fatalf("lost ownership = (%v, %v), want (nil, false)", b, ok)
	}

	// Nil source falls back to system clipboard (ok=false).
	if b, ok := readOwnClipboard(nil, transfer.Text, still); ok || b != nil {
		t.Fatalf("nil source = (%v, %v), want (nil, false)", b, ok)
	}
}
